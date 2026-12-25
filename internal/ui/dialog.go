//go:build windows

// 模态对话框：选项 / 更新确认 / 下载进度。遮罩、卡片、表单与数字输入全用
// MyGo 原生组件；Esc 与点击遮罩关闭由 MyGo 原生承担。
package ui

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/abluns/winmtr-go/internal/params"
	"github.com/abluns/winmtr-go/internal/update"
)

// dialogs 模态层：页脚互斥入口不会同开
func (a *App) dialogs(c *ui.Context) {
	if a.optsOpen {
		ui.Modal(c, &a.optsOpen, func() {
			ui.Column(c).Width(360).Children(func() {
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
	a.updateProgressView(c)
}

// displayVersion 把 v0.2.0 这类 tag 显示成 0.2.0。
func displayVersion(tag string) string {
	if v, ok := update.ParseVersion(tag); ok {
		return v.String()
	}
	return tag
}

// optionsBody 选项对话框：标题 + 原生表单 + 页脚按钮
func (a *App) optionsBody(c *ui.Context) {
	ui.Text(c, "选项").FontSize(14.5).FontWeight(600).SingleLine()
	ui.Divider(c)
	ui.Form(c, func() {
		ui.Field(c, "间隔（秒）：", func() {
			// 千分之一秒步长，覆盖引擎的毫秒精度；越界/非数字由原生输入标记
			ui.DecimalInput(c, &a.optIV,
				fmt.Sprintf("%.3f", params.MinIntervalSec),
				fmt.Sprintf("%.3f", params.MaxIntervalSec),
				fmt.Sprintf("%.3f", params.IntervalStepSec))
		})
		ui.Field(c, "Ping大小(字节)：", func() {
			ui.NumberInput(c, &a.optSize, params.MinSize, params.MaxSize, 1)
		})
		ui.Field(c, "列表中的最大主机数：", func() {
			ui.NumberInput(c, &a.optMaxRows, 1, params.MaxHops, 1)
		})
		ui.Field(c, "解析名称：", func() {
			ui.Checkbox(c, &a.optResolve, "")
		})
		ui.Field(c, "归属地APIKey：", func() {
			ui.TextInput(c, &a.optKey)
		})
		// 更新源：页脚「检查更新」与下载都按这里选定的来源请求。
		// 分段控件保持自身标签宽度，不随表单列铺满（特例）。
		ui.Field(c, "更新源：", func() {
			ui.Segmented(c, &a.optUpdateSource, "GitHub", "GitCode").AlignSelf(ui.Start)
		})
		// CDN 加速地址只服务 GitHub（选中 GitCode 时不显示）：直连 GitHub 超时后
		// 改走该地址；留空则使用默认镜像。
		if updateSourceAt(a.optUpdateSource) == update.SourceGitHub {
			ui.Field(c, "CDN加速地址：", func() {
				ui.TextInput(c, &a.optMirror).Placeholder("https://gh-proxy.com/（留空使用默认镜像）")
			})
		}
	}).PaddingY(14)
	ui.Divider(c)
	ui.Row(c).FillWidth().PaddingTop(12).Justify(ui.End).AlignItems(ui.Center).Gap(9).Children(func() {
		ui.PrimaryButton(c, "保存").OnClick(a.applyOptions)
		ui.Button(c, "取消").OnClick(func() { a.optsOpen = false })
	})
}

// updateProgressView 下载进度弹框：被遮罩/Esc 关掉时立刻恢复，进行中只能
// 通过「取消下载」结束。
func (a *App) updateProgressView(c *ui.Context) {
	title := "更新软件"
	if a.latestRelease != nil {
		title = "更新到 " + displayVersion(a.latestRelease.TagName)
	}
	ui.Modal(c, &a.updateDlgOpen, func() {
		ui.Column(c).Width(380).Gap(10).Children(func() {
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
	if a.updatePhase != "" {
		a.updateDlgOpen = true
	}
}
