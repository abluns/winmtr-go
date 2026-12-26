//go:build windows

// 主视图：标题栏自绘区、控制卡、表格卡、页脚。控件一律用 MyGo 原生组件。
package ui

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/abluns/winmtr-go/internal/params"
	"github.com/abluns/winmtr-go/internal/update"
)

// View 建立窗口里的元素，只在窗口打开时运行一次；动态内容由信号绑定更新。
func (a *App) View() {
	c := ui.Current()
	a.ctx = c
	c.SetTheme(theme())
	// 根节点由 MyGo 铺主题背景色，这里不再自铺底色
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.titleBar()
		a.controlBar()
		a.tableCard()
		a.footer()
	})
	a.dialogs()
}

// titleBar 标题栏自绘区：LOGO、标题与状态文字；右侧系统窗口按钮区由
// c.TitleBar() 让出（最小化/最大化/关闭走 MyGo 原生，支持贴边分屏）。
func (a *App) titleBar() {
	c := ui.Current()
	bar := c.TitleBar()
	ui.Row().Style(
		s.NoShrink(true),
		s.Align(s.Center),
		s.Dynamic(func() s.Attr {
			b := bar.Get()
			return s.Of(
				s.Height(s.Px(max(b.Height, params.TitleBarHeight))),
				s.Padding(0, b.Right+10, 0, 14),
			)
		}),
	).DragWindow().Children(func() {
		a.logoView()
		ui.Box().Style(s.Width(10), s.NoShrink(true))
		a.titleText()
		ui.Spacer()
		a.statusText()
	})
}

// logoView 标题栏 LOGO（18dp，取自 icon.png），按需缩放交给 GPU
func (a *App) logoView() {
	if a.Logo == nil {
		return
	}
	ui.Image(a.Logo).Style(s.Width(18), s.Height(18), s.NoShrink(true))
}

// titleText 标题：WinMTR（主色 -Go）+ 副标题。同一段落内分段设样式，
// 由原生 RichText 负责排版与基线对齐。
func (a *App) titleText() {
	ui.RichText(func() {
		ui.Text("WinMTR").Style(s.FontSize(13.5), s.FontWeight(600))
		ui.Text("-Go").Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(s.Palette.Accent))
		ui.Text(" · 网络路径质量分析").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	}).Style(s.SingleLine(true))
}

// statusText 标题栏状态文字：只在探测进行中显示（原生 Text，不加底色），
// 停止时不常驻任何文字，由原生 toast 统一提示。
func (a *App) statusText() {
	ui.Show(func() bool { return a.snap.Get().running }, func() {
		ui.Text(func() string {
			snap := a.snap.Get()
			return fmt.Sprintf("运行中 · %s (%s) · 已发送 %d 个探测包", snap.target, snap.dest, snap.probes)
		}).Style(s.FontSize(12), s.TextColor(s.Palette.Success), s.SingleLine(true), s.MaxWidth(s.Percent(60)))
	})
}

