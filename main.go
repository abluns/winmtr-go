//go:build windows

// 构建命令：go build -ldflags "-H windowsgui" -o WinMTR-Go.exe .
// GUI 子系统使双击启动不分配控制台；-cli 模式依赖 attachParentConsole 接管终端

package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

const attachParentProcess = ^uintptr(0) // ATTACH_PARENT_PROCESS，即 (DWORD)-1

var procAttachConsole = syscall.NewLazyDLL("kernel32.dll").NewProc("AttachConsole")
var procCreateFileW = syscall.NewLazyDLL("kernel32.dll").NewProc("CreateFileW")

// attachParentConsole GUI 子系统下运行 -cli 时接管父进程终端并重定向标准输出/错误；
// 标准输出已有效（MinTTY 管道、> 重定向）时不处理，避免覆盖继承来的句柄
func attachParentConsole() {
	if _, err := os.Stdout.Stat(); err == nil {
		return
	}
	if ok, _, _ := procAttachConsole.Call(attachParentProcess); ok == 0 {
		return // 无父控制台（如双击带参启动），静默退出
	}
	name, _ := syscall.UTF16PtrFromString("CONOUT$")
	h, _, _ := procCreateFileW.Call(uintptr(unsafe.Pointer(name)),
		0xC0000000, 0x2, 0, 3, 0, 0) // GENERIC_READ|GENERIC_WRITE, FILE_SHARE_WRITE, OPEN_EXISTING
	if h == 0 || h == invalidHandleValue {
		return
	}
	os.Stdout = os.NewFile(h, "CONOUT$")
	os.Stderr = os.NewFile(h, "CONOUT$")
}

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "-cli" {
		attachParentConsole()
		setConsoleUTF8()
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "用法: WinMTR-Go.exe -cli <目标主机>")
			os.Exit(1)
		}
		if err := runCLI(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	engine := NewEngine()
	url, err := startServer(engine)
	if err != nil {
		os.Exit(1)
	}
	if openWebView(url) {
		return
	}
	// WebView2 运行时不可用时，退回系统浏览器打开
	openBrowser(url)
	select {}
}

func openBrowser(url string) {
	_ = exec.Command("cmd", "/c", "start", "", url).Start()
}
