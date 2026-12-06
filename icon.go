//go:build windows

// 图标资源：嵌入的 icon.ico 经 internal/ui 解码，供窗口/任务栏图标与标题栏
// LOGO 使用。exe 文件图标由 rsrc_windows_amd64.syso 在链接期写入 PE 资源节。
package main

import (
	"embed"

	winui "github.com/abluns/winmtr-go/internal/ui"
)

//go:embed assets/icon.ico
var iconFS embed.FS

// iconICO 嵌入的图标数据
var iconICO, _ = iconFS.ReadFile("assets/icon.ico")

// iconPNG ICO 中最大条目的 PNG 字节（窗口图标）
// appLogo 解码后的标题栏 LOGO 位图；解码失败时为 nil，界面自动退化为纯文字
var iconPNG, appLogo = winui.IconAssets(iconICO)