// controlBar 控制条：目标输入 + [开始/停止][选项][复制][导出][重置]。
// 输入框只留主题描边，不填底色，直接铺在窗口底色上；顶部内边距比其它三边
// 小，收紧标题栏与输入框行之间的间距（标题栏本身已占满 48dp）。
func (a *App) controlBar() {
	ui.Row().Style(s.Width(s.Fill), s.Padding(4, 14, 14, 14), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		in := ui.TextInput(a.target).
			OnSubmit(a.submitTarget).
			OnChange(func() {
				// 继续键入按输入内容查询，清掉键盘高亮
				a.histOpen.Set(true)
				a.histIdx.Set(-1)
			}).
			OnTextKey(func(k ui.TextKey) bool {
				switch k.Key {
				case ui.KeyDown, ui.KeyUp:
					if !a.histOpen.Peek() {
						a.histIdx.Set(-1) // 从收起状态展开：高亮从端点重新开始
					}
					a.histOpen.Set(true)
					a.moveHistHighlight(k.Key == ui.KeyDown)
					return true
				case ui.KeyEscape:
					if a.histOpen.Peek() {
						a.closeHist()
						return true
					}
				}
				return false
			}).
			Placeholder("域名或 IPv4 地址").
			Label("目标主机").
			Style(s.Grow(1), s.Height(36), s.Background(s.Transparent))
		a.targetInput(in)
		ui.Show(func() bool { return a.snap.Get().running },
			func() {
				// 主题没有危险色按钮样式，按 PrimaryButton 的官方模式补上
				// 同色系悬停与按下反馈，避免悬停时回落到默认的灰底白字
				ui.Button("停止").Style(s.Background(s.Palette.Danger), s.BorderWidth(0), s.TextColor(s.Palette.AccentText),
					s.Hover(s.Background(s.Hex("#b91c1c"))), s.Pressed(s.Background(s.Hex("#991b1b"))),
					s.Height(36), s.NoShrink(true)).OnClick(func() { a.toggle() })
			},
			func() {
				ui.PrimaryButton("开始").Style(s.Height(36), s.NoShrink(true)).OnClick(func() { a.toggle() })
			},
		)
		ui.Button("选项").Style(s.Height(36), s.NoShrink(true)).OnClick(a.openOptions)
		ui.Button("复制").Style(s.Height(36), s.NoShrink(true)).OnClick(a.copyTSV)
		ui.Button("导出").Style(s.Height(36), s.NoShrink(true)).OnClick(a.export)
		ui.Button("重置").Style(s.Height(36), s.NoShrink(true)).OnClick(a.reset)
	})
}

// targetInput 目标输入框与查询历史下拉：点击输入框、键入或按上下键展开
// 历史，上下键与鼠标悬停移动高亮，回车按高亮项或输入内容开始探测；点击
// 一条记录仅填入目标，开始与否由用户点「开始」决定。Escape、点击面板外
// 或输入框失焦收起。
func (a *App) targetInput(in ui.Element) {
	in.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind != ui.PointerPress {
			return
		}
		a.histOpen.Set(true)
		a.histIdx.Set(-1)
	})
	in.OnFocus(func(focused bool) {
		if !focused {
			a.closeHist()
		}
	})
	ui.PopoverBase(in, a.histOpen, func(panel ui.Element) {
		a.histDropdown(panel, in)
	})
}

