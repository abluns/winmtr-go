//go:build windows

// 主视图：标题栏自绘区、控制卡、表格卡、页脚。控件一律用 MyGo 原生组件。
package ui

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// View 构建整窗界面。MyGo 在输入后、Invalidate 后与动画期间反复调用它，
// 每帧按当前状态重建一遍。
func (a *App) View(c *ui.Context) {
	c.SetTheme(theme())
	// 待弹 toast 交给原生 c.Toast：置入即清，显隐与淡入淡出由 MyGo 托管
	if a.pendingToast != "" {
		msg := a.pendingToast
		a.pendingToast = ""
		c.Toast(msg)
	}
	ui.Column(c).Fill().Background(colBg).Children(func() {
		a.titleBar(c)
		a.controlCard(c)
		a.tableCard(c)
		a.footer(c)
	})
	a.dialogs(c)
}

// titleBar 标题栏自绘区：LOGO、标题与状态胶囊；右侧系统窗口按钮区由
// c.TitleBar() 让出（最小化/最大化/关闭走 MyGo 原生，支持贴边分屏）。
func (a *App) titleBar(c *ui.Context) {
	bar := c.TitleBar()
	ui.Row(c).Height(max(bar.Height, TitleBarHeight)).Shrink(0).AlignItems(ui.Center).
		PaddingLeft(14).PaddingRight(bar.Right + 10).DragWindow().Children(func() {
		a.logoView(c)
		ui.Box(c).Width(10).Shrink(0)
		a.titleText(c)
		ui.Spacer(c)
		a.statusPill(c)
	})
}

// logoView 标题栏 LOGO（18dp，取自 icon.ico 最大条目），按需缩放交给 GPU
func (a *App) logoView(c *ui.Context) {
	if a.Logo == nil {
		return
	}
	ui.Image(c, a.Logo).Size(18, 18).Shrink(0)
}

// titleText 标题：WinMTR（主色 -Go）+ 副标题
func (a *App) titleText(c *ui.Context) {
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "WinMTR").FontSize(13.5).FontWeight(600).SingleLine()
		ui.Text(c, "-Go").FontSize(13.5).FontWeight(600).TextColor(c.Theme().Accent).SingleLine()
		ui.Text(c, " · 网络路径质量分析").FontSize(12).TextColor(c.Theme().TextMuted).SingleLine()
	})
}

// statusPill 状态胶囊：MyGo 原生 Badge，运行中绿色、停止灰色。
func (a *App) statusPill(c *ui.Context) {
	txt := "已停止"
	if a.snap.running {
		txt = fmt.Sprintf("运行中 · %s (%s) · 已发送 %d 个探测包", a.snap.target, a.snap.dest, a.snap.probes)
	}
	b := ui.Badge(c, txt).MaxWidthPercent(60)
	if a.snap.running {
		b.Background(c.Theme().Success.Alpha(0.14)).TextColor(c.Theme().Success)
	}
}

// controlCard 控制卡：目标输入 + [开始/停止][选项][复制][导出][重置]
func (a *App) controlCard(c *ui.Context) {
	ui.Box(c).Margin(0, 14, 0, 14).Shrink(0).Radius(12).Background(c.Theme().Surface).Children(func() {
		ui.Row(c).FillWidth().Padding(10, 12).AlignItems(ui.Center).Gap(8).Children(func() {
			in := ui.TextInput(c, &a.target).Grow(1).Height(36).Placeholder("域名或 IPv4 地址")
			if in.Submitted() { // 回车提交：触发开始/停止
				a.toggle()
			}
			if a.snap.running {
				ui.Button(c, "停止").Background(c.Theme().Danger).TextColor(c.Theme().AccentText).
					Height(36).Shrink(0).OnClick(func() { a.toggle() })
			} else {
				ui.PrimaryButton(c, "开始").Height(36).Shrink(0).OnClick(func() { a.toggle() })
			}
			ui.Button(c, "选项").Height(36).Shrink(0).OnClick(a.openOptions)
			ui.Button(c, "复制").Height(36).Shrink(0).OnClick(a.copyTSV)
			ui.Button(c, "导出").Height(36).Shrink(0).OnClick(a.export)
			ui.Button(c, "重置").Height(36).Shrink(0).OnClick(a.reset)
		})
	})
}

// footer 页脚：探测间隔/Ping 大小/作者链接/版本与更新状态。
// 上边距 16dp：表格卡底边与页脚文字之间留出呼吸空间。
func (a *App) footer(c *ui.Context) {
	ui.Row(c).Shrink(0).Margin(16, 18, 12, 18).AlignItems(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf("探测间隔 %d ms · Ping 大小 %d 字节 · 作者：", a.snap.cfg.IntervalMS, a.snap.cfg.Size)).
			FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
		ui.Link(c, "abluns", authorURL).FontSize(11)
		ui.Text(c, " · v"+appVersion+" · ").FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
		a.updateStatusView(c)
		ui.Spacer(c)
		ui.Text(c, techStack).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
	})
}

// updateStatusView 页脚更新入口：状态文字 + 可点击。有更新时点击弹确认框，
// 否则重新检查。用原生 ButtonBase 承载点击与无障碍名称，外观与旁侧文字一致。
func (a *App) updateStatusView(c *ui.Context) {
	txt := a.updateStatusText()
	b := ui.ButtonBase(c).Label("检查更新").Shrink(0)
	b.OnClick(a.onUpdateStatus)
	b.Children(func() {
		ui.Text(c, txt).FontSize(11).TextColor(a.updateStatusColor(c.Theme())).SingleLine()
	})
}
