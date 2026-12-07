//go:build windows

// 界面层（MyGo native UI）：主题配置。配色、圆角、间距与字号一律取 MyGo
// 原生浅色主题的默认值，不手写调色板、不自绘控件。
package ui

import "github.com/egoist/mygo/ui"

// BgColor 窗口底色（CSS 语法），与 MyGo 浅色主题的 Background 相同：供
// WindowOptions.BackgroundColor 在首帧绘制前填充窗口，避免闪出系统底色。
const BgColor = "#ffffff"

// mono 数值列的等宽字体族，交给系统字体回退解析。
const mono = "monospace"

// theme 返回 MyGo 原生浅色主题，不改任何字段。
func theme() *ui.Theme { return ui.LightTheme() }
