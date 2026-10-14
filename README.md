# WinMTR-Go

WinMTR 的 Go 重制版：网络路径质量分析（MTR）工具。基于 Windows IP Helper 的 `IcmpSendEcho`，与原版 WinMTR 及系统 tracert 完全相同的探测机制，实时统计每一跳的丢包率与延迟。

单文件二进制交付，无运行时依赖，界面由内嵌的 WebView2 渲染（前端页面编译进 exe）。

## 功能

- 30 跳并发探测，每 TTL 一个常驻 goroutine，逐跳实时统计：丢包率、发送/接收、最佳/平均/最差/最近延迟
- 目标输入宽容：直接粘贴 `http://218.85.152.99:8080/`、`https://example.com/path`、`example.com:8005` 均可，自动提取主机名/IP，协议、端口、路径不影响解析
- 高 DPI 适配（PerMonitorV2），启动时窗口尺寸随系统 DPI 缩放
- 运行参数可调（选项对话框，即时生效）：探测间隔 0.1~10 秒、Ping 大小 1~1024 字节、列表最大主机数、是否反向解析主机名
- 结果一键复制（TSV，可直接粘贴进 Excel）或导出 txt
- 统计可随时一键重置
- 路径变化自动重置该跳统计，与 WinMTR 行为一致

## 系统要求

- Windows 10 1607 或更高
- WebView2 运行时（Win10/11 一般已内置；缺失时自动回退系统浏览器打开）
- 不需要管理员权限

## 使用

双击 `WinMTR-Go.exe` 打开图形界面，输入目标主机（域名或 IPv4，也接受带协议/端口的 URL），点击「开始」。

命令行验证模式（单轮 traceroute，逐跳输出）：

```
WinMTR-Go.exe -cli example.com
```

## 构建

需要 Go 1.26+。`-ldflags "-s -w -H windowsgui"` 为必要参数：`-H windowsgui` 将二进制设为 GUI 子系统，双击启动时不会弹出控制台窗口（省略会回归黑框问题）；`-s -w` 去除符号表与 DWARF 调试信息以减小体积（出错时无法用调试器定位符号，属预期取舍）。

```
go build -ldflags "-s -w -H windowsgui" -o WinMTR-Go.exe .
```

质量门禁：

```
gofmt -l .
go vet ./...
go test ./...
```

若修改了图标（icon.ico）或 DPI 清单（app.manifest），需重新生成资源对象文件后再构建：

```
go install github.com/akavel/rsrc@latest
rsrc -manifest app.manifest -ico icon.ico -o rsrc_windows_amd64.syso -arch amd64
```

## 项目结构

```
main.go                  程序入口、GUI/CLI 分发、控制台接管
webview.go               WebView2 窗口创建与 DPI 缩放
server.go                本地 HTTP 服务与 API（state/start/stop/config/reset）
trace.go                 探测引擎：IcmpSendEcho 封装、统计、主机名提取
cli.go                   命令行验证模式
static/index.html        前端页面（go:embed 编译进二进制）
app.manifest             DPI 感知清单（PerMonitorV2）
icon.ico                 图标源文件
rsrc_windows_amd64.syso  编译时自动链接的资源对象（图标 + manifest）
extract_host_test.go     主机名提取的单元测试
```

## 技术说明

- 中间跳的 Time Exceeded 回包在 Windows 原始套接字上收不到（golang/go#38427），因此探测直接走 IP Helper 的 `IcmpSendEcho`，与 WinMTR 的 ICMP.DLL 同源，无需管理员权限
- 仅 IPv4 目标；`IP_SUCCESS` 与 `IP_TTL_EXPIRED_TRANSIT` 计为有效回应，判定逻辑与 WinMTR 一致
