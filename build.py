#!/usr/bin/env python3
"""WinMTR-Go 一键构建。

用法：
    python build.py                # 版本号取自 mygo.json
    python build.py 0.3.0          # 指定版本号（写入 exe 与校验文件）
    python build.py --fix          # 先自动 gofmt/goimports 再构建
    python build.py --skip-tests   # 跳过单元测试，赶时间时用
    python build.py --skip-check   # 跳过格式、静态检查与单元测试
    python build.py --check        # 只跑到检查与测试，不产出二进制

流程：
    1 环境检查         Go 工具链、源文件与 rsrc 资源工具；结束旧程序并确认产物可写
    2 依赖完整性       go mod download 与 go mod verify
    3 代码格式         gofmt 检查（--fix 时改写），可选 goimports
    4 静态检查         go vet，装了 staticcheck 也一并跑
    5 单元测试         go test ./...
    6 构建与校验       生成图标资源、注入版本编译 exe，生成 SHA256 校验文件与 latest.json 更新清单

只在 Windows 上构建：产物固定为 bin/winmtr-go.exe（GUI 子系统）。
退出码：0 成功，1 失败。交互式终端才等待回车，CI 或脚本调用不会卡住。
界面是 MyGo native UI（纯 Go 自绘），没有前端构建链，也不需要生成 bindings。
"""

import hashlib
import json
import os
import re
import shutil
import struct
import subprocess
import sys
import tempfile
import time
import zlib
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parent
CONFIG = json.loads((ROOT / "mygo.json").read_text(encoding="utf-8"))
APP_NAME = CONFIG["name"]
BIN_DIR = ROOT / "bin"
ICON_PNG = ROOT / CONFIG["icon"]
SYSO = ROOT / "rsrc_windows_amd64.syso"
ICON_SIZES = (16, 24, 32, 48, 64, 128, 256)

BINARY = CONFIG["slug"] + ".exe"  # 产物全小写，输出到 bin/
GO_MODULE = "github.com/abluns/winmtr-go"
RELEASE_REPO = "abluns/winmtr-go"
LATEST_MANIFEST = "latest.json"
BUILD_TAG = "mygo_nowebview"  # 去掉 exe 里的 WebView2 加载代码
MANIFEST = ROOT / "embed.manifest"

# 版本号接受 主.次.修订 或 主.次.修订.序号（可带 -后缀），与发行 tag v<版本> 对齐；
# 同一天多次发布用第四段序号区分，例如 0.3.0.1。
VERSION_RE = re.compile(r"^\d+\.\d+\.\d+(?:\.\d+)?(-[0-9A-Za-z.]+)?$")

STEP_TOTAL = 6


def info(message=""):
    print(message)


def step(number, title):
    info(f"[{number}/{STEP_TOTAL}] {title}")


def fail(message):
    print(f"构建失败：{message}", file=sys.stderr)
    pause_before_exit()
    sys.exit(1)


def pause_before_exit():
    """仅交互式终端等待回车；重定向输入或 CI 环境直接返回。"""
    print()
    try:
        if sys.stdin.isatty():
            input("按回车键退出...")
    except (EOFError, KeyboardInterrupt):
        pass


def run(argv, cwd=ROOT, env=None, capture=False):
    """执行命令：默认实时打印输出；capture=True 时返回 CompletedProcess 供解析。"""
    resolved = [str(argv[0])]
    found = shutil.which(resolved[0])
    if found:
        resolved[0] = found
    resolved += [str(a) for a in argv[1:]]
    if capture:
        return subprocess.run(resolved, cwd=str(cwd), env=env, capture_output=True, text=True)
    return subprocess.run(resolved, cwd=str(cwd), env=env)


def tool_version(command, args, strip_prefix=""):
    result = run([command, *args], capture=True)
    text = (result.stdout or result.stderr or "").strip().splitlines()
    version = text[0].strip() if text else "未知"
    if strip_prefix and version.startswith(strip_prefix):
        return version[len(strip_prefix):]
    return version


