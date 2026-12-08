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
			Background(ui.Transparent).Placeholder("域名或 IPv4 地址").Label("目标主机")
		a.targetInput(c, in)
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

// targetInput 目标输入框与查询历史下拉：点击输入框、键入或按上下键展开
// 历史，上下键与鼠标悬停移动高亮，回车按高亮项或输入内容开始探测；点击
// 一条记录仅填入目标，开始与否由用户点「开始」决定。Escape、点击面板外
// 或输入框失焦收起。交互对齐 MyGo Combobox 的公开能力。
func (a *App) targetInput(c *ui.Context, in ui.Element) {
	// Clicked 同时把输入框标成可点击（Combobox 对其输入框的做法），点击
	// 才会被报告；Changed 报告用户键入
	clicked, focused, changed := in.Clicked(), in.Focused(), in.Changed()
	switch {
	case !focused:
		a.closeHist()
	case changed:
		// 继续键入按输入内容查询，清掉键盘高亮
		a.histOpen, a.histIdx = true, -1
	case clicked && !a.histOpen:
		a.histOpen, a.histIdx = true, -1
	}
	down, up := in.Shortcut(0, ui.KeyDown), in.Shortcut(0, ui.KeyUp)
	if down || up {
		if !a.histOpen {
			a.histIdx = -1 // 从收起状态展开：高亮从端点重新开始
		}
		a.histOpen = true
		a.moveHistHighlight(down)
	}
	if in.Submitted() { // 回车提交：高亮的历史项优先，否则按输入内容
		a.submitTarget()
	}
	ui.PopoverBase(c, in, &a.histOpen, func(panel ui.Element) {
		a.histDropdown(c, panel, in)
	})
}

// histDropdown 查询历史面板：每行一条历史，底部是《清除所有查询记录》。
// 面板点击不抢走输入框焦点（KeepFocus），键入与上下键持续可用。
func (a *App) histDropdown(c *ui.Context, panel, in ui.Element) {
	t := c.Theme()
	// 主题弹层同款外观；宽度不小于输入框，限高防遮挡表格
	panel.KeepFocus().MinWidth(in.Bounds().W).MaxHeight(t.Space(90)).
		Margin(t.Space(1), 0, 0, 0).Padding(t.Space(1)).Radius(t.Radius+2).
		Background(t.Background).Border(1, t.Border).
		Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.18))
	if len(a.hist) == 0 {
		ui.Text(c, "暂无查询记录").FontSize(12).TextColor(t.TextMuted).
			Padding(t.Space(1.5), t.Space(2.5)).SingleLine()
		return
	}
	for i, item := range a.hist {
		row := ui.Row(c).FillWidth().AlignItems(ui.Center).
			Padding(t.Space(1.5), t.Space(2.5)).Radius(t.Radius)
		// 鼠标悬停等同选中：高亮跟随指针，回车即按该项查询。高亮用主题
		// 灰 SurfaceHover 而非 Accent：与底色过渡柔和，指针快速滑动时无
		// 强跳变的迟滞观感（引擎同步本身即时，见探针验证）
		if row.Hovered() && a.histIdx != i {
			a.histIdx = i
		}
		if a.histIdx == i {
			row = row.Background(t.SurfaceHover)
		}
		row = row.Children(func() {
			ui.Text(c, item).FontSize(12.5).TextColor(t.Text).SingleLine()
			ui.Spacer(c)
			// 行尾删除按钮：MyGo toast 关闭按钮的同款原生写法
			// （ButtonBase 无外观按钮 + 叉号文本），命中最内层，不触发整行。
			// hover 配色对齐官方按钮 pressed 态：底色加深一级（SurfacePressed），
			// 图标改用正文色 Text——亮色主题下深字配浅底、暗色主题下淡字配
			// 深底，两个主题都有足够对比
			del := ui.ButtonBase(c).Label("删除 " + item).Shrink(0).
				Width(t.Space(5)).Height(t.Space(5)).Radius(t.Radius)
			xc := t.TextMuted
			if del.Hovered() {
				del = del.Background(t.SurfacePressed)
				xc = t.Text
			}
			del.Children(func() {
				ui.Text(c, "×").FontSize(13).TextColor(xc).SingleLine()
			})
			if del.Clicked() {
				a.removeHistory(i)
			}
		})
		if row.Clicked() { // 点击记录：填入目标，不自动开始查询
			a.selectHistory(i)
		}
	}
	ui.Box(c).Height(1).FillWidth().Margin(2, 0).Background(t.Border).Shrink(0)
	clearRow := ui.Row(c).FillWidth().AlignItems(ui.Center).
		Padding(t.Space(1.5), t.Space(2.5)).Radius(t.Radius)
	if clearRow.Hovered() {
		clearRow = clearRow.Background(t.SurfaceHover)
	}
	clearRow = clearRow.Children(func() {
		ui.Text(c, "清除所有查询记录").FontSize(12).TextColor(t.TextMuted).SingleLine()
	})
	if clearRow.Clicked() {
		a.closeHist()
		a.ClearQueryHistory()
		a.show("已清除全部查询记录")
	}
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
