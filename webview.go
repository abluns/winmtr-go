//go:build windows

package main

import (
	"syscall"

	webview2 "github.com/jchv/go-webview2"
)

var procGetDpiForSystem = syscall.NewLazyDLL("user32.dll").NewProc("GetDpiForSystem")

// systemDPI 返回当前系统 DPI（Windows 10 1607+），获取失败时回退 96（100% 缩放）
func systemDPI() int {
	if dpi, _, _ := procGetDpiForSystem.Call(); dpi > 0 {
		return int(dpi)
	}
	return 96
}

// openWebView 打开 WebView2 窗口；WebView2 运行时不可用时返回 false
func openWebView(url string) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	// 进程已声明 PerMonitorV2 DPI 感知，CreateWindowEx 的宽高为物理像素，
	// 需按 DPI 缩放初始尺寸，否则高缩放屏幕上窗口偏小；页面内容由 WebView2 自动缩放
	scale := float64(systemDPI()) / 96.0
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  "WinMTR-Go · 网络路径质量分析",
			Width:  uint(float64(780) * scale),
			Height: uint(float64(560) * scale),
			IconId: 2, // rsrc 嵌入的图标组资源 ID（PE 资源目录实证 RT_GROUP_ICON 名称为 2，非 1），窗口标题栏与任务栏共用
			Center: true,
		},
	})
	// 无边框一体化：去掉系统标题栏，窗口控制交给页面自绘标题栏；须在 Navigate 前注册
	hwnd := uintptr(w.Window())
	setupFrameless(w, hwnd)
	// WindowOptions.Center 用的是 SM_CYSCREEN（整块屏幕），1080 高的屏幕上会把 560 高的
	// 窗口摆到 y=260，比真正的工作区中心低 20px。这里按工作区重摆一次 —— 窗口此时尚未
	// 显示，位置会随首次显示一起生效。
	centerWindow(hwnd)
	w.Navigate(url)
	w.Run()
	return true
}
