//go:build windows

// 界面层（MyGo native UI）：主题配置。控件一律用 MyGo 原生组件，配色取自
// MyGo 主题的语义色，不手写绘制轮子、不另造调色板。
package ui

import "github.com/egoist/mygo/ui"

// BgColor 窗口底色（CSS 语法），同时供 WindowOptions.BackgroundColor 填充
// 系统窗口边框，避免左右 1px 非客户区透明穿透。
const BgColor = "#f3f5fa"

// 配色取自 MyGo 浅色主题的语义色：换主题时跟着变，无需自定义调色板。
var (
	light   = ui.LightTheme()
	colBg   = ui.Hex(BgColor)
	colOk   = light.Success
	colWarn = light.Warning
	colBad  = light.Danger
	mono    = "monospace"
)

// theme 配置 MyGo 浅色主题：窗口底色与边框一致，圆角与字号取整。
// 中文由 DirectWrite 按系统字体回退（微软雅黑），无需手工加载字体。
func theme() *ui.Theme {
	t := *ui.LightTheme()
	t.Background = colBg
	t.Radius = 8
	t.FontSize = 13
	return &t
}