// histDropdown 查询历史面板：每行一条历史，底部是《清除所有查询记录》。
// 面板点击不抢走输入框焦点（KeepFocus），键入与上下键持续可用。
func (a *App) histDropdown(panel, in ui.Element) {
	t := ui.Untrack(func() *ui.Theme { return ui.Current().Theme() })
	// 主题弹层同款外观；宽度不小于输入框，限高防遮挡表格
	panel.KeepFocus().Style(
		s.MinWidth(func() s.Length { return s.Px(in.Size().Get().Width) }),
		s.MaxHeight(t.Space(90)),
		s.Margin(t.Space(1), 0, 0, 0),
		s.Padding(t.Space(1)),
		s.Radius(t.Radius+2),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.18)}),
	)
	ui.Show(func() bool { return len(a.hist.Get()) == 0 },
		func() {
			ui.Text("暂无查询记录").Style(
				s.FontSize(12),
				s.TextColor(s.Palette.TextMuted),
				s.Padding(t.Space(1.5), t.Space(2.5)),
				s.SingleLine(true),
			)
		},
		func() {
			ui.For(a.hist, func(item string) string { return item }, func(item string) {
				row := ui.Row().Style(
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Padding(t.Space(1.5), t.Space(2.5)),
					s.Radius(t.Radius),
					s.Dynamic(func() s.Attr {
						if a.histIdx.Get() == slices.Index(a.hist.Get(), item) {
							return s.Background(s.Palette.SurfaceHover)
						}
						return s.Attr{}
					}),
				).OnHover(func(in bool) {
					// 鼠标悬停等同选中：高亮跟随指针，回车即按该项查询。
					if in {
						if idx := slices.Index(a.hist.Peek(), item); idx >= 0 && a.histIdx.Peek() != idx {
							a.histIdx.Set(idx)
						}
					}
				})
				row.Children(func() {
					pick := ui.Row().Style(s.Grow(1), s.Align(s.Center))
					pick.Children(func() {
						ui.Text(item).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.SingleLine(true))
						ui.Spacer()
					})
					pick.OnClick(func() {
						a.selectHistory(slices.Index(a.hist.Peek(), item))
					})
					// 行尾删除按钮：无外观按钮 + 叉号文本，与选择区同级，不触发整行。
					del := ui.ButtonBase().Label("删除 "+item).Group().Style(
						s.NoShrink(true),
						s.Width(t.Space(5)),
						s.Height(t.Space(5)),
						s.Radius(t.Radius),
						s.Hover(s.Background(s.Palette.SurfacePressed)),
					)
					del.Children(func() {
						ui.Text("×").Style(
							s.FontSize(13),
							s.TextColor(s.Palette.TextMuted),
							s.SingleLine(true),
							s.GroupHover(s.TextColor(s.Palette.Text)),
						)
					})
					del.OnClick(func() {
						a.removeHistory(slices.Index(a.hist.Peek(), item))
					})
				})
			})
			ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Margin(2, 0), s.Background(s.Palette.Border), s.NoShrink(true))
			clearRow := ui.Row().Style(
				s.Width(s.Fill),
				s.Align(s.Center),
				s.Padding(t.Space(1.5), t.Space(2.5)),
				s.Radius(t.Radius),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
			)
			clearRow.Children(func() {
				ui.Text("清除所有查询记录").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			clearRow.OnClick(func() {
				a.closeHist()
				a.ClearQueryHistory()
				a.show("已清除全部查询记录")
			})
		},
	)
}

// footer 页脚：探测间隔/Ping 大小/作者链接/版本与更新状态。
// 分隔符是独立文本元素，间距由所在行的 Gap 提供：文本尾部空格会被排版
// 吞掉，不能靠 " · " 里的空格留白。
func (a *App) footer() {
	muted := s.Palette.TextMuted
	ui.Row().Style(s.NoShrink(true), s.Margin(8, 18, 10, 18), s.Align(s.Center), s.Gap(4)).Children(func() {
		ui.Text(func() string {
			return fmt.Sprintf("探测间隔 %d ms", a.snap.Get().cfg.IntervalMS)
		}).Style(s.FontSize(11), s.TextColor(muted), s.SingleLine(true))
		footerSep()
		ui.Text(func() string {
			return fmt.Sprintf("Ping 大小 %d 字节", a.snap.Get().cfg.Size)
		}).Style(s.FontSize(11), s.TextColor(muted), s.SingleLine(true))
		footerSep()
		ui.Text("作者：").Style(s.FontSize(11), s.TextColor(muted), s.SingleLine(true))
		ui.Link("abluns", params.AuthorURL).Style(s.FontSize(11))
		footerSep()
		if a.version != "" {
			ui.Text("v"+a.version).Style(s.FontSize(11), s.TextColor(muted), s.SingleLine(true))
			footerSep()
		}
		a.updateStatusView()
		ui.Spacer()
		ui.Text(params.TechStack).Style(s.FontSize(11), s.TextColor(muted), s.SingleLine(true))
	})
}

// footerSep 页脚分隔符
func footerSep() {
	ui.Text("·").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
}

// updateStatusView 页脚更新入口：状态文字 + 可点击。有更新时点击弹确认框，
// 否则重新检查；冷却期内点击只弹 toast 提示剩余秒数，状态文字本身不替换。
// 用空 URL 的原生 Link 承载应用内操作。
func (a *App) updateStatusView() {
	ui.Link(func() string { return update.StatusText(a.uState.Get()) }, "").
		OnClick(a.onUpdateStatus).
		Style(
			s.FontSize(11),
			s.NoShrink(true),
			s.TextColor(func() s.Color { return updateStatusColor(a.uState.Get()) }),
		)
}