def parse_args(argv):
    """解析命令行：位置参数是版本号，其余是开关。"""
    version = os.environ.get("WINMTR_VERSION", CONFIG["version"])
    options = {"fix": False, "skip_tests": False, "skip_check": False, "check": False}
    for arg in argv:
        if arg == "--fix":
            options["fix"] = True
        elif arg == "--skip-tests":
            options["skip_tests"] = True
        elif arg == "--skip-check":
            options["skip_check"] = True
        elif arg == "--check":
            options["check"] = True
        elif arg in ("-h", "--help"):
            info(__doc__)
            sys.exit(0)
        elif arg.startswith("-"):
            fail(f"未知参数 {arg}（可用 --fix / --skip-tests / --skip-check / --check）")
        else:
            version = arg
    if not VERSION_RE.match(version):
        fail(f"版本号 {version!r} 不合法，应为 主.次.修订 或 主.次.修订.序号，例如 0.3.0 / 0.3.0.1")
    return version, options


def build_env():
    """统一构建环境：清掉外部 GOOS/GOARCH/CGO_ENABLED，保证产出本机可直接运行的程序。"""
    env = os.environ.copy()
    for key in ("GOOS", "GOARCH", "CGO_ENABLED"):
        env.pop(key, None)
    return env


def go_sources():
    """全部 Go 源文件（含测试）：根目录、internal/ 与 tests/。"""
    return sorted(ROOT.glob("*.go")) + sorted(ROOT.glob("internal/**/*.go")) + sorted(ROOT.glob("tests/*.go"))


def find_rsrc(go, env):
    """定位 rsrc.exe：优先 PATH，其次 GOPATH/bin 与 ~/go/bin。"""
    found = shutil.which("rsrc")
    if found:
        return found
    candidates = []
    result = run([go, "env", "GOPATH"], env=env, capture=True)
    if result.returncode == 0:
        for entry in (result.stdout or "").strip().splitlines():
            if entry.strip():
                candidates.append(Path(entry.strip()) / "bin")
    candidates.append(Path.home() / "go" / "bin")
    name = "rsrc.exe" if os.name == "nt" else "rsrc"
    for folder in candidates:
        candidate = folder / name
        if candidate.exists():
            return str(candidate)
    fail("找不到 rsrc，先跑 go install github.com/akavel/rsrc@latest 安装")


def detect_environment(env, check_mode=False):
    step(1, "环境检查")
    go = shutil.which("go")
    if not go:
        for candidate in (Path("C:/Program Files/Go/bin/go.exe"), Path("C:/Go/bin/go.exe")):
            if candidate.exists():
                go = str(candidate)
                break
    if not go:
        fail("未检测到 go，请安装 Go 并加入 PATH")

    info(f"  Go      : {tool_version(go, ['version'], 'go version ')}")
    info("  目标    : windows/amd64")
    info(f"  项目    : {ROOT}")

    sources = go_sources()
    if not sources:
        fail("未找到 Go 源文件，确认在项目根目录运行")
    info(f"  源文件  : {len(sources)} 个")

    rsrc = None
    if check_mode:
        info("  --check 模式：跳过图标、rsrc 检查与产物占用处理")
    else:
        if not ICON_PNG.exists():
            fail(f"缺少图标文件：{ICON_PNG}")
        if not MANIFEST.exists():
            fail(f"缺少清单文件：{MANIFEST}")
        rsrc = find_rsrc(go, env)
        info(f"  rsrc    : {rsrc}")
        release_binary(BIN_DIR / BINARY)
    info()
    return go, sources, rsrc


def ensure_dependencies(go):
    step(2, "依赖完整性")
    if not (ROOT / "go.sum").exists():
        fail("go.sum 缺失，无法保证可复现构建")
    info("  go mod download ...")
    if run([go, "mod", "download"]).returncode != 0:
        fail("go mod download 失败，检查 GOPROXY 或网络")
    if run([go, "mod", "verify"]).returncode != 0:
        fail("go mod verify 未通过，依赖可能被篡改或缓存损坏")
    info("  依赖已就绪")
    info()


def check_format(sources, fix, skip_check=False):
    if skip_check:
        return
    step(3, "代码格式")
    if fix:
        info("  gofmt -w ...")
        if run(["gofmt", "-w", *sources]).returncode != 0:
            fail("gofmt 改写失败")
        goimports = shutil.which("goimports")
        if goimports:
            info("  goimports -w ...")
            if run([goimports, "-w", *sources]).returncode != 0:
                fail("goimports 整理 import 失败")
        else:
            info("  未装 goimports，跳过 import 分组整理")
    result = run(["gofmt", "-l", *sources], capture=True)
    if result.returncode != 0:
        fail("gofmt 检查失败")
    unformatted = [line for line in (result.stdout or "").splitlines() if line.strip()]
    if unformatted:
        info("  以下文件未格式化：")
        for line in unformatted:
            info(f"    {line}")
        fail("代码未格式化，运行 python build.py --fix 自动修正")
    info("  格式检查通过")
    info()


