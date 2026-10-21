# WinMTR-Go

WinMTR 的 Go 重制版：网络路径质量分析（MTR）工具。基于 Windows IP Helper 的 `IcmpSendEcho`，与原版 WinMTR 及系统 tracert 完全相同的探测机制，实时统计每一跳的丢包率与延迟。

单文件二进制交付，无运行时依赖。界面由 Gio（gioui.org）纯 Go 自绘：无 CGo，不依赖外部运行时。

## 功能

- 30 跳并发探测，每 TTL 一个常驻 goroutine，逐跳实时统计：丢包率、发送/接收、最佳/平均/最差/最近延迟
- 目标输入宽容：直接粘贴 `http://218.85.152.99:8080/`、`https://example.com/path`、`example.com:8005` 均可，自动提取主机名/IP，协议、端口、路径不影响解析
- 高 DPI 适配：Gio 线程级 PerMonitorV2，窗口尺寸与字号随系统 DPI 缩放
- 运行参数可调（选项对话框，即时生效）：探测间隔 0.1~10 秒、Ping 大小 1~1024 字节、列表最大主机数（1~30）、是否反向解析主机名
- 选项持久化：全部选项自动保存到 `%AppData%\winmtr-go\config.ini`（纯文本 INI，可手工编辑），重启免重填
- 归属地列：主机名后显示每跳 IP 归属地（国家/省/市/区县/运营商，数据源 aimole `/api/v1/ip`，需在选项中配置 API Key）；保留地址本地标注「局域网 / 本机」，不耗配额；每个 IP 全程只查一次，探测跑多久都不会重复请求
- 结果一键复制（TSV，可直接粘贴进 Excel）或导出 txt
- 统计可随时一键重置
- 路径变化自动重置该跳统计，与 WinMTR 行为一致

## 系统要求

- Windows 10 1607 或更高
- 不需要管理员权限
- 不需要 CGo 工具链

## 使用

双击 `WinMTR-Go.exe` 打开图形界面，输入目标主机（域名或 IPv4，也接受带协议/端口的 URL），点击「开始」。

首次使用归属地列：打开「选项」，填入 aimole 的 API Key（获取与文档见 https://www.aimole.cn/docs ）后保存即可；未配置时归属地列显示「未知」，局域网网关跳不受影响、照常标注。API Key 以明文保存在 `config.ini`，请勿在共享机器上使用长期有效的 Key。

选项与许可证对话框可按 `Esc` 关闭。

## 构建

需要 Go 1.27+。推荐直接运行仓库根目录的 `build.cmd`（已带必要参数），或手工：

```
go build -trimpath -ldflags "-s -w -H=windowsgui" -o WinMTR-Go.exe .
```

`-H=windowsgui` 将二进制设为 GUI 子系统，双击启动不弹控制台（省略会回归黑框问题）；`-s -w` 去除符号表与 DWARF 调试信息以减小体积；`-trimpath` 去除本地绝对路径。

质量门禁：

```
gofmt -l .
go vet ./...
go test ./...
```

图标由 `rsrc.syso` 提供（构建时自动链接）。若修改了 `icon.ico`，需重新生成后再构建：

```
go run github.com/akavel/rsrc@latest -ico icon.ico -o rsrc.syso
```

开发用离屏快照（headless 渲染界面 PNG，用于评审/自查，不走 PrintWindow）：

```
WinMTR-Go.exe --shot <输出目录>
```

## 项目结构

```
main.go               程序入口、窗口生命周期、快照/事件循环
ui.go                 Gio 界面：表格、表头拖宽、选项对话框、tooltip
native.go             Win32 交互：窗口图标、保存对话框、浏览器跳转（裸 syscall，无 CGo）
trace.go              探测引擎：IcmpSendEcho 封装、统计、主机名提取
geo.go                归属地查询：aimole API 客户端、IP 级缓存、保留地址本地判定
config.go             INI 配置读写（%AppData%\winmtr-go\config.ini，纯 stdlib）
shot.go               --shot 离屏渲染快照（开发用）
icon.ico              图标源文件
rsrc.syso             编译时自动链接的资源对象（图标）
build.cmd             构建脚本
LICENSE               许可证全文（MIT + Commons Clause，构建时嵌入二进制）
main_test.go          离屏回归测试（布局坐标、交互、配置往返）
trace_test.go         探测引擎回归测试（路径切换统计、runID 丢弃迟到回写、参数收敛）
geo_test.go           归属地离线回归测试（注入 RoundTripper，不联网）
extract_host_test.go  主机名提取的单元测试
```

## 技术说明

- 中间跳的 Time Exceeded 回包在 Windows 原始套接字上收不到（golang/go#38427），因此探测直接走 IP Helper 的 `IcmpSendEcho`，与 WinMTR 的 ICMP.DLL 同源，无需管理员权限
- 仅 IPv4 目标；`IP_SUCCESS` 与 `IP_TTL_EXPIRED_TRANSIT` 计为有效回应，判定逻辑与 WinMTR 一致
- 归属地接口不做本地节流：请求频率上限由接口按 Key 等级执行，本程序只以 IP 级缓存保证不重复请求

## 许可证

MIT + Commons Clause：在 MIT 的基础上追加 Commons Clause v1.0 条件——不得收费销售本软件，也不得以其为核心价值提供收费服务（含托管、咨询/支持）；个人使用、修改与非商业分发不受影响。完整文本见根目录 `LICENSE`，程序内点击页脚「MIT + Commons Clause」可随时查看。
