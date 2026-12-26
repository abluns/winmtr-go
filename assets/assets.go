// Package assets 嵌入界面使用的图片资源。
package assets

import _ "embed"

// IconPNG 是窗口图标与标题栏 LOGO 共用的图标 PNG。
//
//go:embed icon.png
var IconPNG []byte
