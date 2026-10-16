//go:build windows

package main

import (
	"syscall"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

const (
	gwlStyle          = ^uintptr(15) // GWL_STYLE，即 -16（同 main.go 的 ^uintptr(0) 惯例）
	gwlWndProc        = ^uintptr(3)  // GWLP_WNDPROC，即 -4
	wsCaption         = 0x00C00000
	wmClose           = 0x0010
	wmNCLButtonDown   = 0x00A1
	htCaption         = 2
	wmNCCalcSize      = 0x0083
	wmSysCommand      = 0x0112
	scMinimize        = 0xF020
	scMaximize        = 0xF030
	scRestore         = 0xF120
	swpNoSize         = 0x0001
	swpNoMove         = 0x0002
	swpNoZOrder       = 0x0004
	swpFrameChanged   = 0x0020
	swShowNormal      = 1
	spiGetWorkArea    = 0x0030     // SPI_GETWORKAREA，取屏幕工作区（扣除任务栏）
	dwmwaCaptionColor = 35         // DWMWA_CAPTION_COLOR，Win11 起支持
	pageBgColorref    = 0x00FAF5F3 // 页面 --bg #f3f5fa，COLORREF 布局为 0x00BBGGRR
)

var (
	procGetWindowLongPtrW = syscall.NewLazyDLL("user32.dll").NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW = syscall.NewLazyDLL("user32.dll").NewProc("SetWindowLongPtrW")
	procCallWindowProcW   = syscall.NewLazyDLL("user32.dll").NewProc("CallWindowProcW")
	procSetWindowPos      = syscall.NewLazyDLL("user32.dll").NewProc("SetWindowPos")
	procPostMessageW      = syscall.NewLazyDLL("user32.dll").NewProc("PostMessageW")
	procSendMessageW      = syscall.NewLazyDLL("user32.dll").NewProc("SendMessageW")
	procReleaseCapture    = syscall.NewLazyDLL("user32.dll").NewProc("ReleaseCapture")
	procIsZoomed          = syscall.NewLazyDLL("user32.dll").NewProc("IsZoomed")
	procDwmSetWindowAttr  = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	procShellExecuteW     = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
	procGetWindowRect     = syscall.NewLazyDLL("user32.dll").NewProc("GetWindowRect")
	procSystemParamsInfoW = syscall.NewLazyDLL("user32.dll").NewProc("SystemParametersInfoW")
)

// verbOpen 为 ShellExecuteW 的打开动词，进程内固定复用
var verbOpen, _ = syscall.UTF16PtrFromString("open")

// origWndProc 保存被子类化替换前的原窗口过程，frameWndProc 链式转发
var origWndProc uintptr

// nativeRect 对应 Win32 RECT
type nativeRect struct {
	left, top, right, bottom int32
}

// frameWndProc 子类化窗口过程：非最大化时把 WM_NCCALCSIZE 的客户区上沿恢复到窗口上沿，
// 消除顶部保留边框呈现的白条（左右与底部边框保留，缩放不受影响）；
// 最大化时维持默认布局，否则页面会越过屏幕上缘一个边框宽度。
// lp 以 unsafe.Pointer 接收由运行时回调传入的原始指针，避免 uintptr 反向转换
func frameWndProc(hwnd, msg, wp uintptr, lp unsafe.Pointer) uintptr {
	if msg == wmNCCalcSize && wp != 0 {
		origTop := (*nativeRect)(lp).top
		ret, _, _ := procCallWindowProcW.Call(origWndProc, hwnd, msg, wp, uintptr(unsafe.Pointer(lp)))
		if z, _, _ := procIsZoomed.Call(hwnd); z == 0 {
			(*nativeRect)(lp).top = origTop
		}
		return ret
	}
	ret, _, _ := procCallWindowProcW.Call(origWndProc, hwnd, msg, wp, uintptr(unsafe.Pointer(lp)))
	return ret
}

// tintFrame 把 DWM 标题栏/边框底色染成页面底色，弱化保留边框区域的原生边条；
// 属性仅 Win11 支持，低版本调用失败静默忽略（维持系统默认色）
func tintFrame(hwnd uintptr) {
	c := uintptr(pageBgColorref)
	_, _, _ = procDwmSetWindowAttr.Call(hwnd, dwmwaCaptionColor, uintptr(unsafe.Pointer(&c)), 4)
}

// centerWindow 把窗口摆到所在显示器工作区的正中。
//
// go-webview2 的 WindowOptions.Center 用 SM_CXSCREEN / SM_CYSCREEN 计算，那是**整块
// 屏幕**的尺寸、含任务栏占掉的那条：1920×1080 的屏幕上工作区只有 1920×1040，于是
// 560 高的窗口落在 y=260 而不是 240（实测偏低 20px）。这里取真实工作区，保持窗口
// 尺寸不变、只改位置。
func centerWindow(hwnd uintptr) {
	var wa, wr nativeRect
	if ok, _, _ := procSystemParamsInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&wa)), 0); ok == 0 {
		return
	}
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); ok == 0 {
		return
	}
	w, h := int(wr.right-wr.left), int(wr.bottom-wr.top)
	x := (int(wa.left) + int(wa.right)) / 2
	y := (int(wa.top) + int(wa.bottom)) / 2
	procSetWindowPos.Call(hwnd, 0, uintptr(x-w/2), uintptr(y-h/2), 0, 0, swpNoSize|swpNoZOrder)
}