def static_checks(go, skip_check=False):
    if skip_check:
        return
    step(4, "静态检查")
    info("  go vet ./...")
    if run([go, "vet", "./..."]).returncode != 0:
        fail("go vet 未通过")
    staticcheck = shutil.which("staticcheck")
    if staticcheck:
        info("  staticcheck ./...")
        if run([staticcheck, "./..."]).returncode != 0:
            fail("staticcheck 未通过")
    else:
        info("  未安装 staticcheck，跳过（go install honnef.co/go/tools/cmd/staticcheck@latest）")
    info()


def run_tests(go, skip):
    step(5, "单元测试")
    if skip:
        info("  已按 --skip-tests / --skip-check 跳过")
        info()
        return
    info("  go test ./...")
    if run([go, "test", "./..."]).returncode != 0:
        fail("单元测试未通过，先修复再构建")
    info()


def running_pids(name):
    """返回正在运行的同名进程号。"""
    try:
        result = subprocess.run(
            ["tasklist", "/FI", f"IMAGENAME eq {name}", "/FO", "CSV", "/NH"],
            capture_output=True, text=True,
        )
    except OSError:
        return []
    pids = []
    for line in (result.stdout or "").splitlines():
        cells = [c.strip('" ') for c in line.split('","')]
        if len(cells) >= 2 and cells[0].lower() == name.lower() and cells[1].isdigit():
            pids.append(cells[1])
    return pids


def close_running_app(name):
    """强制结束正在运行的旧程序：进程不退，编译出的 exe 写不进 bin/。"""
    pids = running_pids(name)
    if not pids:
        return
    info(f"  检测到 {name} 正在运行（进程 {', '.join(pids)}），先结束它")
    for pid in pids:
        try:
            subprocess.run(["taskkill", "/PID", pid, "/F"], capture_output=True, text=True)
        except OSError as exc:
            info(f"    结束进程 {pid} 失败：{exc}")
    for _ in range(50):  # 等进程真正退出，最多 5 秒
        if not running_pids(name):
            return
        time.sleep(0.1)
    fail(f"无法结束 {name}（进程 {', '.join(pids)}），请手动关闭后重试")


def release_binary(path):
    """构建开始前就把占用问题解决掉：结束旧程序，并确认产物可写。"""
    close_running_app(path.name)
    if not path.exists():
        return
    try:
        with open(path, "r+b"):
            return
    except PermissionError:
        fail(f"{path.name} 仍被占用或不可写，请关闭占用它的程序后重试")
    except OSError as exc:
        fail(f"无法访问 {path.name}：{exc}")


def png_chunk(kind, data):
    """构造一个 PNG 数据块。"""
    return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xFFFFFFFF)


def encode_png(width, height, pixels):
    """把 RGBA 像素编码成 PNG。"""
    raw = b"".join(b"\x00" + pixels[y * width * 4:(y + 1) * width * 4] for y in range(height))
    ihdr = struct.pack(">IIBBBBB", width, height, 8, 6, 0, 0, 0)
    return (
        b"\x89PNG\r\n\x1a\n"
        + png_chunk(b"IHDR", ihdr)
        + png_chunk(b"IDAT", zlib.compress(raw, 9))
        + png_chunk(b"IEND", b"")
    )


