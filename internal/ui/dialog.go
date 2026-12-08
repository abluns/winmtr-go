//go:build windows

// 模态对话框：选项 / 更新确认 / 下载进度。ui.DialogBase 承载遮罩与卡片，
// 骨架、分隔线与按钮全用 MyGo 原生组件；Esc 与点击遮罩关闭由 MyGo 原生承担。
package ui

import (
	"github.com/egoist/mygo/ui"

	"github.com/abluns/winmtr-go/internal/update"
)

// dialogs 模态层：页脚互斥入口不会同开
func (a *App) dialogs(c *ui.Context) {
	if a.optsOpen {
		ui.DialogBase(c, &a.optsOpen, func(backdrop, panel ui.Element) {
			backdrop.Background(c.Theme().Text.Alpha(0.35))
			styleModalPanel(c, panel, 400)
			panel.Children(func() {
				a.optionsBody(c)
			})
		})
	}
	// 更新确认：最后一个按钮「下载并安装」为 destructive，与参考实现一致。
	if a.askUpdate {
		title := "更新软件"
		if a.latestRelease != nil {
			title = "更新到 " + displayVersion(a.latestRelease.TagName)
		}
		switch ui.AlertDialog(c, &a.askUpdate, title,
			"将从 "+update.SourceName(a.latestSource)+" 下载新版，校验 SHA256 通过后关闭并重启软件。\n\n更新前请保存正在编辑的内容。",
			"取消", "下载并安装") {
		case 1:
			a.beginUpdateDownload()
		}
	}
	// 下载进度框：进行中不允许点遮罩/Esc 静默关闭，必须走「取消下载」。
	if a.updateDlgOpen {
		shown := a.updateProgressView(c)
		if !shown && a.updatePhase != "" {
			a.updateDlgOpen = true // 被遮罩/Esc 关掉，立刻恢复
		}
	}
}

// styleModalPanel 模态面板外观：与原生 AlertDialog 一致，主题底色 + 主题圆角
// + 投影，遮罩由调用方铺。
func styleModalPanel(c *ui.Context, panel ui.Element, width float32) {
	t := c.Theme()
	panel.Width(width).Radius(t.Space(2.5)).Background(t.Background).
		Shadow(0, 10, 30, 0, ui.RGBA(0, 0, 0, 0.3))
}

// displayVersion 把 v0.2.0 这类 tag 显示成 0.2.0。
func displayVersion(tag string) string {
	if v, ok := update.ParseVersion(tag); ok {
		return v.String()
	}
	return tag
}

// dialogTitle 对话框标题条：标题文字 + 原生分隔线
func dialogTitle(c *ui.Context, txt string) {
	ui.Column(c).FillWidth().Children(func() {
		ui.Box(c).FillWidth().Padding(13, 18).Children(func() {
			ui.Text(c, txt).FontSize(14.5).FontWeight(600).SingleLine()
		})
		ui.Divider(c)
	})
}

// dialogFooter 对话框页脚：原生分隔线 + 右对齐按钮
func dialogFooter(c *ui.Context, fn func()) {
	ui.Column(c).FillWidth().Children(func() {
		ui.Divider(c)
		ui.Box(c).FillWidth().Padding(13, 18).Children(fn)
	})
}

// optionsBody 选项对话框：表单 + 页脚按钮
func (a *App) optionsBody(c *ui.Context) {
	dialogTitle(c, "选项")
	ui.Column(c).FillWidth().Padding(16, 18).Gap(13).Children(func() {
		a.optRow(c, "间隔（秒）：", "间隔输入", &a.optIV)
		a.optRow(c, "Ping大小(字节)：", "包大小输入", &a.optSize)
		a.optRow(c, "列表中的最大主机数：", "主机数输入", &a.optMaxRows)
		// 复选框行
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, "解析名称：").Width(134).SingleLine()
			ui.Checkbox(c, &a.optResolve, "")
		})
		a.optRow(c, "归属地APIKey：", "KEY输入", &a.optKey)
		// 更新源：页脚「检查更新」与下载都按这里选定的来源请求。
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, "更新源：").Width(134).SingleLine()
			ui.Segmented(c, &a.optUpdateSource, "GitHub", "GitCode").Label("更新源")
		})
	})
	dialogFooter(c, func() {
		ui.Row(c).FillWidth().Justify(ui.End).AlignItems(ui.Center).Gap(9).Children(func() {
			ui.PrimaryButton(c, "保存").OnClick(a.applyOptions)
			ui.Button(c, "取消").OnClick(func() { a.optsOpen = false })
		})
	})
}

// optRow 表单项：定宽标签 + 输入框（输入框带原生命名，供键盘/测试定位）
func (a *App) optRow(c *ui.Context, label, name string, bind *string) {
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, label).Width(134).SingleLine()
		ui.TextInput(c, bind).Label(name).Grow(1).Height(33)
	})
}

// updateProgressView 下载进度弹框，返回本帧 DialogBase 是否仍打开。
func (a *App) updateProgressView(c *ui.Context) bool {
	open := true
	title := "更新软件"
	if a.latestRelease != nil {
		title = "更新到 " + displayVersion(a.latestRelease.TagName)
	}
	ui.DialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(c.Theme().Text.Alpha(0.35))
		styleModalPanel(c, panel, 420)
		panel.Padding(16, 18)
		panel.Children(func() {
			ui.Column(c).Gap(10).Children(func() {
				ui.Text(c, title).FontSize(14.5).FontWeight(600).SingleLine()
				ui.Progress(c, a.updateProgressValue())
				ui.Text(c, a.updateProgressText()).FontSize(11).TextColor(c.Theme().TextMuted)
				if a.updatePhase == "download" {
					ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
						label := "取消下载"
						if a.updateCancelling {
							label = "正在取消…"
						}
						ui.Button(c, label).OnClick(a.cancelUpdate)
					})
				}
			})
		})
	})
	return open
}
