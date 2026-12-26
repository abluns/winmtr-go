//go:build windows

// Package winapi 封装本程序用到的 Windows 系统能力。
package winapi

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// MinWindows10Build 是 Windows 10 首个正式版的构建号。
	MinWindows10Build = 10240
)

// Version 描述当前 Windows 版本。
type Version struct {
	Major uint32
	Minor uint32
	Build uint32
}

// CurrentVersion 用 x/sys 的 RtlGetVersion 获取真实版本号，不受兼容性清单影响。
func CurrentVersion() Version {
	info := windows.RtlGetVersion()
	return Version{
		Major: info.MajorVersion,
		Minor: info.MinorVersion,
		Build: info.BuildNumber,
	}
}

// CheckSupported 检查系统是否为 Windows 10 或 Windows 11。
func CheckSupported() error {
	v := CurrentVersion()
	if v.Major < 10 || (v.Major == 10 && v.Build < MinWindows10Build) {
		return fmt.Errorf("本程序仅支持 Windows 10 和 Windows 11，当前系统版本为 %d.%d.%d", v.Major, v.Minor, v.Build)
	}
	return nil
}

// MessageBox 显示系统原生的提示框，主要用于启动阶段无法使用界面时。
func MessageBox(title, text string, isError bool) {
	titlePtr, _ := windows.UTF16PtrFromString(title)
	textPtr, _ := windows.UTF16PtrFromString(text)
	flags := uintptr(0x00000040) // MB_ICONINFORMATION
	if isError {
		flags = 0x00000010 // MB_ICONERROR
	}
	proc := windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW")
	_, _, _ = proc.Call(0, uintptr(unsafe.Pointer(textPtr)), uintptr(unsafe.Pointer(titlePtr)), flags)
}