def decode_rgba_png(data):
    """解码 8 位非交错 RGBA PNG，返回 (宽, 高, 逐行像素)。"""
    if data[:8] != b"\x89PNG\r\n\x1a\n":
        raise ValueError("图标不是 PNG 文件")
    pos = 8
    idat = bytearray()
    width = height = 0
    while pos < len(data):
        size = struct.unpack_from(">I", data, pos)[0]
        kind = data[pos + 4:pos + 8]
        chunk = data[pos + 8:pos + 8 + size]
        pos += 12 + size
        if kind == b"IHDR":
            width, height, depth, color, comp, filt, interlace = struct.unpack(">IIBBBBB", chunk)
            if (depth, color, comp, filt, interlace) != (8, 6, 0, 0, 0):
                raise ValueError("图标必须是 8 位非交错 RGBA PNG")
        elif kind == b"IDAT":
            idat.extend(chunk)
        elif kind == b"IEND":
            break
    raw = zlib.decompress(bytes(idat))
    stride = width * 4
    rows = []
    prev = bytearray(stride)
    p = 0
    for _ in range(height):
        filt = raw[p]
        p += 1
        line = bytearray(raw[p:p + stride])
        p += stride
        for i in range(stride):
            a = line[i - 4] if i >= 4 else 0
            b = prev[i]
            c = prev[i - 4] if i >= 4 else 0
            if filt == 1:
                line[i] = (line[i] + a) & 0xFF
            elif filt == 2:
                line[i] = (line[i] + b) & 0xFF
            elif filt == 3:
                line[i] = (line[i] + ((a + b) >> 1)) & 0xFF
            elif filt == 4:
                q = a + b - c
                pa, pb, pc = abs(q - a), abs(q - b), abs(q - c)
                pr = a if pa <= pb and pa <= pc else (b if pb <= pc else c)
                line[i] = (line[i] + pr) & 0xFF
            elif filt != 0:
                raise ValueError(f"不支持的 PNG 行过滤器：{filt}")
        rows.append(bytes(line))
        prev = line
    return width, height, rows


