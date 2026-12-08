# WinMTR-Go

WinMTR 的 Go 重制版：网络路径质量分析（MTR）工具。基于 Windows IP Helper 的 `IcmpSendEcho`，与原版 WinMTR 及系统 tracert 完全相同的探测机制，实时统计每一跳的丢包率与延迟。

单文件二进制交付，无运行时依赖。界面由 MyGo（github.com/egoist/mygo）native UI 纯 Go 自绘：无 CGo、无浏览器内核，不依赖外部运行时。

## 功能

- 30 跳并发探测，每 TTL 一个常驻 goroutine，逐跳实时统计：丢包率、发送/接收、最佳/平均/最差/最近延迟
- 查询历史：输入过的目标自动记录（最多 10 条，最新在前，持久化到 `%AppData%\winmtr-go\querylist.txt`）；点击输入框、键入或按 ↑/↓ 展开下拉，悬停与方向键高亮，回车按高亮项或输入内容开始探测，点击记录仅填入目标；每条可单独删除，也可一键清除全部
- 目标输入宽容：直接粘贴 `http://218.85.152.99:8080/`、`https://example.com/path`、`example.com:8005` 均可，自动提取主机名/IP，协议、端口、路径不影响解析
- 高 DPI 适配：窗口尺寸与字号随系统 DPI 缩放
- 运行参数可调（选项对话框，即时生效）：探测间隔 0.1~10 秒、Ping 大小 1~1024 字节、列表最大主机数（1~30）、是否反向解析主机名
- 选项持久化：全部选项自动保存到 `%AppData%\winmtr-go\config.toml`（TOML，可手工编辑），重启免重填
- 归属地列：主机名后显示每跳 IP 归属地（国家/省/市/区县/运营商，数据源 aimole `/api/v1/ip`，需在选项中配置 API Key）；保留地址本地标注「局域网 / 本机」，不耗配额；每个 IP 全程只查一次，探测跑多久都不会重复请求
- 结果一键复制（TSV，可直接粘贴进 Excel）或导出 txt
- 统计可随时一键重置
- 手动检查更新：点击页脚「检查更新」按选项里选定的来源（GitHub / GitCode，默认 GitHub）查询发行版（30 秒冷却），有新版本时点击下载、校验 SHA256 后由辅助进程覆盖并重启
- 路径变化自动重置该跳统计，与 WinMTR 行为一致
- 无响应的跳原样保留在路径中（不跳号、不截断），并区分「请求超时」与「ICMP 请求被拒绝」等真实错误，不会一律误报成主机没有响应

## 系统要求

- Windows 10 1607 或更高
- 不需要管理员权限
- 不需要 CGo 工具链

## 使用

双击 `bin/winmtr-go.exe` 打开图形界面，输入目标主机（域名或 IPv4，也接受带协议/端口的 URL），点击「开始」。

输入过的目标会自动记入查询历史（最多 10 条，重启保留）：点击输入框或按 ↑/↓ 从下拉中选取，也可单条删除或一键清空。

探测进行中，标题栏右侧显示「运行中 · 目标 (IP) · 已发送 N 个探测包」；停止后不再常驻状态文字，结束提示由系统级 toast 统一弹出，与复制、导出等提示一致。

首次使用归属地列：打开「选项」，填入 aimole 的 API Key（获取与文档见 https://www.aimole.cn/docs ）后保存即可；未配置时归属地列显示「未知」，局域网网关跳不受影响、照常标注。API Key 以明文保存在 `config.toml`，请勿在共享机器上使用长期有效的 Key。

选项对话框可按 `Esc` 关闭。

## 构建

需要 Go 1.27+ 与 Python 3.8+，仅支持在 Windows 上构建。推荐直接运行仓库根目录的 `build.py`（环境检查、依赖校验、格式/静态检查、单元测试、编译与 SHA256 一条龙；旧程序还在运行会在第一步就结束它），或手工：

```
python build.py                # 版本号取自 internal/params/params.go
python build.py 0.2.7          # 指定版本号
python build.py --fix          # 先自动 gofmt/goimports
python build.py --check        # 只跑检查与测试
go build -trimpath -ldflags "-s -w -H=windowsgui -X github.com/abluns/winmtr-go/internal/params.AppVersion=0.2.7" -o bin/winmtr-go.exe .
```

`-H=windowsgui` 将二进制设为 GUI 子系统，双击启动不弹控制台（省略会回归黑框问题）；`-s -w` 去除符号表与 DWARF 调试信息以减小体积；`-trimpath` 去除本地绝对路径。

质量门禁：

```
gofmt -l .
go vet ./...
go test ./...
```

exe 文件图标由 `rsrc_windows_amd64.syso` 提供（构建时自动链接进 PE 资源节），
运行时窗口/任务栏图标与标题栏 LOGO 直接使用 `assets/icon.png`。若修改了
`assets/icon.ico`，需重新生成资源对象后再构建：

