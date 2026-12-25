//go:build windows

// 图标资源：嵌入的 icon.png 同时作为窗口/任务栏图标与标题栏 LOGO 来源。
// exe 文件图标由 build.py 生成临时 rsrc_windows_amd64.syso 在链接期写入 PE 资源节。
package main

import (
	_ "embed"

	winui "github.com/abluns/winmtr-go/internal/ui"
)

// iconPNG 嵌入的图标 PNG 字节（窗口图标直接使用）
//
//go:embed assets/icon.png
var iconPNG []byte

// appLogo 解码后的标题栏 LOGO 位图；解码失败时为 nil，界面自动退化为纯文字
var appLogo = winui.DecodeLogo(iconPNG)