def resize_rgba(rows, width, height, size):
    """用预乘 alpha 的区域平均缩放图标，避免透明边缘发黑。"""
    out = bytearray()
    for y in range(size):
        y0 = y * height // size
        y1 = max(y0 + 1, (y + 1) * height // size)
        for x in range(size):
            x0 = x * width // size
            x1 = max(x0 + 1, (x + 1) * width // size)
            r = g = b = a = n = 0
            for yy in range(y0, y1):
                row = rows[yy]
                for xx in range(x0, x1):
                    i = xx * 4
                    alpha = row[i + 3]
                    r += row[i] * alpha
                    g += row[i + 1] * alpha
                    b += row[i + 2] * alpha
                    a += alpha
                    n += 1
            if a == 0:
                out.extend(b"\x00\x00\x00\x00")
            else:
                out.extend((r // a, g // a, b // a, a // n))
    return bytes(out)


def png_to_ico(data):
    """把 assets/icon.png 转成多尺寸 PNG 载荷的 ICO 图标资源。"""
    width, height, rows = decode_rgba_png(data)
    images = [encode_png(size, size, resize_rgba(rows, width, height, size)) for size in ICON_SIZES]
    out = bytearray(struct.pack("<HHH", 0, 1, len(images)))
    offset = 6 + 16 * len(images)
    for size, png in zip(ICON_SIZES, images):
        dim = size % 256  # 256 在 ICO 目录里记为 0
        out.extend(struct.pack("<BBBBHHII", dim, dim, 0, 0, 1, 32, len(png), offset))
        offset += len(png)
    for png in images:
        out.extend(png)
    return bytes(out)


def set_group_icon_id(syso_path):
    """把 COFF 资源里的 RT_GROUP_ICON ID 改为 1，供系统与 MyGo 按 ID 1 加载图标。"""
    data = bytearray(syso_path.read_bytes())
    nsections = struct.unpack_from("<H", data, 2)[0]
    opt_size = struct.unpack_from("<H", data, 16)[0]
    raw = size = None
    for i in range(nsections):
        off = 20 + opt_size + i * 40
        if data[off:off + 8].rstrip(b"\0") == b".rsrc":
            size = struct.unpack_from("<I", data, off + 16)[0]
            raw = struct.unpack_from("<I", data, off + 20)[0]
            break
    if raw is None or size is None:
        raise ValueError("rsrc 生成的资源文件缺少 .rsrc 段")

    def entries(rel):
        at = raw + (rel & 0x7FFFFFFF)
        count = sum(struct.unpack_from("<HH", data, at + 12))
        return [(struct.unpack_from("<II", data, at + 16 + 8 * j), at + 16 + 8 * j) for j in range(count)]

    for (type_id, group_off), _ in entries(0):
        if type_id != 14:  # RT_GROUP_ICON
            continue
        for _, id_field in entries(group_off):
            struct.pack_into("<I", data, id_field, 1)
        syso_path.write_bytes(data)
        return
    raise ValueError("rsrc 生成的资源文件缺少 RT_GROUP_ICON")


def build(go, rsrc, version, env):
    step(6, "构建与校验")
    BIN_DIR.mkdir(parents=True, exist_ok=True)
    target = BIN_DIR / BINARY

    # 生成图标资源并链接进 exe：.syso 必须放在 main 包目录里，go build 才会自动链接。
    with tempfile.TemporaryDirectory() as tmp:
        ico = Path(tmp) / "icon.ico"
        ico.write_bytes(png_to_ico(ICON_PNG.read_bytes()))
        resources = [
            rsrc,
            f"-manifest={MANIFEST}",
            f"-ico={ico}",
            "-arch=amd64",
            f"-o={SYSO}",
        ]
        try:
            if run(resources, env=env).returncode != 0:
                fail("rsrc 生成资源失败")
            set_group_icon_id(SYSO)

            # 版本号等经官方 ldflags 注入 mygo，界面与更新检查用 mygo.App.Version() 读取。
            ldflags = " ".join([
                "-s -w -H=windowsgui",
                f"-X github.com/egoist/mygo.packageName={APP_NAME}",
                f"-X github.com/egoist/mygo.packageVersion={version}",
                f"-X github.com/egoist/mygo.packageIdentifier={CONFIG['identifier']}",
                "-X github.com/egoist/mygo.production=1",
            ])
            cmd = [
                go,
                "build",
                "-tags=" + BUILD_TAG,
                "-trimpath",
                "-ldflags", ldflags,
                "-o", str(target),
                ".",
            ]
            info(f"  go build -trimpath -ldflags=\"{ldflags}\" -o {target}")
            if run(cmd, env=env).returncode != 0:
                fail("编译失败")
        finally:
            SYSO.unlink(missing_ok=True)

    if not target.exists():
        fail("编译报告成功但未找到产物")

    # 自动更新 SHA256 校验文件，与发行版附件一一对应。
    digest = hashlib.sha256(target.read_bytes()).hexdigest()
    checksum = target.with_name(target.name + ".sha256")
    checksum.write_bytes(f"{digest}  {target.name}\n".encode("utf-8"))

    # 更新清单随发行版附件一起上传，客户端从 releases/latest/download/latest.json 读取。
    tag = f"v{version}"
    manifest = target.with_name(LATEST_MANIFEST)
    manifest.write_bytes((json.dumps({
        "version": version,
        "tag": tag,
        "published_at": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "assets": {
            "windows-amd64": {
                "name": target.name,
                "url": f"https://github.com/{RELEASE_REPO}/releases/download/{tag}/{target.name}",
                "size": target.stat().st_size,
                "sha256": digest,
            },
        },
    }, ensure_ascii=False, indent=2) + "\n").encode("utf-8"))

    size_mb = target.stat().st_size / 1024 / 1024
    info()
    info("  构建成功")
    info(f"    程序    : {target}")
    info(f"    校验    : {checksum}")
    info(f"    清单    : {manifest}")
    info(f"    版本    : {version}（mygo.json / -X 注入）")
    info(f"    体积    : {size_mb:.2f} MB")
    info(f"    SHA256  : {digest}")
    info()


def main():
    try:
        sys.stdout.reconfigure(encoding="utf-8")
        sys.stderr.reconfigure(encoding="utf-8")
    except (AttributeError, OSError):
        pass

    version, options = parse_args(sys.argv[1:])
    info("=" * 56)
    info("WinMTR-Go · 构建")
    info(f"模块 {GO_MODULE}   版本 {version}")
    info("=" * 56)
    info()

    env = build_env()
    go, sources, rsrc = detect_environment(env, options["check"])
    ensure_dependencies(go)
    check_format(sources, options["fix"], options["skip_check"])
    static_checks(go, options["skip_check"])
    run_tests(go, options["skip_tests"] or options["skip_check"])
    if options["check"]:
        info("--check 模式：检查与测试已通过，跳过编译。")
        pause_before_exit()
        return
    build(go, rsrc, version, env)

    info("全部步骤完成。")
    pause_before_exit()


if __name__ == "__main__":
    try:
        main()
    except ValueError as exc:
        fail(str(exc))
    except KeyboardInterrupt:
        info()
        info("已取消构建。")
        sys.exit(1)
