//go:build windows

// 平台相关能力：窗口图标、系统保存对话框、外部浏览器跳转。
// 全部走 user32/comdlg32/ole32 裸 syscall，无 CGo，保持单文件交付。
package main

import (
	"bytes"
	"embed"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"runtime"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

//go:embed icon.ico
var iconFS embed.FS

// iconICO 嵌入的图标数据（供标题栏 LOGO 与窗口图标使用）
var iconICO, _ = iconFS.ReadFile("icon.ico")

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modShell32  = syscall.NewLazyDLL("shell32.dll")
	modComdlg32 = syscall.NewLazyDLL("comdlg32.dll")
	modOle32    = syscall.NewLazyDLL("ole32.dll")

	procLoadImageW             = modUser32.NewProc("LoadImageW")
	procGetDpiForWindow        = modUser32.NewProc("GetDpiForWindow")
	procGetSystemMetricsForDpi = modUser32.NewProc("GetSystemMetricsForDpi")
	procPostMessageW           = modUser32.NewProc("PostMessageW")
	procSetClassLongPtrW       = modUser32.NewProc("SetClassLongPtrW")
	procGetSaveFileNameW       = modComdlg32.NewProc("GetSaveFileNameW")
	procCoInitializeEx         = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize         = modOle32.NewProc("CoUninitialize")
	// ShellExecuteW 位于 shell32.dll（不是 user32.dll）。写错不会编译报错，
	// 只在首次调用时 panic "Failed to find ShellExecuteW procedure"。
	procShellExecuteW = modShell32.NewProc("ShellExecuteW")
)

const (
	wmSetIcon   = 0x0080
	iconSmall   = 0
	iconBig     = 1
	gclpHIcon   = ^uintptr(13) // GCLP_HICON，即 -14
	gclpHIconSm = ^uintptr(33) // GCLP_HICONSM，即 -34
	imageIcon   = 1
	lrLoadFromF = 0x0010
	// 图标槽位边长的 96 DPI 基准值，须经 GetSystemMetricsForDpi 换算到窗口当前 DPI
	smCXIcon   = 11 // SM_CXICON：大图标（窗口 / Alt-Tab），96 DPI 下为 32
	smCXSmIcon = 49 // SM_CXSMICON：小图标（标题栏 / 任务栏），96 DPI 下为 16
	/* OPENFILENAMEW flags */
	ofnOverwritePrompt = 0x00000002
	ofnNoChangeDir     = 0x00000008
	ofnPathMustExist   = 0x00000800
	ofnExplorer        = 0x00080000
	coinitApartment    = 0x2 // COINIT_APARTMENTTHREADED
	swShowNormal       = 1
)

var verbOpen, _ = syscall.UTF16PtrFromString("open")

// attachWindow 记录窗口句柄，并在独立 goroutine 中设置窗口/任务栏图标。
// 关键：不能在渲染协程里同步设置图标——WM_SETICON 走 SendMessage 会阻塞渲染协程，
// 而窗口线程此时可能正等待新的渲染帧，两侧互等即卡死（窗口「未响应」）。
func (u *ui) attachWindow(hwnd uintptr) {
	if hwnd == 0 || u.hwnd == hwnd {
		return
	}
	u.hwnd = hwnd
	go setWindowIcon(hwnd, iconICO)
}

// setWindowIcon 由 ICO 字节在临时文件中加载 HICON，并设置窗口图标与窗口类图标
func setWindowIcon(hwnd uintptr, ico []byte) {
	if hwnd == 0 || len(ico) == 0 {
		return
	}
	f, err := os.CreateTemp("", "winmtr-go-*.ico")
	if err != nil {
		return
	}
	_, err = f.Write(ico)
	path := f.Name()
	f.Close()
	defer os.Remove(path) // LoadImage 已把内容读入内存
	if err != nil {
		return
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	// 图标边长必须按窗口所在显示器的 DPI 换算。两种直觉写法都是错的：
	//   1) 写死 16×16 —— 小图标槽位随 DPI 变化（125% 为 20、150% 为 24），
	//      系统会把 16px 位图拉伸到实际槽位；
	//   2) 裸 GetSystemMetrics 或 LR_DEFAULTSIZE —— 本 goroutine 是新 OS 线程，
	//      没走过 Gio 的线程级 SetThreadDpiAwarenessContext（app/os_windows.go:104
	//      只对锁定的窗口线程设置，且刻意不复用该线程），在 DPI 不感知的线程上
	//      二者恒按 96 DPI 返回（小图标 16 / 大图标 32）。
	// GetDpiForWindow + GetSystemMetricsForDpi 与调用方感知级别无关，要求 Win10 1607+
	// （同 README 的系统要求；Gio 自身也已在用 1607+ 的接口）。
	dpi, _, _ := procGetDpiForWindow.Call(hwnd)
	bigEdge, _, _ := procGetSystemMetricsForDpi.Call(smCXIcon, dpi)
	smEdge, _, _ := procGetSystemMetricsForDpi.Call(smCXSmIcon, dpi)
	big, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(p)), imageIcon, bigEdge, bigEdge, lrLoadFromF)
	small, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(p)), imageIcon, smEdge, smEdge, lrLoadFromF)
	if big != 0 {
		procPostMessageW.Call(hwnd, wmSetIcon, iconBig, big)
		procSetClassLongPtrW.Call(hwnd, gclpHIcon, big)
	}
	if small != 0 {
		procPostMessageW.Call(hwnd, wmSetIcon, iconSmall, small)
		procSetClassLongPtrW.Call(hwnd, gclpHIconSm, small)
	}
}

