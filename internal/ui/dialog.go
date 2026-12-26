//go:build windows

// 模态对话框：选项 / 更新确认 / 下载进度。遮罩、卡片、表单与数字输入全用
// MyGo 原生组件；Esc 与点击遮罩关闭由 MyGo 原生承担。
package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/abluns/winmtr-go/internal/params"
	"github.com/abluns/winmtr-go/internal/update"
)

// dialogs 模态层：页脚互斥入口不会同开
func (a *App) dialogs() {
	ui.Dialog(a.optsOpen, func(panel ui.Element) {
		panel.Label("选项").Style(s.Width(360))
		a.optionsBody()
	})

	// 更新确认：确认更新会重启程序，按钮按 destructive 样式显示。
	ui.AlertDialog(a.updateAskOpen,
		func() string { return titleOfUpdate(a.uState.Get().Latest) },
		func() string {
			state := a.uState.Get()
			return "将从 " + update.SourceName(state.Source) +
				" 下载新版，校验 SHA256 通过后关闭并重启软件。\n\n更新前请保存正在编辑的内容。"
		},
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "下载并安装", Destructive: true, OnClick: a.beginUpdateDownload},
	)

	// 下载进度框：进行中不允许点遮罩/Esc 静默关闭，必须走「取消下载」。
	a.updateProgressView()
}

// optionsBody 选项对话框：标题 + 原生表单 + 页脚按钮
func (a *App) optionsBody() {
	ui.Text("选项").Style(s.FontSize(14.5), s.FontWeight(600), s.SingleLine(true))
	ui.Divider()
	ui.Form(func() {
		ui.Field("间隔（秒）：", func() {
			// 千分之一秒步长，覆盖引擎的毫秒精度；越界/非数字由原生输入标记
			ui.DecimalInput(a.optIV,
				fmt.Sprintf("%.3f", params.MinIntervalSec),
				fmt.Sprintf("%.3f", params.MaxIntervalSec),
				fmt.Sprintf("%.3f", params.IntervalStepSec))
		})
		ui.Field("Ping大小(字节)：", func() {
			ui.NumberInput(a.optSize, params.MinSize, params.MaxSize, 1)
		})
		ui.Field("列表中的最大主机数：", func() {
			ui.NumberInput(a.optMaxRows, 1, params.MaxHops, 1)
		})
		ui.Field("解析名称：", func() {
			ui.Checkbox(a.optResolve, "")
		})
		ui.Field("归属地APIKey：", func() {
			ui.TextInput(a.optKey)
		})
		// 更新源：页脚「检查更新」与下载都按这里选定的来源请求。
		// 分段控件保持自身标签宽度，不随表单列铺满（特例）。
		ui.Field("更新源：", func() {
			ui.Segmented(a.optUpdateSource, "GitHub", "GitCode").Style(s.AlignSelf(s.Start))
		})
		// CDN 加速地址只服务 GitHub（选中 GitCode 时不显示）：直连 GitHub 超时后
		// 改走该地址；留空则使用默认镜像。
		ui.Show(func() bool { return updateSourceAt(a.optUpdateSource.Get()) == update.SourceGitHub }, func() {
			ui.Field("CDN加速地址：", func() {
				ui.TextInput(a.optMirror).Placeholder("https://gh-proxy.com/（留空使用默认镜像）")
			})
		})
	}).Style(s.Padding(14, 0, 14, 0))
	ui.Divider()
	ui.Row().Style(s.Width(s.Fill), s.Padding(12, 0, 0, 0), s.Justify(s.End), s.Align(s.Center), s.Gap(9)).Children(func() {
		ui.PrimaryButton("保存").OnClick(a.applyOptions)
		ui.Button("取消").OnClick(func() { a.optsOpen.Set(false) })
	})
}

// updateProgressView 下载进度弹框：被遮罩/Esc 关掉时立刻恢复，进行中只能
// 通过「取消下载」结束。
func (a *App) updateProgressView() {
	ui.Dialog(a.updateDlgOpen, func(panel ui.Element) {
		panel.Label("更新软件").Style(s.Width(380), s.Gap(10))
		ui.Text(func() string { return titleOfUpdate(a.uState.Get().Latest) }).
			Style(s.FontSize(14.5), s.FontWeight(600), s.SingleLine(true))
		ui.ProgressBar(func() float64 { return update.ProgressValue(a.uState.Get()) }).
			Style(s.Width(s.Fill))
		ui.Text(func() string { return update.ProgressText(a.uState.Get()) }).
			Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		ui.Show(func() bool { return a.uState.Get().Phase == update.PhaseDownload }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
				ui.Button(func() string {
					if a.uState.Get().Cancelling {
						return "正在取消…"
					}
					return "取消下载"
				}).OnClick(a.cancelUpdate)
			})
		})
	})
	ui.Watch(a.updateDlgOpen.Get, func(on, _ bool) {
		if !on && a.uState.Peek().Phase != update.PhaseIdle {
			a.updateDlgOpen.Set(true)
		}
	})
}
