//go:build windows

// 主视图：标题栏自绘区、控制卡、表格卡、页脚。控件一律用 MyGo 原生组件。
package ui

import (
	"fmt"

	"github.com/abluns/winmtr-go/internal/params"
	"github.com/egoist/mygo/ui"
)

// View 构建整窗界面。MyGo 在输入后、Invalidate 后与动画期间反复调用它，
// 每帧按当前状态重建一遍。
func (a *App) View(c *ui.Context) {
	c.SetTheme(theme())
	// 待弹 toast 交给原生 toast：置入即清，显隐与淡入淡出由 MyGo 托管
	if a.pendingToast != "" {
		msg, id := a.pendingToast, a.pendingToastID
		a.pendingToast, a.pendingToastID = "", ""
		if id != "" {
			c.AddToast(ui.Toast{ID: id, Title: msg})
		} else {
			c.Toast(msg)
		}
	}
	// 根节点由 MyGo 铺主题背景色，这里不再自铺底色
	ui.Column(c).Fill().Children(func() {
		a.titleBar(c)
		a.controlBar(c)
		a.tableCard(c)
		a.footer(c)
	})
	a.dialogs(c)
}

// titleBar 标题栏自绘区：LOGO、标题与状态文字；右侧系统窗口按钮区由
// c.TitleBar() 让出（最小化/最大化/关闭走 MyGo 原生，支持贴边分屏）。
func (a *App) titleBar(c *ui.Context) {
	bar := c.TitleBar()
	ui.Row(c).Height(max(bar.Height, params.TitleBarHeight)).Shrink(0).AlignItems(ui.Center).
		PaddingLeft(14).PaddingRight(bar.Right + 10).DragWindow().Children(func() {
		a.logoView(c)
		ui.Box(c).Width(10).Shrink(0)
		a.titleText(c)
		ui.Spacer(c)
		a.statusText(c)
	})
}

// logoView 标题栏 LOGO（18dp，取自 icon.png），按需缩放交给 GPU
func (a *App) logoView(c *ui.Context) {
	if a.Logo == nil {
		return
	}
	ui.Image(c, a.Logo).Size(18, 18).Shrink(0)
}

// titleText 标题：WinMTR（主色 -Go）+ 副标题。同一段落内分段设样式，
// 由原生 RichText 负责排版与基线对齐。
func (a *App) titleText(c *ui.Context) {
	ui.RichText(c).Children(func() {
		ui.Text(c, "WinMTR").FontSize(13.5).FontWeight(600)
		ui.Text(c, "-Go").FontSize(13.5).FontWeight(600).TextColor(c.Theme().Accent)
		ui.Text(c, " · 网络路径质量分析").FontSize(12).TextColor(c.Theme().TextMuted)
	}).SingleLine()
}

// statusText 标题栏状态文字：只在探测进行中显示（原生 Text，不加底色），
// 停止时不常驻任何文字，由原生 toast 统一提示。
func (a *App) statusText(c *ui.Context) {
	if !a.snap.running {
		return
	}
	txt := fmt.Sprintf("运行中 · %s (%s) · 已发送 %d 个探测包", a.snap.target, a.snap.dest, a.snap.probes)
	ui.Text(c, txt).FontSize(12).TextColor(c.Theme().Success).SingleLine().MaxWidthPercent(60)
}

// controlBar 控制条：目标输入 + [开始/停止][选项][复制][导出][重置]。
// 输入框只留主题描边，不填底色，直接铺在窗口底色上；顶部内边距比其它三边
// 小，收紧标题栏与输入框行之间的间距（标题栏本身已占满 48dp）。
func (a *App) controlBar(c *ui.Context) {
	ui.Row(c).FillWidth().Padding(4, 14, 14, 14).Shrink(0).AlignItems(ui.Center).Gap(8).Children(func() {
		in := ui.TextInput(c, &a.target).Grow(1).Height(36).
			Background(ui.Transparent).Placeholder("域名或 IPv4 地址")
		if in.Submitted() { // 回车提交：触发开始/停止
			a.toggle()
		}
		if a.snap.running {
			// 主题没有危险色按钮样式，沿用原生 Button 尺寸并去掉默认描边
			ui.Button(c, "停止").Background(c.Theme().Danger).BorderWidth(0).
				TextColor(c.Theme().AccentText).Height(36).Shrink(0).OnClick(func() { a.toggle() })
		} else {
			ui.PrimaryButton(c, "开始").Height(36).Shrink(0).OnClick(func() { a.toggle() })
		}
		ui.Button(c, "选项").Height(36).Shrink(0).OnClick(a.openOptions)
		ui.Button(c, "复制").Height(36).Shrink(0).OnClick(a.copyTSV)
		ui.Button(c, "导出").Height(36).Shrink(0).OnClick(a.export)
		ui.Button(c, "重置").Height(36).Shrink(0).OnClick(a.reset)
	})
}

// footer 页脚：探测间隔/Ping 大小/作者链接/版本与更新状态。
// 分隔符是独立文本元素，间距由所在行的 Gap 提供：文本尾部空格会被排版
// 吞掉，不能靠 " · " 里的空格留白。
func (a *App) footer(c *ui.Context) {
	muted := c.Theme().TextMuted
	ui.Row(c).Shrink(0).Margin(8, 18, 10, 18).AlignItems(ui.Center).Gap(4).Children(func() {
		ui.Text(c, fmt.Sprintf("探测间隔 %d ms", a.snap.cfg.IntervalMS)).
			FontSize(11).TextColor(muted).SingleLine()
		footerSep(c)
		ui.Text(c, fmt.Sprintf("Ping 大小 %d 字节", a.snap.cfg.Size)).
			FontSize(11).TextColor(muted).SingleLine()
		footerSep(c)
		ui.Text(c, "作者：").FontSize(11).TextColor(muted).SingleLine()
		ui.Link(c, "abluns", params.AuthorURL).FontSize(11)
		footerSep(c)
		ui.Text(c, "v"+params.AppVersion).FontSize(11).TextColor(muted).SingleLine()
		footerSep(c)
		a.updateStatusView(c)
		ui.Spacer(c)
		ui.Text(c, params.TechStack).FontSize(11).TextColor(muted).SingleLine()
	})
}

// footerSep 页脚分隔符
func footerSep(c *ui.Context) {
	ui.Text(c, "·").FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
}

// updateStatusView 页脚更新入口：状态文字 + 可点击。有更新时点击弹确认框，
// 否则重新检查；冷却期内点击只弹 toast 提示剩余秒数，状态文字本身不替换。
// 用空 URL 的原生 Link 承载应用内操作。
func (a *App) updateStatusView(c *ui.Context) {
	link := ui.Link(c, a.updateStatusText(), "").FontSize(11).
		TextColor(a.updateStatusColor(c.Theme()))
	if link.Clicked() {
		a.onUpdateStatus()
	}
}