// openURL 交给系统默认浏览器打开
func openURL(url string) {
	u, err := syscall.UTF16PtrFromString(url)
	if err != nil {
		return
	}
	procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verbOpen)), uintptr(unsafe.Pointer(u)), 0, 0, swShowNormal)
}

// openFileNameW 对应 Win32 OPENFILENAMEW（字段顺序即 C 布局，Go 自动补齐对齐填充）
type openFileNameW struct {
	structSize    uint32
	hwndOwner     uintptr
	hInstance     uintptr
	filter        *uint16
	customFilter  *uint16
	maxCustFilter uint32
	filterIndex   uint32
	file          *uint16
	maxFile       uint32
	fileTitle     *uint16
	maxFileTitle  uint32
	initialDir    *uint16
	title         *uint16
	flags         uint32
	fileOffset    uint16
	fileExt       uint16
	defExt        *uint16
	custData      uintptr
	hook          uintptr
	templateName  *uint16
	reserved      uintptr
	dwReserved    uint32
	flagsEx       uint32
}

// utf16z 拼接多段以 NUL 分隔、并以双 NUL 结尾的 UTF-16 字符串（OPENFILENAMEW 过滤器格式）
func utf16z(parts ...string) []uint16 {
	var out []uint16
	for _, p := range parts {
		out = append(out, utf16.Encode([]rune(p))...)
		out = append(out, 0)
	}
	return append(out, 0)
}

// saveFileDialog 弹出系统「另存为」对话框；返回用户选择的完整路径，取消或失败时 ok 为 false。
// 该调用为模态阻塞，须在独立 goroutine 中执行，避免卡住渲染循环。
func saveFileDialog(owner uintptr, name string) (string, bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// 通用对话框需要 COM 环境；STA 初始化失败（如已是其他模式）不影响使用
	if hr, _, _ := procCoInitializeEx.Call(0, coinitApartment); hr == 0 || hr == 1 {
		defer procCoUninitialize.Call()
	}

	// 缓冲区给到长路径上限：260 个字符会让深目录下的导出路径被静默截断。
	// copy 自动截断超长输入，不会越界。
	buf := make([]uint16, 32768)
	copy(buf, utf16.Encode([]rune(name)))
	title, err := syscall.UTF16PtrFromString("导出为")
	if err != nil {
		return "", false
	}
	filter := utf16z("文本文件 (*.txt)", "*.txt", "所有文件 (*.*)", "*.*")
	defExt, err := syscall.UTF16PtrFromString("txt")
	if err != nil {
		return "", false
	}
	ofn := openFileNameW{
		structSize:  uint32(unsafe.Sizeof(openFileNameW{})),
		hwndOwner:   owner,
		filter:      &filter[0],
		filterIndex: 1,
		file:        &buf[0],
		maxFile:     uint32(len(buf)),
		title:       title,
		defExt:      defExt,
		flags:       ofnOverwritePrompt | ofnNoChangeDir | ofnPathMustExist | ofnExplorer,
	}
	ret, _, _ := procGetSaveFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		return "", false // 用户取消
	}
	return syscall.UTF16ToString(buf), true
}

// decodeICO 解析 ICO 容器，取出尺寸最大条目；仅支持 PNG 压缩条目（现代图标的主流形态）
func decodeICO(b []byte) (image.Image, error) {
	if len(b) < 22 || binary.LittleEndian.Uint16(b[2:4]) != 1 {
		return nil, errors.New("非法 ICO 头")
	}
	n := int(binary.LittleEndian.Uint16(b[4:6]))
	best, bestW := -1, -1
	for i := 0; i < n; i++ {
		off := 6 + i*16
		if off+16 > len(b) {
			break
		}
		w := int(b[off])
		if w == 0 {
			w = 256 // 0 表示 256
		}
		if w > bestW {
			best, bestW = i, w
		}
	}
	if best < 0 {
		return nil, errors.New("ICO 无可用条目")
	}
	off := 6 + best*16
	size := int(binary.LittleEndian.Uint32(b[off+8:]))
	start := int(binary.LittleEndian.Uint32(b[off+12:]))
	if start < 0 || size <= 0 || start+size > len(b) {
		return nil, errors.New("ICO 条目越界")
	}
	return png.Decode(bytes.NewReader(b[start : start+size]))
}

// loadAppIcon 解码 ICO 最大条目，返回原始位图（失败返回 nil）。
// 这里不做缩放：显示尺寸取决于运行时 DPI，由 logoView 按需盒式重采样。
func loadAppIcon(data []byte) image.Image {
	img, err := decodeICO(data)
	if err != nil {
		return nil
	}
	return img
}

// scaleBox 盒式滤波缩放（源图为预乘 alpha，直接平均各通道即可）
func scaleBox(src image.Image, size int) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		y0 := b.Min.Y + y*b.Dy()/size
		y1 := b.Min.Y + (y+1)*b.Dy()/size
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < size; x++ {
			x0 := b.Min.X + x*b.Dx()/size
			x1 := b.Min.X + (x+1)*b.Dx()/size
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, a, n uint32
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					cr, cg, cb, ca := src.At(xx, yy).RGBA()
					r, g, bl, a, n = r+cr, g+cg, bl+cb, a+ca, n+1
				}
			}
			if n == 0 {
				continue
			}
			dst.SetRGBA(x, y, color.RGBA{R: uint8(r / n >> 8), G: uint8(g / n >> 8), B: uint8(bl / n >> 8), A: uint8(a / n >> 8)})
		}
	}
	return dst
}