// setupFrameless 去掉系统标题栏并消除顶部白边（保留 WS_THICKFRAME，
// 左右与底部仍可拖拽缩放，顶部缩放随之取消）；最小化/最大化/关闭/拖动
// 改由页面自绘标题栏经 winCtl 绑定驱动。
// 必须在 Navigate 之前调用，Bind 注入的初始化脚本才会随页面生效。
func setupFrameless(w webview2.WebView, hwnd uintptr) {
	style, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
	procSetWindowLongPtrW.Call(hwnd, gwlStyle, style&^wsCaption)

	// 子类化须在 FRAMECHANGED 之前完成，重算布局才会走我们的 NCCALCSIZE 分支
	origWndProc, _, _ = procGetWindowLongPtrW.Call(hwnd, gwlWndProc)
	procSetWindowLongPtrW.Call(hwnd, gwlWndProc, syscall.NewCallback(frameWndProc))
	procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoZOrder|swpFrameChanged)
	tintFrame(hwnd)

	// winCtl 返回值仅 max 有意义：调用后的最大化状态，页面据此切换还原/最大化图标
	_ = w.Bind("winCtl", func(cmd string) bool {
		switch cmd {
		case "min":
			procPostMessageW.Call(hwnd, wmSysCommand, scMinimize, 0)
		case "max":
			if z, _, _ := procIsZoomed.Call(hwnd); z != 0 {
				procPostMessageW.Call(hwnd, wmSysCommand, scRestore, 0)
				return false
			}
			procPostMessageW.Call(hwnd, wmSysCommand, scMaximize, 0)
			return true
		case "close":
			procPostMessageW.Call(hwnd, wmClose, 0, 0)
		case "drag":
			// 释放鼠标捕获后模拟非客户区标题栏按下，进入系统拖动循环；
			// Bind 回调在主线程同步执行，满足 SendMessage 的线程要求
			procReleaseCapture.Call()
			procSendMessageW.Call(hwnd, wmNCLButtonDown, htCaption, 0)
		}
		return false
	})

	// openExternal 交给系统默认浏览器打开外部链接；
	// WebView2 内直接导航会离开应用页面，弹出的新 WebView 窗口又无地址栏
	_ = w.Bind("openExternal", func(url string) bool {
		u, err := syscall.UTF16PtrFromString(url)
		if err != nil {
			return false
		}
		procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verbOpen)), uintptr(unsafe.Pointer(u)), 0, 0, swShowNormal)
		return true
	})
}