```
go run github.com/akavel/rsrc@latest -ico assets/icon.ico -o rsrc_windows_amd64.syso
```

开发用离屏快照（headless 渲染界面 PNG，用于评审/自查，不走 PrintWindow）。
作为测试运行，默认跳过；设置 `WINMTR_SHOT_DIR` 才生成（相对路径以 `tests/` 为基准）：

```
WINMTR_SHOT_DIR=../shots go test ./tests -run TestShot -v
```

## 项目结构

```
main.go                     程序入口：窗口创建、启动参数、更新辅助进程分支
icon.go                     图标资源：嵌入 PNG，交给 internal/ui 解码 LOGO
build.py                    一键构建脚本（检查、测试、编译、SHA256）
assets/icon.png             运行时窗口图标与标题栏 LOGO
assets/icon.ico             exe 文件图标源文件（rsrc 生成资源对象用）
rsrc_windows_amd64.syso     编译时自动链接的资源对象（exe 文件图标）
internal/engine/            探测引擎：IcmpSendEcho 封装、统计、主机名提取
internal/geo/               归属地查询：aimole API 客户端、IP 级缓存、保留地址本地判定
internal/config/            TOML 配置与查询历史读写（%AppData%\winmtr-go\config.toml、querylist.txt）
internal/ui/                MyGo 界面：主题、标题栏、控制条、结果表格、对话框、toast、更新入口
internal/params/            集中存放可调参数：窗口与界面、引擎取值范围、更新与镜像、归属地、各处超时
internal/update/            GitHub / GitCode 发行版检查、下载校验（SHA256）
internal/apply/             覆盖安装：更新辅助进程替换 exe 并重启
internal/updatemirror/      更新请求的镜像回退：直连 GitHub 无响应时依次改走镜像
tests/                      全部单元测试（引擎、归属地、界面、配置、更新与镜像回退）
tests/shot_test.go          离屏界面快照测试（设置 WINMTR_SHOT_DIR 后运行）
```

## 技术说明

- 中间跳的 Time Exceeded 回包在 Windows 原始套接字上收不到（golang/go#38427），因此探测直接走 IP Helper 的 `IcmpSendEcho`，与 WinMTR 的 ICMP.DLL 同源，无需管理员权限
- 仅 IPv4 目标；`IP_SUCCESS` 与 `IP_TTL_EXPIRED_TRANSIT` 计为有效回应，判定逻辑与 WinMTR 一致
- 归属地接口不做本地节流：请求频率上限由接口按 Key 等级执行，本程序只以 IP 级缓存保证不重复请求

## 更新

点击页脚「检查更新」时才请求发行版接口，地址按选项对话框里的「更新源」决定（GitHub 默认，可切到 GitCode），不在启动时自动检查，避免用户量上来后频繁请求触发接口限流；失败不影响使用，页脚版本号后显示状态：`检查更新` / `正在检查更新…` / `已是最新版本` / `发现新版本 x.y.z，点击下载更新`。

- 点击状态文字：有更新时弹确认框，否则重新检查；两次检查间隔至少 30 秒，冷却期内点击只弹 toast 提示「刚检查过，请稍后再试（剩余 x 秒）」，每次点击刷新剩余秒数，状态文字保持原样，不发起请求
- 下载到系统临时目录，优先用发行版附件的 `sha256` digest（GitHub 与 GitCode 都带），没有时回退 `.sha256` 文件；两者都没有则拒绝更新
- 校验通过后启动辅助进程，等主程序退出再原子覆盖 exe 并重启；安装记录写入 `config.toml` 的 `installed_release` / `installed_release_at`，同版本重发（时间更晚）才提示，避免同一版本反复打扰
- 发行版约定：tag 为 `v<版本号>`，附带 `winmtr-go.exe` 与 `winmtr-go.exe.sha256`（`build.py` 构建时自动生成后者）
- 请求先直连 GitHub，5 秒内没有响应（含连接与 TLS 握手）就按顺序改走镜像；直连失败过一次后，本次运行的后续请求先走镜像，镜像都不行再回退直连。直连只要有应答（哪怕 404）就以直连为准，镜像答 4xx 视为它代理不了这个地址、接着试下一个。镜像只换地址，下载内容仍按 SHA256 校验
- 镜像列表在选项对话框的「CDN加速镜像」里（仅更新源为 GitHub 时显示）（落盘为 `config.toml` 的 `update_mirrors`），逗号分隔、按顺序尝试，默认 `https://ghfast.top/,https://gh-proxy.com/`（前者下载快但不代理 `api.github.com`，查发行版靠后者）；留空则只直连，非 HTTPS 的项会被忽略并提示。GitCode 来源不走镜像
- 镜像只换地址：请求里不会带 `Authorization` / `Cookie`，令牌只发给原地址；直连证书校验失败时不会改走镜像
