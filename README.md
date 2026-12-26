<p align="center">
  <img src="assets/icon.png" width="96" height="96" alt="WinMTR-Go">
</p>

<h1 align="center">WinMTR-Go</h1>

<p align="center">WinMTR 的 Go 重制版：网络路径质量分析（MTR）工具，原生界面，开箱即用。</p>

<p align="center">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.27.3-00ADD8?logo=go&logoColor=white">
  <img alt="Platform" src="https://img.shields.io/badge/Windows-10%20%2F%2011%20x64-0078D6?logo=windows&logoColor=white">
  <img alt="MyGo" src="https://img.shields.io/badge/UI-MyGo-4F46E5">
</p>

## 简介

WinMTR-Go 使用 Go 与 [MyGo](https://mygo.run/zh) 原生自绘界面开发，基于 Windows IP Helper 的 `IcmpSendEcho` 探测网络路径，与原版 WinMTR 及系统 `tracert` 的探测机制一致，实时统计每一跳的丢包率与延迟。单文件二进制交付，无运行时依赖。

## 功能

| 模块 | 能力 |
|---|---|
| 路径探测 | 30 跳并发探测，每 TTL 一个常驻 goroutine，逐跳实时统计丢包率、发送/接收与最佳/平均/最差/最近延迟；路径变化自动重置该跳统计 |
| 目标解析 | 输入宽容，直接粘贴 URL、带协议/端口/路径的地址均可自动提取主机名或 IPv4 |
| 查询历史 | 输入过的目标自动记录（最多 10 条，最新在前，持久化到 `%AppData%\com.aimole.winmtr-go\querylist.txt`）；支持下拉选取、悬停与方向键高亮、回车探测、单条删除与一键清空 |
| 归属地 | 主机名后显示每跳 IP 归属地（国家/省/市/区县/运营商）；保留地址本地标注「局域网 / 本机」，不耗配额；每个 IP 全程只查一次 |
| 运行参数 | 选项对话框即时生效：探测间隔 0.1~10 秒、Ping 大小 1~1024 字节、列表最大主机数 1~30、是否反向解析主机名；全部选项自动保存到 `config.toml` |
| 结果处理 | 统计可随时一键重置；结果支持一键复制 TSV（可直接粘贴进 Excel）或导出 txt |
| 异常显示 | 无响应的跳原样保留在路径中（不跳号、不截断），并区分「请求超时」与「ICMP 请求被拒绝」等真实错误 |
| 界面适配 | 高 DPI 适配，窗口尺寸与字号随系统 DPI 缩放；选项对话框可按 `Esc` 关闭 |
| 软件设置 | 更新源（GitHub / GitCode）与单个 CDN 加速地址配置，内置带 SHA256 校验的自动更新 |

## 快速开始

从 Releases 下载最新 `winmtr-go.exe` 运行；如附带 `.sha256` 文件，可用于校验完整性。

需要 64 位 Windows 10/11，无需管理员权限与 CGo 工具链。

## 使用

双击 `winmtr-go.exe` 打开图形界面，输入目标主机（域名或 IPv4，也接受带协议、端口、路径的 URL），点击「开始」。也可以带目标参数启动，直接进入探测：

```sh
winmtr-go.exe 223.5.5.5
```

输入过的目标会自动记入查询历史（最多 10 条，重启保留）：点击输入框、键入或按 ↑/↓ 展开下拉，悬停与方向键高亮，回车按高亮项或输入内容开始探测，点击记录仅填入目标；每条可单独删除，也可一键清除全部。

探测进行中，标题栏右侧显示「运行中 · 目标 (IP) · 已发送 N 个探测包」；停止后不再常驻状态文字，结束提示由系统级 toast 统一弹出，与复制、导出等提示一致。

首次使用归属地列：打开「选项」，填入 aimole 的 API Key（获取与文档见 https://www.aimole.cn/docs ）后保存即可；未配置时归属地列显示「未知」，局域网网关跳不受影响、照常标注。

## 构建

环境要求：Go 1.27.3 或更高、Python 3、[rsrc](https://github.com/akavel/rsrc)。

```sh
python build.py                # 完整检查并构建，版本号取自 mygo.json
python build.py 0.3.0          # 指定版本号
python build.py --fix          # 构建前整理 gofmt / goimports
python build.py --skip-tests   # 跳过单元测试
python build.py --skip-check   # 跳过格式、静态检查与单元测试
python build.py --check        # 只跑检查与测试
```

构建脚本依次执行环境检查、依赖校验、代码格式检查、静态检查、单元测试、图标资源生成与编译，自动生成校验文件与更新清单；旧程序还在运行会在第一步就结束它。仅支持在 Windows 上构建，手工编译可用：

```sh
go build -trimpath -tags=mygo_nowebview -ldflags "-s -w -H=windowsgui -X github.com/egoist/mygo.packageName=WinMTR-Go -X github.com/egoist/mygo.packageVersion=0.3.0 -X github.com/egoist/mygo.packageIdentifier=com.aimole.winmtr-go -X github.com/egoist/mygo.production=1" -o bin/winmtr-go.exe .
```

`-H=windowsgui` 将二进制设为 GUI 子系统，双击启动不弹控制台；`-s -w` 去除符号表与 DWARF 调试信息以减小体积；`-trimpath` 去除本地绝对路径。

产物位于 `bin/`：

- `winmtr-go.exe`
- `winmtr-go.exe.sha256`
- `latest.json`（更新清单，发布 Release 时需与 exe、sha256 一并上传为附件）

版本号规则为 `大版本.小版本.修订`，发行 tag 为 `v<版本号>`，例如 `0.3.0` 对应 `v0.3.0`；同一天多次发布时追加第四段序号，例如 `0.3.0.1`，更新检查按数字逐段比较，第四段更大会正常提示更新。

exe 文件图标在构建时由 `build.py` 从 `assets/icon.png` 生成多尺寸 ICO，再用 rsrc 生成临时的 `rsrc_windows_amd64.syso` 链接进 PE 资源节，构建结束（无论成功或失败）都会删除根目录的临时 syso；运行时窗口/任务栏图标与标题栏 LOGO 同样使用 `assets/icon.png`，由 `assets/assets.go` 嵌入。直接 `go build` 不会带 exe 图标，需要图标时请改用 `build.py`。

## 配置与数据

| 路径 | 说明 |
|---|---|
| `%AppData%\com.aimole.winmtr-go\config.toml` | 选项配置（TOML）：探测参数、归属地 API Key、更新源、CDN 加速地址与安装记录，可手工编辑 |
| `%AppData%\com.aimole.winmtr-go\querylist.txt` | 查询历史（每行一条，最新在前，最多 10 条） |
| `%AppData%\com.aimole.winmtr-go\winmtr-go.log` | 运行日志：检查更新失败等诊断信息 |


API Key 以明文保存在 `config.toml`，请勿在共享机器上使用长期有效的 Key。保存配置时会保留手工添加的未知键；配置文件解析失败时不会覆盖原文件，本次启动按默认值运行。

## 开发

质量门禁：

```sh
gofmt -l .
go vet ./...
go test ./...
```

离屏界面快照测试默认跳过；设置 `WINMTR_SHOT_DIR` 后才生成界面 PNG（相对路径以 `tests/` 为基准）：

```sh
WINMTR_SHOT_DIR=../shots go test ./tests -run TestShot -v
```

主要目录：

```text
main.go                     程序入口：窗口创建、启动参数、更新辅助进程分支
build.py                    一键构建脚本（检查、测试、图标资源、编译、校验文件与更新清单）
mygo.json                   应用配置：应用名、slug、identifier、版本号与图标路径
assets/icon.png             图标源文件：窗口/任务栏图标、标题栏 LOGO 与 exe 文件图标
assets/assets.go            图标资源包：嵌入 icon.png，供主程序与离屏快照测试解码 LOGO
internal/engine/            探测引擎：IcmpSendEcho 封装、统计、主机名提取
internal/geo/               归属地查询：aimole API 客户端、IP 级缓存、保留地址本地判定
internal/config/            TOML 配置、查询历史与运行日志读写（config.toml、querylist.txt、winmtr-go.log）
internal/ui/                MyGo 界面：主题、标题栏、控制条、结果表格、对话框、toast、更新入口
internal/params/            集中存放可调参数：窗口与界面、引擎取值范围、更新与镜像、归属地、各处超时
internal/update/            GitHub / GitCode 发行版检查、下载校验（SHA256）与更新界面状态文案
internal/apply/             覆盖安装：更新辅助进程替换 exe 并重启
internal/winapi/            Windows 系统能力：版本检查（仅支持 Win10/11）与原生 MessageBox
internal/updatemirror/      更新请求的镜像回退：直连 GitHub 无响应时依次改走镜像
tests/                      全部单元测试（引擎、归属地、界面、配置、更新与镜像回退）
tests/shot_test.go          离屏界面快照测试（设置 WINMTR_SHOT_DIR 后运行）
```

## 技术说明

- 中间跳的 Time Exceeded 回包在 Windows 原始套接字上收不到（golang/go#38427），因此探测直接走 IP Helper 的 `IcmpSendEcho`，与 WinMTR 的 ICMP.DLL 同源，无需管理员权限
- 仅 IPv4 目标；`IP_SUCCESS` 与 `IP_TTL_EXPIRED_TRANSIT` 计为有效回应，判定逻辑与 WinMTR 一致
- 归属地接口不做本地节流：请求频率上限由接口按 Key 等级执行，本程序只以 IP 级缓存保证不重复请求

## 更新

点击页脚「检查更新」时才查询最新发行版，地址按选项对话框里的「更新源」决定（GitHub 默认，可切到 GitCode），不在启动时自动检查；GitHub 读取最新发行版附件里的 `latest.json` 更新清单，GitCode 走发行版接口；失败不影响使用，页脚版本号后显示状态：`检查更新` / `正在检查更新…` / `已是最新版本` / `发现新版本 x.y.z，点击下载更新`。

- 点击状态文字：有更新时弹确认框，否则重新检查；两次检查间隔至少 30 秒，冷却期内点击只弹 toast「请稍后再试 / 刚检查过更新，剩余 x 秒」，每次点击刷新剩余秒数，状态文字保持原样，不发起请求；已是最新或来源暂无发行版时弹 toast「已是最新版本 / 当前版本 vx.y.z 已是最新」
- 下载到系统临时目录，优先用清单或发行版附件自带的 `sha256`（GitHub 清单与 GitCode 都带），没有时回退 `.sha256` 文件；两者都没有则拒绝更新
- 校验通过后启动辅助进程，等主程序退出再原子覆盖 exe 并重启；安装记录写入 `config.toml` 的 `installed_release` / `installed_release_at`；GitHub 清单与 GitCode 都能拿到发行时间，同版本重发（时间更晚）才提示，避免同一版本反复打扰
- 发行版约定：tag 为 `v<版本号>`，附带 `winmtr-go.exe`、`winmtr-go.exe.sha256` 与 `latest.json`（`build.py` 构建时自动生成后两者，发布时需一并上传为 Release 附件）
- 请求先直连 GitHub，5 秒内没有响应（含连接与 TLS 握手）就改走镜像；直连失败过一次后，本次运行的后续请求先走镜像，镜像不行再回退直连。直连只要有应答（哪怕 404）就以直连为准，镜像答 4xx 视为它代理不了这个地址。镜像只换地址，下载内容仍按 SHA256 校验
- CDN 加速地址在选项对话框的「CDN加速地址」里（仅更新源为 GitHub 时显示），落盘为 `config.toml` 的 `update_mirror`，只能填单个 HTTPS 地址，默认 `https://gh-proxy.com/`；留空或非法时使用默认镜像（非法输入会提示）。镜像要能代理 GitHub 的 `latest.json` 与附件下载，GitCode 来源不走镜像
- 镜像只换地址：请求里不会带 `Cookie`；直连证书校验失败时不会改走镜像
