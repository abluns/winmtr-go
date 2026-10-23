//go:build windows

// 界面层（Gio 自绘）：配色、尺寸与交互设计；无边框自绘标题栏、丢包率胶囊、
// 选项对话框、复制/导出/toast。
package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// 配色
var (
	colBg       = color.NRGBA{R: 0xf3, G: 0xf5, B: 0xfa, A: 0xff} // 窗口底色
	colPanel    = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff} // 卡片/输入框底色
	colText     = color.NRGBA{R: 0x1e, G: 0x26, B: 0x35, A: 0xff} // 主文字
	colDim      = color.NRGBA{R: 0x68, G: 0x73, B: 0x8a, A: 0xff} // 次要文字
	colAccent   = color.NRGBA{R: 0x3b, G: 0x82, B: 0xf6, A: 0xff} // 主色
	colNum      = color.NRGBA{R: 0x43, G: 0x50, B: 0x6b, A: 0xff} // 数值列文字
	colOk       = color.NRGBA{R: 0x0d, G: 0x9e, B: 0x5f, A: 0xff} // 正常/低丢包
	colWarn     = color.NRGBA{R: 0xc0, G: 0x7c, B: 0x08, A: 0xff} // 警告/中等丢包
	colBad      = color.NRGBA{R: 0xd4, G: 0x3a, B: 0x5e, A: 0xff} // 异常/高丢包
	colOkBg     = color.NRGBA{R: 0x0d, G: 0x9e, B: 0x5f, A: 0x1a} // 正常徽标底
	colWarnBg   = color.NRGBA{R: 0xc0, G: 0x7c, B: 0x08, A: 0x1a} // 警告徽标底
	colBadBg    = color.NRGBA{R: 0xd4, G: 0x3a, B: 0x5e, A: 0x1a} // 异常徽标底
	colLine     = color.NRGBA{R: 0x0f, G: 0x17, B: 0x2a, A: 0x14} // 卡片描边
	colRowLine  = color.NRGBA{R: 0x0f, G: 0x17, B: 0x2a, A: 0x0d} // 行分隔线
	colThBg     = color.NRGBA{R: 0xf8, G: 0xfa, B: 0xfd, A: 0xff} // 表头底色
	colRowHover = color.NRGBA{R: 0x3b, G: 0x82, B: 0xf6, A: 0x0d} // 数据行悬停底色
	colBtnLine  = color.NRGBA{R: 0xd7, G: 0xdc, B: 0xe6, A: 0xff} // 按钮边框
	colBtnLineH = color.NRGBA{R: 0xb9, G: 0xc2, B: 0xd4, A: 0xff} // 按钮悬停边框
	colPillBg   = color.NRGBA{R: 0xf5, G: 0xf7, B: 0xfb, A: 0xff} // 状态胶囊底色
	colDotOff   = color.NRGBA{R: 0xb3, G: 0xba, B: 0xcc, A: 0xff} // 停止状态圆点
	colDotOn    = color.NRGBA{R: 0x0d, G: 0x9e, B: 0x5f, A: 0xff} // 运行状态圆点
	colDotHalo  = color.NRGBA{R: 0x0d, G: 0x9e, B: 0x5f, A: 0x24} // 运行状态圆点光晕
	colWbtnHov  = color.NRGBA{R: 0x0f, G: 0x17, B: 0x2a, A: 0x12} // 窗口按钮悬停底
	colCloseHov = color.NRGBA{R: 0xe8, G: 0x11, B: 0x23, A: 0xff} // 关闭按钮悬停底
	colFocusRg  = color.NRGBA{R: 0x3b, G: 0x82, B: 0xf6, A: 0x1f} // 输入框聚焦光环
	colScrim    = color.NRGBA{R: 0x1e, G: 0x26, B: 0x35, A: 0x59} // 对话框遮罩
	colTipBg    = color.NRGBA{R: 0x1e, G: 0x26, B: 0x35, A: 0xf2} // 悬停提示底
	colFootBg   = color.NRGBA{R: 0xfa, G: 0xfb, B: 0xfd, A: 0xff} // 对话框页脚底色
	// colScroll / colScrollHv 滚动指示条。alpha 比直觉值大一截：Gio 的 color.NRGBA
	// 是 sRGB 值，混合却发生在线性空间，.20 出屏接近 sRGB 231，肉眼几乎看不见。
	// 这里按「出屏 ≈ sRGB 210 / hover 150」反推。
	colScroll   = color.NRGBA{R: 0x0f, G: 0x17, B: 0x2a, A: 0x5b} // 出屏 ≈ sRGB 210
	colScrollHv = color.NRGBA{R: 0x0f, G: 0x17, B: 0x2a, A: 0xb2} // 出屏 ≈ sRGB 150
	// colOnDark 深色 / 渐变底上的前景色：主按钮文字、关闭按钮 hover 图标。
	// 不能写成 color.NRGBA{A: 0xff} —— 那表示「不透明的黑」（RGB 三分量留空即零），
	// 漏掉三个分量就会得到黑字压在蓝紫渐变上。
	colOnDark = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
)

// colWDef 各列的默认宽度（dp）：序号/主机名/归属地/丢包率/发送/接收/最佳/平均/最差/最近。
// 主机名列这里是**下限**，本帧实际宽度还要加上卡片余量（见 colWidths）；用户拖动
// 表头边界后的宽度记在 ui.colW 里，那份一旦非零就覆盖这里。
// 归属地是本版新增列：文本常超宽（如「中国 浙江省 杭州 阿里巴巴」），放不下时靠
// 悬停提示看全称（同主机名的 tooltip 机制）。默认 80dp 是刻意收窄的：固定列合计
// 632dp + 主机名下限 120dp = 752dp，恰好等于默认 780dp 窗口的卡片内框宽，不出
// 横向滚动条；再宽哪怕 1dp 都会默认拉出滚动条。
var colWDef = [10]int{44, hostMinW, 80, 84, 56, 56, 78, 78, 78, 78}

const (
	// titleBarH 标题栏高度。标题栏与下方控制卡之间不留尾部间距（见 screen）。
	//
	// 取 48：内容只有 18dp 的 LOGO 与 25dp 的状态胶囊，54 会让上下各留出十几像素的
	// 空带；44 又偏紧（用户反馈「矮太多」）。48 在 25dp 胶囊上下各留 11.5dp，与右侧
	// 46dp 的窗口按钮也不冲突（3 个按钮共占 138dp，标题栏宽 780dp 远够）。
	titleBarH = 48 // dp
	rowH      = 32 // dp，数据行高度
	headH     = 32 // dp，表头高度（与数据行等高，避免表头/正文交界处错开）
	ctrlH     = 36 // dp，输入框与按钮高度

	// scrollbarThick 滚动条在视口内占据的厚度（dp）：指示条 6 + 轨道两侧各 2dp
	// 内边距，即 material.ScrollbarStyle.Width() 的默认值。末列与表头最后一格本就有
	// 10dp 右内边距，指示条正好落在这条空白里，不压文字、也不必从内容里扣宽度。
	scrollbarThick = 10 // dp
	// hostMinW 主机名列的默认宽度（dp），也是表格最小内容宽的来源：固定列合计 632
	// 加上它得 752。主机名列与其它列一样可拖表头边界改宽，默认值就是这里这 9 个数。
	hostMinW = 120 // dp

	// hostCol 主机名列的索引。它只在所有列都保持默认值时充当「剩余空间吸收列」：
	// 本帧实际宽度由 colWidths 算成 max(默认宽, 视口宽 − 其它列合计)，窗口比表格宽
	// 时吃掉余量、表格铺满卡片。用户一旦拖过任意一列，各列就按设定值渲染，余量留在
	// 右侧或交给横向滚动条，避免拖动右侧列时主机名列反向变宽。
	hostCol = 1

	// colHandleW 表头列宽拖拽命中带的宽度（dp），以列边界为中心左右各半。
	colHandleW = 8 // dp
	// colMinW / colMaxW 拖拽列宽的上下限（dp）：下限防止把列拖到看不见，
	// 上限防止一次误拖把表格拉成几十屏宽。
	colMinW = 40   // dp
	colMaxW = 1200 // dp
)

// layout 五层堆叠：失焦兜底 / 主内容 / 悬停提示 / toast / 模态对话框
func (u *ui) layout(gtx layout.Context) {
	// 每帧重算：主机名单元格只在「被悬停且文字放不下」时重新置位，鼠标一移开就清空
	// （见 hostCell）。tooltipLayer 排在同一列表的 screen 之后，才能读到本帧的值。
	u.tipText = ""
	layout.Stack{}.Layout(gtx,
		layout.Stacked(u.focusCatcher),
		layout.Stacked(u.escapeCatcher),
		layout.Stacked(u.screen),
		layout.Stacked(u.tooltipLayer),
		layout.Stacked(u.toastLayer),
		layout.Stacked(u.dialogLayer),
	)
}

// escapeCatcher 全局 Esc：关闭当前对话框。
//
// 遮罩被有意设计成「点不关」，对话框在极端尺寸下（最小窗口 + 大字号）可能把
// 页脚按钮挤出视口，Esc 是最后一条退路。key.Filter 不设 Focus 时按 Gio 文档
// 匹配任意焦点状态的按键（io/key/key.go:17-20），因此无控件聚焦时也能收到。
func (u *ui) escapeCatcher(gtx layout.Context) layout.Dimensions {
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			u.opts.open, u.lic.open = false, false
		}
	}
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

// focusCatcher 全窗「按下即失焦」兜底：点非输入区域即让输入框失焦。
//
// 只旁听按下、不参与命中竞争（PassOp 放行、且不裁剪区域，故命中恒成立）：任何按下
// 先清除焦点；若按下的正是某个输入框，该编辑器会在同一帧稍后执行
// key.FocusCmd{Tag: 自己}（widget/editor.go:300）把焦点夺回来 —— 命令按 gtx.Execute
// 的调用顺序生效，后调用者胜出。这样无需去推断「这个坐标算不算输入控件」，
// 表格、标题栏这些不含可聚焦控件的地方都能正常失焦。
//
// 不采用「底层放一个铺满窗口的 Clickable」的写法：Clickable 需要拿到 Release 才算
// 点击，而表格区的滚动手势在按下时会 Grab 指针（gesture/gesture.go:333），Release
// 不再投递给其它处理器，点表格就会静默失效。
func (u *ui) focusCatcher(gtx layout.Context) layout.Dimensions {
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &u.focusTag)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &u.focusTag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if pe, ok := ev.(pointer.Event); ok && pe.Kind == pointer.Press {
			gtx.Execute(key.FocusCmd{}) // Tag 为 nil 即清除焦点（io/key/key.go:242）
		}
	}
	return layout.Dimensions{}
}

// screen 主内容：标题栏 / 控制卡 / 表格卡 / 页脚（各区间距 10dp）
func (u *ui) screen(gtx layout.Context) layout.Dimensions {
	drawBackground(gtx)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// 标题栏与控制卡紧贴，中间不留间距（标题栏自身已按 titleBarH 排布）。
		layout.Rigid(u.titleBar),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hpad(gtx, u.controlCard) }),
		layout.Rigid(vgap(10)),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return hpad(gtx, u.tableCard) }),
		layout.Rigid(vgap(10)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return hpad(gtx, u.footer) }),
	)
}

// drawBackground 底色 + 右上蓝光、左下绿光（用线性渐变近似径向光效）
func drawBackground(gtx layout.Context) {
	sz := gtx.Constraints.Max
	defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, colBg)
	w, h := float32(sz.X), float32(sz.Y)
	paint.LinearGradientOp{
		Stop1:  f32.Pt(w, 0),
		Color1: color.NRGBA{R: 0x3b, G: 0x82, B: 0xf6, A: 0x1a},
		Stop2:  f32.Pt(w*0.30, h*0.55),
		Color2: color.NRGBA{R: 0x3b, G: 0x82, B: 0xf6, A: 0x00},
	}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	paint.LinearGradientOp{
		Stop1:  f32.Pt(0, h),
		Color1: color.NRGBA{R: 0x0d, G: 0x9e, B: 0x5f, A: 0x14},
		Stop2:  f32.Pt(w*0.55, h*0.35),
		Color2: color.NRGBA{R: 0x0d, G: 0x9e, B: 0x5f, A: 0x00},
	}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

// titleBar 自绘标题栏：左半区为系统拖动区（含双击最大化/贴边分屏），右侧为窗口按钮
func (u *ui) titleBar(gtx layout.Context) layout.Dimensions {
	h := gtx.Dp(titleBarH)
	gtx.Constraints.Max.Y = h
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			dims := u.titleLeft(gtx)
			// 拖动区铺满整条标题栏。dims 只取内容的自然宽度，高度这里直接钉成 h：
			// 拖动矩形若跟着内容尺寸走，标题栏上下就会各留一条拖不动的死带。
			// 对话框弹出时禁用拖动，避免遮罩区仍被判定为标题栏。
			rect := image.Pt(dims.Size.X, h)
			if !u.opts.open && !u.lic.open {
				defer clip.Rect{Max: rect}.Push(gtx.Ops).Pop()
				system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
			}
			return layout.Dimensions{Size: rect}
		}),
		layout.Rigid(u.winButtons),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(0, gtx.Constraints.Max.Y)}
		}),
	)
}

// titleLeft 标题栏左区：LOGO · 标题 ·（弹性空档）· 状态胶囊，它们与右侧的最小化 /
// 最大化 / 关闭共用同一条水平中线。
//
// 居中是「先量后偏移」，不是把 Constraints.Min.Y 抬到标题栏高度：layout.Flex 会把
// 抬高后的 Min 原样发给子项（flex.go:153 的 Axis.constraints），而 widget.Label 又
// 拿 Constraints.Min 去抬自己的返回尺寸（widget/label.go:94 的 cs.Constrain）—— 文字
// 盒子确实被撑成 44，字形却仍从盒顶开始描（label.go:95 的 Baseline = Size.Y −
// baseline 正是「基线钉在顶上、盒高往下长」的意思），比不抬高更贴顶；状态胶囊更会
// 连上下内边距一起被撑成 54 高。所以沿用 tableRow 的写法：按自然尺寸把内容录进
// macro 量出来，再整体 offset 居中。
func (u *ui) titleLeft(gtx layout.Context) layout.Dimensions {
	w, h := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		// 纵向给 0，LOGO / 文字 / 胶囊才按自然高度排（居中由下面的 Offset 负责）；
		// 横向保持 Min == Max，flexSpacer 才能把状态胶囊顶到最右端。
		gtx.Constraints.Min.Y = 0
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(u.logoView),
			layout.Rigid(hgap(10)),
			layout.Rigid(u.titleText),
			layout.Flexed(1, flexSpacer),
			layout.Rigid(u.statusPill),
			layout.Rigid(hgap(10)),
		)
	})
	call := macro.Stop()
	if off := (h - dims.Size.Y) / 2; off > 0 {
		defer op.Offset(image.Pt(0, off)).Push(gtx.Ops).Pop()
	}
	call.Add(gtx.Ops)
	// 返回整条高度，而不是内容的自然高度：调用方（titleBar）拿它当裁剪框与拖动区
	// 尺寸，必须满高才能让整行标题栏都可拖动。
	return layout.Dimensions{Size: image.Pt(w, h)}
}

// logoView 标题栏 LOGO（18dp，取自 icon.ico）
//
// 位图按当前 DPI 实际需要的物理边长即时盒式重采样，只在边长变化的那一帧重建。
// 不在固定像素数上预缩放：18dp 在 100% 要 18px、200% 要 36px、300% 要 54px，
// 若预缩到 36px，300% 下就只能靠线性插值放大 1.5 倍，LOGO 会发糊；而预缩到 108px
// 又会让 100% 变成 6 倍线性缩小（只有 2×2 个采样点参与），同样劣化。
// 重采样成恰好边长的位图后按 1:1 贴图，缩放系数恒为 1，像素网格天然对齐。
func (u *ui) logoView(gtx layout.Context) layout.Dimensions {
	sz := gtx.Dp(18)
	if u.logoSrc == nil {
		return layout.Dimensions{Size: image.Pt(sz, sz)}
	}
	if u.logo == nil || u.logo.Bounds().Dx() != sz {
		u.logo = scaleBox(u.logoSrc, sz)
	}
	img := paint.NewImageOp(u.logo)
	img.Filter = paint.FilterLinear
	img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	return layout.Dimensions{Size: image.Pt(sz, sz)}
}

// titleText WinMTR-Go · 网络路径质量分析
func (u *ui) titleText(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(lbl(u.th, "WinMTR", 13.5, colText, font.SemiBold)),
		layout.Rigid(lbl(u.th, "-Go", 13.5, colAccent, font.SemiBold)),
		layout.Rigid(lbl(u.th, " · 网络路径质量分析", 12, colDim, font.Normal)),
	)
}

// statusPill 状态胶囊（右侧）
func (u *ui) statusPill(gtx layout.Context) layout.Dimensions {
	on := u.snap.running
	txt := "已停止"
	if on {
		txt = fmt.Sprintf("运行中 · %s (%s) · 已发送 %d 个探测包", u.snap.target, u.snap.dest, u.snap.probes)
	}
	return panel(gtx, gtx.Dp(999), colPillBg, colLine, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(9), Right: unit.Dp(12)}.Layout(gtx,
			func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.statusDot(gtx, on) }),
					layout.Rigid(hgap(7)),
					// 单行省略：窗口变窄时 Flex 只给剩余宽度，不限制行数会折成多行
					// 把标题栏撑高、压住表格（等宽字体下尤其明显）。
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.Label(u.th, unit.Sp(12), txt)
						l.Color, l.MaxLines = colDim, 1
						return l.Layout(gtx)
					}),
				)
			})
	})
}

// statusDot 状态圆点：运行中且有焦点时叠加呼吸光晕（1.6s 一个周期）。
// 失焦（含最小化）后停止动画，避免后台窗口为了一个圆点持续 25fps 整窗重绘。
func (u *ui) statusDot(gtx layout.Context, on bool) layout.Dimensions {
	box := gtx.Dp(15)
	d := gtx.Dp(8)
	if on && u.focused {
		phase := float64(gtx.Now.UnixNano()%1_600_000_000) / 1.6e9
		r := d + 2*gtx.Dp(unit.Dp(float32(4+3*(1-math.Abs(2*phase-1))))) // 光晕直径 8→22dp
		halo := image.Rectangle{Min: image.Pt((box-r)/2, (box-r)/2), Max: image.Pt((box+r)/2, (box+r)/2)}
		defer clip.UniformRRect(halo, r/2).Push(gtx.Ops).Pop()
		paint.Fill(gtx.Ops, colDotHalo)
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(40 * time.Millisecond)}) // 驱动动画
	}
	dot := image.Rectangle{Min: image.Pt((box-d)/2, (box-d)/2), Max: image.Pt((box+d)/2, (box+d)/2)}
	defer clip.UniformRRect(dot, d/2).Push(gtx.Ops).Pop()
	if on {
		paint.Fill(gtx.Ops, colDotOn)
	} else {
		paint.Fill(gtx.Ops, colDotOff)
	}
	return layout.Dimensions{Size: image.Pt(box, box)}
}

// winButtons 最小化/最大化(还原)/关闭，46dp 宽占满标题栏高度
func (u *ui) winButtons(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(u.winButton(&u.btnMin, "min", false, func() { u.perform(system.ActionMinimize) })),
		layout.Rigid(u.winButton(&u.btnMax, "max", u.maximized, func() { u.perform(system.ActionMaximize) })),
		layout.Rigid(u.winButton(&u.btnClose, "close", false, func() { u.perform(system.ActionClose) })),
	)
}

func (u *ui) winButton(btn *widget.Clickable, kind string, maximized bool, act func()) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		h := gtx.Dp(titleBarH)
		w := gtx.Dp(46)
		// Clickable.layout 会先循环 update 把本帧事件消费干净、再调用内容函数
		// （widget/button.go:83-90），因此 Clicked 必须写在 Layout 之前；
		// 写在内容函数里永远取不到事件，恒为 false。
		if btn.Clicked(gtx) {
			act()
		}
		gtx.Constraints.Max.Y = h
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			close := kind == "close"
			switch {
			case close && btn.Hovered():
				paint.Fill(gtx.Ops, colCloseHov)
			case btn.Hovered():
				paint.Fill(gtx.Ops, colWbtnHov)
			}
			c := colDim
			if close && btn.Hovered() {
				c = colOnDark // 红底上的白色图标
			}
			gtx.Constraints.Min = image.Pt(w, h)
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return winIcon(gtx, c, kind, maximized)
			})
		})
	}
}

// winIcon 10×10 线性图标（最小化/最大化/还原/关闭）
func winIcon(gtx layout.Context, c color.NRGBA, kind string, maximized bool) layout.Dimensions {
	d := float32(gtx.Dp(10))
	u := d / 10
	pt := func(x, y float32) f32.Point { return f32.Pt(x*u, y*u) }
	var p clip.Path
	p.Begin(gtx.Ops)
	switch {
	case kind == "min":
		p.MoveTo(pt(0.5, 5))
		p.LineTo(pt(9.5, 5))
	case kind == "close":
		p.MoveTo(pt(0.5, 0.5))
		p.LineTo(pt(9.5, 9.5))
		p.MoveTo(pt(9.5, 0.5))
		p.LineTo(pt(0.5, 9.5))
	case maximized: // 还原
		p.MoveTo(pt(2.5, 2.5))
		p.LineTo(pt(2.5, 0.5))
		p.LineTo(pt(9.5, 0.5))
		p.LineTo(pt(9.5, 7.5))
		p.LineTo(pt(7.5, 7.5))
		p.MoveTo(pt(0.5, 2.5))
		p.LineTo(pt(7.5, 2.5))
		p.LineTo(pt(7.5, 9.5))
		p.LineTo(pt(0.5, 9.5))
		p.Close()
	default: // 最大化
		p.MoveTo(pt(0.5, 0.5))
		p.LineTo(pt(9.5, 0.5))
		p.LineTo(pt(9.5, 9.5))
		p.LineTo(pt(0.5, 9.5))
		p.Close()
	}
	st := clip.Stroke{Path: p.End(), Width: float32(gtx.Dp(1))}.Op().Push(gtx.Ops)
	paint.Fill(gtx.Ops, c)
	st.Pop()
	return layout.Dimensions{Size: image.Pt(int(d), int(d))}
}

// controlCard 控制卡：目标输入 + [开始/停止][选项][复制][导出][重置]
func (u *ui) controlCard(gtx layout.Context) layout.Dimensions {
	return panel(gtx, gtx.Dp(12), colPanel, colLine, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Inset{Top: unit.Dp(10), Bottom: unit.Dp(10), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx,
			func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, u.hostInput),
					layout.Rigid(hgap(8)),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						txt, danger := "开始", false
						if u.snap.running {
							txt, danger = "停止", true
						}
						return u.primaryButton(gtx, &u.btnStart, txt, danger, u.toggle)
					}),
					layout.Rigid(hgap(8)),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.lineButton(gtx, &u.btnOptions, "选项", u.openOptions)
					}),
					layout.Rigid(hgap(8)),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.lineButton(gtx, &u.btnCopy, "复制", func() { u.copyTSV(gtx) })
					}),
					layout.Rigid(hgap(8)),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.lineButton(gtx, &u.btnExport, "导出", u.export)
					}),
					layout.Rigid(hgap(8)),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.lineButton(gtx, &u.btnReset, "重置", func() {
							u.engine.Reset()
							u.showToast("统计已重置")
						})
					}),
				)
			})
	})
}

// hostInput 目标输入框：白底 1px 描边，聚焦时描边转主色并叠加 3dp 光环
func (u *ui) hostInput(gtx layout.Context) layout.Dimensions {
	// 回车提交：触发开始/停止
	for {
		ev, ok := u.host.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			u.toggle()
		}
	}
	focus := gtx.Focused(&u.host)
	border := colBtnLine
	if focus {
		border = colAccent
	}
	macro := op.Record(gtx.Ops)
	dims := panel(gtx, gtx.Dp(8), colPanel, border, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = gtx.Dp(ctrlH), gtx.Dp(ctrlH)
		// Stack{Alignment:W} = 水平靠左 + 垂直居中。编辑器只返回一行的自然高度，
		// Flex 的 cross-middle 没有参照高度、文字会贴顶；下面那个铺满整框的聚焦层
		// 同时充当占位子项，把 Stack 自身高度顶到 ctrlH，编辑器才被居中。
		return layout.Stack{Alignment: layout.W}.Layout(gtx,
			layout.Stacked(u.hostHitLayer), // 铺满整框（含左右 12dp 内边距）
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					// Stack 把子项 Min 清零了，这里补回整框宽度：编辑器命中区
					// 只到文本自然尺寸，不补的话空框时只有提示文字那么宽，点到
					// 右侧空白既没有 I 形光标、也无法把插入符落到行尾。
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					ed := material.Editor(u.th, &u.host, "域名或 IPv4 地址")
					ed.TextSize = unit.Sp(13.5)
					ed.Color = colText
					ed.HintColor = colDim
					return ed.Layout(gtx)
				})
			}),
		)
	})
	call := macro.Stop()
	if focus {
		sz := dims.Size
		st := clip.UniformRRect(image.Rectangle{Min: image.Pt(-3, -3), Max: image.Pt(sz.X+3, sz.Y+3)}, gtx.Dp(11)).Push(gtx.Ops)
		paint.Fill(gtx.Ops, colFocusRg)
		st.Pop()
	}
	call.Add(gtx.Ops)
	return dims
}

// hostHitLayer 输入框的「按下即聚焦」层，铺满整个输入框。
//
// 需要它是因为编辑器自身的命中区只到「文本 / 提示」的自然尺寸：widget/editor.go:759
// 取 e.text.Dimensions() 去裁剪 event.Op、clicker 与 I 形光标，而 textView.Layout
// 只把 Constraints.Min.X 当最小行宽（widget/text.go:253-265）。空框时提示
// 「域名或 IPv4 地址」只有一百多像素宽，右半边既没有 I 形光标也点不动。
// 本层覆盖到输入框的整框：任意位置按下即聚焦，并把 I 形光标铺满整框。
// 点文字处仍由上层编辑器处理（它不穿透，会挡住本层），插入符定位照旧。
//
// 用「按下」而非 Clickable 的「点击」：本层与 focusCatcher 都在同一帧
// gtx.Execute，而 focusCatcher 在最底层、命令先入队，后入队的本层必然胜出，
// 焦点不闪；若用点击则要等 Release，跨帧期间焦点已被清空，Release 一旦没投递
// 到本层（指针被其它手势 grab、或收到 Cancel）就再也回不来。
//
// 标签字段类型必须是 pointerTag 而不是 struct{}：零尺寸字段会共用地址，
// &u.hostHit 与 &u.focusTag 会被 Gio 认成同一个 event.Tag，事件被先布局的
// focusCatcher 取走（详见 main.go 里 pointerTag 的说明）。
func (u *ui) hostHitLayer(gtx layout.Context) layout.Dimensions {
	sz := gtx.Constraints.Max
	gtx.Constraints.Min = sz
	defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
	pointer.CursorText.Add(gtx.Ops)
	event.Op(gtx.Ops, &u.hostHit)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &u.hostHit, Kinds: pointer.Press})
		if !ok {
			break
		}
		if pe, ok := ev.(pointer.Event); ok && pe.Kind == pointer.Press {
			gtx.Execute(key.FocusCmd{Tag: &u.host})
		}
	}
	return layout.Dimensions{Size: sz}
}

// primaryButton 主按钮（开始蓝紫渐变 / 停止红色渐变）
func (u *ui) primaryButton(gtx layout.Context, btn *widget.Clickable, txt string, danger bool, act func()) layout.Dimensions {
	if btn.Clicked(gtx) && act != nil {
		act()
		// 动作可能关闭对话框或改布局。关闭时本帧的 dialogLayer 已经按旧状态
		// 画过了，不排下一帧就会停在旧画面上，直到鼠标移动或快照刷新。
		// 这里用 InvalidateCmd 而不是 Window.Invalidate：后者有 mayInvalidate
		// 节流，帧内调用可能被吞掉；InvalidateCmd 由输入路由直接排下一帧。
		gtx.Execute(op.InvalidateCmd{})
	}
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		c1 := color.NRGBA{R: 0x3b, G: 0x82, B: 0xf6, A: 0xff}
		c2 := color.NRGBA{R: 0x63, G: 0x66, B: 0xf1, A: 0xff}
		if danger {
			c1 = color.NRGBA{R: 0xe3, G: 0x4d, B: 0x6f, A: 0xff}
			c2 = color.NRGBA{R: 0xc2, G: 0x26, B: 0x4d, A: 0xff}
		}
		if btn.Hovered() { // 悬停提亮 8%（同 brighten）
			c1, c2 = brighten(c1), brighten(c2)
		}
		return gradPanel(gtx, gtx.Dp(8), c1, c2, func(gtx layout.Context) layout.Dimensions {
			return buttonBox(gtx, lbl(u.th, txt, 13, colOnDark, font.Medium))
		})
	})
}

// lineButton 默认按钮：白底 1px 描边
func (u *ui) lineButton(gtx layout.Context, btn *widget.Clickable, txt string, act func()) layout.Dimensions {
	if btn.Clicked(gtx) && act != nil {
		act()
		// 同 primaryButton：关闭对话框等动作要立刻请求下一帧，否则会停在旧画面上。
		gtx.Execute(op.InvalidateCmd{})
	}
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		border, bg := colBtnLine, colPanel
		if btn.Hovered() {
			border, bg = colBtnLineH, color.NRGBA{R: 0xfa, G: 0xfb, B: 0xfe, A: 0xff}
		}
		return panel(gtx, gtx.Dp(8), bg, border, func(gtx layout.Context) layout.Dimensions {
			return buttonBox(gtx, lbl(u.th, txt, 13, colText, font.Medium))
		})
	})
}

// 表格区（双向滚动）
//
// 两条滚动条都长在可视区边缘：竖的在卡片内右缘、横的在内下缘，且不随内容偏移
// 移动。表头纵向钉住、横向仍随数据行滑动。
// 这里用同一套结构：表头与数据行是兄弟节点、整体被横向平移，纵向滚动只作用于
// 数据行列表（即「纵向不动、横向跟走」）。
//
// 两条滚动条各自持有一个 widget.Scrollbar（点击轨道 / 拖动指示条），叠加画在视口
// 边缘。风格是细指示条，不是 Windows 经典滚动条（箭头 + 灰色轨道）—— 沿用界面
// 自身的扁平语言，只对齐位置与行为。

// tableCard 表格卡：表头 + 数据行 + 两条滚动条
func (u *ui) tableCard(gtx layout.Context) layout.Dimensions {
	return panel(gtx, gtx.Dp(12), colPanel, colLine, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		vp := gtx.Constraints.Max // 视口 = 卡片内框
		if vp.X <= 0 || vp.Y <= 0 {
			return layout.Dimensions{Size: vp}
		}
		// 本帧列宽先算好放在 u.colPx 上：表头与数据行共用同一份，两行才严格对齐。
		// 未手动改过列宽时合计 ≥ 视口宽（主机名列吸收余量）；手动改过则按设定值，
		// 宽于视口才出横向滚动条。
		u.colPx = u.colWidths(gtx, vp.X)
		contentW := 0
		for _, cw := range u.colPx {
			contentW += cw
		}
		bar := gtx.Dp(scrollbarThick)
		rowsVP := vp.Y - gtx.Dp(headH)
		needV := u.rowsHeight(gtx) > rowsVP
		needH := contentW > vp.X
		vTrackH := vp.Y
		if needH { // 两条同时出现时，竖条把右下角让给横条（同浏览器）
			vTrackH -= bar
		}
		dims := layout.Stack{}.Layout(gtx,
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return u.tableContent(gtx, vp, contentW)
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				if !needV {
					return layout.Dimensions{}
				}
				start, end := normRange(u.listRowOffset(gtx), rowsVP, u.rowsHeight(gtx))
				return u.scrollBar(gtx, &u.list.Scrollbar, layout.Vertical,
					image.Rect(vp.X-bar, 0, vp.X, vTrackH), start, end)
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				if !needH {
					return layout.Dimensions{}
				}
				start, end := normRange(u.hlist.Position.Offset, vp.X, contentW)
				return u.scrollBar(gtx, &u.hbar, layout.Horizontal,
					image.Rect(0, vp.Y-bar, vp.X, vp.Y), start, end)
			}),
		)
		// 滚动条交互（点轨道 / 拖指示条）给出的是归一化位移，换算成像素后写回列表。
		// 必须在两条滚动条的 Layout 之后：Update 在 Layout 内部执行，本帧按旧位置
		// 绘制、位移下一帧生效（material.ListStyle 也是这个顺序）。
		if d := u.list.Scrollbar.ScrollDistance(); d != 0 {
			u.list.ScrollBy(d * float32(len(u.snap.rows)))
		}
		if d := u.hbar.ScrollDistance(); d != 0 {
			u.hlist.ScrollBy(d)
		}
		return dims
	})
}

// tableContent 表头 + 数据行，装在横向滚动列表里。
//
// 交给列表的是「视口」尺寸：它拿 Constraints 的主轴上界当裁剪框与滚动范围。子项拿到
// 的 Max.X 会被 Gio 换成 +inf（layout/list.go:120 的 Axis.constraints(0, inf, …)），
// 所以子项可以比视口宽；横向列表只有 1 个子项，Position.Offset 就是滚动偏移（不会
// 被换算到 First 上）。layout.Horizontal 是 Axis 的零值，无需初始化。
func (u *ui) tableContent(gtx layout.Context, vp image.Point, contentW int) layout.Dimensions {
	gtx.Constraints.Min = image.Pt(0, vp.Y)
	gtx.Constraints.Max = vp
	// PassOp：横向列表的滚动处理器覆盖整个表格区（gesture.Scroll 的 Filter 含
	// Press/Drag/Release），默认会屏蔽下层的失焦兜底；放行后点表格空白处仍能清除
	// 输入框焦点（同 tableRows）。
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	return u.hlist.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		sz := image.Pt(contentW, vp.Y)
		gtx.Constraints.Min, gtx.Constraints.Max = sz, sz
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(u.tableHeader),
			layout.Flexed(1, u.tableRows),
		)
	})
}

// tableRows 数据行区：纵向滚动列表；无数据时是整块占位
func (u *ui) tableRows(gtx layout.Context) layout.Dimensions {
	if len(u.snap.rows) == 0 {
		return u.emptyRow(gtx)
	}
	// 用 widget.List 而非 material.List：后者在 AnchorStrategy=Occupy 下会从约束里
	// 再扣掉一个滚动条宽度（material/list.go:274），使数据行比表头窄约 10dp，整排
	// 数值列相对表头左移、对不齐。（滚动条改由 tableCard 叠画在视口边缘，与
	// material 的装配方式无关。）
	//
	// PassOp：列表的滚动处理器覆盖整块表格区（gesture.Scroll 的 Filter 含
	// Press/Drag/Release），默认会屏蔽下层的失焦兜底。放行后点表格空白处仍能清除
	// 输入框焦点；列表自身的滚轮/拖拽不受影响，PassOp 只表示「不屏蔽同级处理器」。
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	return u.list.Layout(gtx, len(u.snap.rows),
		func(gtx layout.Context, i int) layout.Dimensions { return u.tableRow(gtx, i) })
}

// scrollBar 画一条滚动条：rect 是它在视口内占据的矩形，start/end 是视口在内容上
// 占据的归一区间（同 widget.Scrollbar.Update 的口径）。
//
// 约束必须恰好等于该矩形：material.ScrollbarStyle.Layout 取 Constraints.Max 的
// 主轴分量当轨道长度（点击 / 拖动的归一分母），并据此把 Min=Max 钉成滚动条自身尺寸
// 后按 E / S 对位（widget/material/list.go:133-155）。
func (u *ui) scrollBar(gtx layout.Context, bar *widget.Scrollbar, axis layout.Axis, rect image.Rectangle, start, end float32) layout.Dimensions {
	sz := rect.Size()
	gtx.Constraints.Min, gtx.Constraints.Max = sz, sz
	defer op.Offset(rect.Min).Push(gtx.Ops).Pop()
	st := material.Scrollbar(u.th, bar)
	st.Indicator.Color, st.Indicator.HoverColor = colScroll, colScrollHv
	st.Indicator.MajorMinLen = unit.Dp(24) // 默认 FingerSize(48dp) 对表格偏长
	return st.Layout(gtx, axis, start, end)
}

// rowsHeight 数据行内容的总高度（像素）
func (u *ui) rowsHeight(gtx layout.Context) int { return len(u.snap.rows) * gtx.Dp(rowH) }

// listRowOffset 竖向列表当前的滚动偏移（像素）。layout.Position 的 Offset 是
// 「相对第 First 项顶边」的偏移，加上 First 项之前的行高才是内容坐标下的偏移。
func (u *ui) listRowOffset(gtx layout.Context) int {
	return u.list.Position.First*gtx.Dp(rowH) + u.list.Position.Offset
}

// colWidths 算出本帧各列的实际宽度（像素）。
//
// 每列先取「用户拖拽后的宽度，没有就用默认 colWDef」。只有所有列都还是默认值时，
// 主机名列才吸收卡片余量：窗口比表格宽时表格铺满卡片、右侧不留空隙。
// 一旦用户拖过任意一列，各列就按设定值渲染 —— 加宽时差额交给横向滚动条，缩窄时
// 余量留在右侧。否则拖右侧列时余量会反向灌进主机名列，把被拖的列边界钉住不动，
// 看起来倒像是「主机名列在自动变宽」。
func (u *ui) colWidths(gtx layout.Context, vpW int) [10]int {
	var w [10]int
	fixed := 0
	auto := true
	for i := range w {
		dp := colWDef[i]
		if u.colW[i] > 0 {
			dp = u.colW[i]
			auto = false
		}
		w[i] = gtx.Dp(unit.Dp(dp))
		if i != hostCol {
			fixed += w[i]
		}
	}
	if auto {
		if slack := vpW - fixed - w[hostCol]; slack > 0 {
			w[hostCol] += slack
		}
	}
	return w
}

// colDividers 画出各列之间的竖向分隔线。
//
// x 取各列宽度的前缀和，也就是落在两列各 10dp 内边距之间的空白里，不压文字。
// 末列右缘不画：卡片自身已有 1px 描边，再叠一条会变成双线。
//
// 表头与数据行各自在自己的背景层里调用（两处的 sz.X 都是表格内容宽），不放在
// tableContent 里统一画：那样会盖住 colHandle 的悬停高亮线（同为 1px、同一 x，
// 后画的赢），而且数据行区在空表时也要跟着不画。
func (u *ui) colDividers(gtx layout.Context, h int) {
	x := 0
	for i, w := range u.colPx {
		x += w
		if i == len(u.colPx)-1 {
			break
		}
		paint.FillShape(gtx.Ops, colLine, clip.Rect{Min: image.Pt(x, 0), Max: image.Pt(x+1, h)}.Op())
	}
}

// normRange 把「滚动偏移 + 视口长度 / 内容长度」换算成 widget.Scrollbar 需要的
// [0,1] 区间。不可滚动时返回 (0,1)：rangeIsScrollable 判定 end-start < 1 为假，
// 指示条不绘制。
func normRange(off, view, content int) (float32, float32) {
	if content <= 0 || content <= view {
		return 0, 1
	}
	off = min(max(off, 0), content-view)
	return float32(off) / float32(content), float32(off+view) / float32(content)
}

// tableHeader 表头：浅底 + 底部 1px 分隔线
func (u *ui) tableHeader(gtx layout.Context) layout.Dimensions {
	gtx.Constraints.Max.Y = gtx.Dp(headH)
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Min
			paint.FillShape(gtx.Ops, colThBg, clip.Rect{Max: sz}.Op())
			paint.FillShape(gtx.Ops, colLine, clip.Rect{Min: image.Pt(0, sz.Y-1), Max: image.Pt(sz.X, sz.Y)}.Op())
			// 分隔线按 headH 而非 sz.Y 取高：两者相等时无差别，万一 sz.Y 被内容
			// 高度带偏，也让表头与 colHandle 的高亮线保持同一段竖向覆盖范围。
			u.colDividers(gtx, gtx.Dp(headH))
			return layout.Dimensions{Size: sz}
		},
		func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = gtx.Dp(headH), gtx.Dp(headH)
			dims := layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				// 表头统一右对齐（包括序号列），让表头与下方数据在同一列内严格齐平。
				return cols(gtx, u.colPx, [10]layout.Widget{
					rightCell(headText(u.th, "序号", colDim)),
					leftCell(headText(u.th, "主机名", colDim)),
					leftCell(headText(u.th, "归属地", colDim)),
					rightCell(headText(u.th, "丢包率", colDim)),
					rightCell(headText(u.th, "发送", colDim)),
					rightCell(headText(u.th, "接收", colDim)),
					rightCell(headText(u.th, "最佳(ms)", colDim)),
					rightCell(headText(u.th, "平均(ms)", colDim)),
					rightCell(headText(u.th, "最差(ms)", colDim)),
					rightCell(headText(u.th, "最近(ms)", colDim)),
				})
			})
			// 列宽拖拽把手叠在表头文字之上：同层、后注册 → 命中优先于下层（列表的
			// 滚动手势）。layout.Center 的居中偏移在它自己的 op 栈里进栈又出栈，
			// 这里仍在表头坐标原点，与 cols 的列边界是同一坐标系。
			u.colHandles(gtx)
			return dims
		})
}

// colHandles 表头上的列宽拖拽把手：每列右缘一条 colHandleW 宽的命中带（最后一列
// 的右缘即表格内容右缘，同样支持）。
func (u *ui) colHandles(gtx layout.Context) layout.Dimensions {
	total, x := 0, 0
	for i, cw := range u.colPx {
		total += cw
		x += cw
		u.colHandle(gtx, i, x)
	}
	return layout.Dimensions{Size: image.Pt(total, gtx.Dp(headH))}
}

// colHandle 第 i 列右缘的拖拽命中带（i 即被拖动的列）。
//
// 命中带不套 op.Offset：Gio 会把 pointer.Event.Position 换算到处理器自身的坐标系
// （io/input/pointer.go:708 q.invTransform），不偏移时它就等于表格内容坐标，能和列
// 边界位置直接相减。带子随内容横向滚动（与列边界同一层），滚出视口的部分被列表裁
// 掉，自然收不到事件。
//
// Kinds 里没有 pointer.Scroll：落在带子上的滚轮继续往下传给列表，横向滚动不受影响。
// 按下时抓取指针（pointer.GrabCmd），拖到表头之外也不会丢事件。
func (u *ui) colHandle(gtx layout.Context, i, x int) {
	h, half := gtx.Dp(headH), gtx.Dp(colHandleW)/2
	area := clip.Rect{Min: image.Pt(x-half, 0), Max: image.Pt(x+half, h)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &u.colTags[i])
	pointer.CursorColResize.Add(gtx.Ops) // 悬停时系统光标变成左右双箭头

	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target: &u.colTags[i],
			// Cancel 必须订阅：拖拽中指针被系统抢走（失焦等）时 Release 不会来，
			// 收不到 Cancel 则高亮卡死常亮（gio 对 Cancel 同样按 Kinds 过滤）
			Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Enter | pointer.Leave,
		})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Press:
			if pe.Buttons != pointer.ButtonPrimary {
				continue
			}
			// w0 取「本帧实际渲染宽度」而非 u.colW[i]：主机名列平时正被卡片余量撑宽，
			// 直接拿用户设定值当起点，第一次拖动会先跳回设定值再跟手。
			u.colDrag = colDrag{on: true, col: i, x0: int(pe.Position.X), w0: u.colPx[i]}
			gtx.Execute(pointer.GrabCmd{Tag: &u.colTags[i], ID: pe.PointerID})
		case pointer.Drag:
			if !u.colDrag.on || u.colDrag.col != i {
				continue
			}
			px := u.colDrag.w0 + int(pe.Position.X) - u.colDrag.x0
			px = min(max(px, gtx.Dp(colMinW)), gtx.Dp(colMaxW))
			u.colW[i] = int(math.Round(float64(px) / float64(gtx.Metric.PxPerDp)))
		case pointer.Release, pointer.Cancel:
			if u.colDrag.col == i {
				u.colDrag.on = false
			}
		case pointer.Enter:
			u.colHot[i] = true
		case pointer.Leave:
			u.colHot[i] = false
		}
	}

	if u.colHot[i] || (u.colDrag.on && u.colDrag.col == i) {
		paint.FillShape(gtx.Ops, colAccent, clip.Rect{Min: image.Pt(x, 0), Max: image.Pt(x+1, h)}.Op())
	}
	area.Pop()
}

// tableRow 数据行：hover 高亮 + 底部 1px 分隔线（无隔行底色，仅 hover）
func (u *ui) tableRow(gtx layout.Context, i int) layout.Dimensions {
	r := u.snap.rows[i]
	btn := &u.hover[i%maxHops]
	rh := gtx.Dp(rowH)
	gtx.Constraints.Max.Y = rh
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Min
			if btn.Hovered() {
				paint.FillShape(gtx.Ops, colRowHover, clip.Rect{Max: sz}.Op())
			}
			paint.FillShape(gtx.Ops, colRowLine, clip.Rect{Min: image.Pt(0, sz.Y-1), Max: image.Pt(sz.X, sz.Y)}.Op())
			u.colDividers(gtx, sz.Y)
			return layout.Dimensions{Size: sz}
		},
		func(gtx layout.Context) layout.Dimensions {
			// 交给 cols 的最小高度必须是 0。layout.Flex 的块高以 Constraints.Min.Y
			// 起算（layout/flex.go:165 的 maxCross := crossMin），留着行高会让块高
			// 恒等于 32，下面按块高算的居中偏移永远是 0，内容整块贴在行顶。
			gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = 0, rh
			// hover 由透明 Clickable 捕获（不处理点击）
			return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				// 先把整行单元格录进 macro 量出尺寸，再整体垂直居中 —— 不用
				// layout.Center 是因为还要改写返回尺寸，理由见下。
				//
				// Clickable 按内容函数返回的尺寸裁剪（widget/button.go:88）。
				// cols 交叉轴走 Baseline 对齐，块高只取各格「自然高」的最大值
				// （layout/flex.go:166-172），并不含基线偏移：丢包率胶囊比主机名
				// 矮 1px 却要下沉 3px 才能对齐基线，实际占到 22px，超出块高 19px，
				// 底边会被裁掉一条。这里回填整行高度当裁剪框，问题消失。
				//
				// 顺带把命中区从「内容那 19px」扩到整行 32px，行的上下留白也能触发高亮。
				macro := op.Record(gtx.Ops)
				dims := cols(gtx, u.colPx, [10]layout.Widget{
					rightCell(numText(u.th, strconv.Itoa(r.No), 12.2, colNum)),
					leftCell(u.hostCell(r, i)),
					leftCell(u.geoCell(r, i)),
					rightCell(u.lossBadge(r.Loss)),
					rightCell(numText(u.th, strconv.Itoa(r.Sent), 12.2, colNum)),
					rightCell(numText(u.th, strconv.Itoa(r.Recv), 12.2, colNum)),
					rightCell(numText(u.th, r.Best, 12.2, colNum)),
					rightCell(numText(u.th, r.Avg, 12.2, colNum)),
					rightCell(numText(u.th, r.Worst, 12.2, colNum)),
					rightCell(numText(u.th, r.Last, 12.2, colNum)),
				})
				call := macro.Stop()
				off := max((rh-dims.Size.Y)/2, 0)
				tr := op.Offset(image.Pt(0, off)).Push(gtx.Ops)
				call.Add(gtx.Ops)
				tr.Pop()
				return layout.Dimensions{
					Size:     image.Pt(dims.Size.X, rh),
					Baseline: rh - off - dims.Size.Y + dims.Baseline,
				}
			})
		})
}

// hostCell 主机名：域名(粗) + IP(等宽灰) / 仅 IP(粗) / 错误文案(斜体灰)。
//
// i 是数据行序号，用来取本行**独立**的悬停判定器：整行 hover 覆盖 32dp（含数值列），
// 拿它当判据会让鼠标停在「平均(ms)」上也弹出主机名。这个判定器只读 hover、不改事件
// 语义 —— 悬停主机名时整行高亮照常（TestHostNameTooltipOnOverflow），点主机名也照常
// 清除输入框焦点（TestClickBlankInRowsClearsFocus）。
//
// 文字放不下时由 tooltipLayer 在鼠标旁给出全称，判据是「自然宽 > 可用宽」而不是
// widget.Label 的截断标记 —— Gio 的 WrapPolicy 默认不拆词，没有断点的超长域名不会
// 折行、也不带省略号，而是整行溢出后被卡片裁掉（截断标记只对能折行的文本生效）。
func (u *ui) hostCell(r Row, i int) layout.Widget {
	btn := &u.hostHover[i%maxHops]
	return func(gtx layout.Context) layout.Dimensions {
		for btn.Clicked(gtx) {
			// 只借它拿悬停状态，点击语义本身丢弃
		}
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			avail := gtx.Constraints.Max.X
			dims, overflow := u.hostText(gtx, r, avail, btn.Hovered())
			if overflow {
				u.tipText = hostFull(r)
			}
			return dims
		})
	}
}

// hostText 绘制主机名单元格，并报告文字是否超出可用宽度（超出即被裁，需要悬停提示）。
// measure 为 false（鼠标不在本格）时跳过自然宽测量：悬停提示用不上，测量却要为每行
// 多排两次文字，整表每帧白做一倍文字布局。
func (u *ui) hostText(gtx layout.Context, r Row, avail int, measure bool) (layout.Dimensions, bool) {
	if r.IP == "" {
		name := r.Err
		if name == "" {
			name = "主机没有响应"
		}
		l := material.Label(u.th, unit.Sp(13), name)
		l.Color, l.Font.Style, l.MaxLines = colDim, font.Italic, 1
		dims := l.Layout(gtx)
		overflow := measure && u.textWidth(gtx, name, 13, font.Font{Style: font.Italic}) > avail
		return dims, overflow
	}
	if r.Name == "" {
		l := material.Label(u.th, unit.Sp(13), r.IP)
		l.Color, l.Font.Weight, l.MaxLines = colText, font.SemiBold, 1
		dims := l.Layout(gtx)
		overflow := measure && u.textWidth(gtx, r.IP, 13, font.Font{Weight: font.SemiBold}) > avail
		return dims, overflow
	}
	// 域名（雅黑 13sp）与 IP（Consolas 11.5sp）字体、字号都不同，两套
	// ascent/descent 也不一样。Middle 是「按各自盒高居中」，两者的基线必然
	// 错开（实测差约 3px）；Baseline 才是按基线对齐，同一行内两个不同字体的
	// 文本共享基线。
	dims := layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Label(u.th, unit.Sp(13), r.Name)
			l.Color, l.Font.Weight, l.MaxLines = colText, font.SemiBold, 1
			return l.Layout(gtx)
		}),
		layout.Rigid(hgap(5)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Label(u.th, unit.Sp(11.5), r.IP)
			l.Color, l.Font.Typeface, l.MaxLines = colDim, "Consolas", 1
			return l.Layout(gtx)
		}),
	)
	overflow := false
	if measure {
		w := u.textWidth(gtx, r.Name, 13, font.Font{Weight: font.SemiBold}) +
			gtx.Dp(5) + u.textWidth(gtx, r.IP, 11.5, font.Font{Typeface: "Consolas"})
		overflow = w > avail
	}
	return dims, overflow
}

// hostFull 主机名的完整文本（悬停提示与复制/导出的 TSV 共用同一口径）
func hostFull(r Row) string {
	switch {
	case r.IP != "" && r.Name != "":
		return r.Name + " (" + r.IP + ")"
	case r.IP != "":
		return r.IP
	case r.Err != "":
		return r.Err
	default:
		return "主机没有响应"
	}
}

// geoCell 归属地单元格：读缓存渲染（未知/查询中显示「未知」），文字超宽时悬停
// 提示全称。悬停判定与 hostCell 一样用每行独立的 Clickable，不借用整行 hover
// —— 否则鼠标停在数值列上也会弹出归属地。这里只读缓存、绝不触发网络请求，
// 查询由 400ms 快照 goroutine 的 geoRefresh 负责。
func (u *ui) geoCell(r Row, i int) layout.Widget {
	btn := &u.geoHover[i%maxHops]
	return func(gtx layout.Context) layout.Dimensions {
		for btn.Clicked(gtx) {
			// 只借它拿悬停状态，点击语义本身丢弃
		}
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			avail := gtx.Constraints.Max.X
			txt := u.geo.text(r.IP)
			l := material.Label(u.th, unit.Sp(12), txt)
			l.Color, l.MaxLines = colText, 1
			dims := l.Layout(gtx)
			if btn.Hovered() && u.textWidth(gtx, txt, 12, font.Font{}) > avail {
				u.tipText = txt
			}
			return dims
		})
	}
}

// textWidth 量出单行文本的自然像素宽（不受宽度约束）。op.Record 的结果被直接丢弃，
// 只取尺寸，不产生任何绘制 —— 用来判断主机名是否放得下。
func (u *ui) textWidth(gtx layout.Context, txt string, size unit.Sp, fnt font.Font) int {
	gtx.Constraints = layout.Constraints{Max: image.Pt(1<<20, gtx.Constraints.Max.Y)}
	macro := op.Record(gtx.Ops)
	l := material.Label(u.th, size, txt)
	l.Font.Style, l.Font.Weight, l.MaxLines = fnt.Style, fnt.Weight, 1
	if fnt.Typeface != "" {
		l.Font.Typeface = fnt.Typeface
	}
	dims := l.Layout(gtx)
	macro.Stop()
	return dims.Size.X
}

// lossBadge 丢包率胶囊：min-width 58dp、圆角 6、三档配色
func (u *ui) lossBadge(loss float64) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		txt := strconv.FormatFloat(loss, 'f', 2, 64) + "%"
		fg, bg := colOk, colOkBg
		if loss > 25 {
			fg, bg = colBad, colBadBg
		} else if loss > 5 {
			fg, bg = colWarn, colWarnBg
		}
		// 文本按自身自然宽度测量：父级传入的是窄列约束，直接沿用会让 "100.00%" 折行撑高胶囊
		gtx.Constraints = layout.Constraints{
			Min: image.Point{},
			Max: image.Pt(gtx.Dp(160), gtx.Constraints.Max.Y),
		}
		macro := op.Record(gtx.Ops)
		tdims := layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(2), Left: unit.Dp(7), Right: unit.Dp(7)}.Layout(gtx,
			func(gtx layout.Context) layout.Dimensions {
				l := material.Label(u.th, unit.Sp(11.5), txt)
				l.Color, l.Font.Typeface, l.Font.Weight = fg, "Consolas", font.SemiBold
				l.MaxLines = 1
				return l.Layout(gtx)
			})
		call := macro.Stop()
		w, h := max(tdims.Size.X, gtx.Dp(58)), tdims.Size.Y
		st := clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(6)).Push(gtx.Ops)
		paint.Fill(gtx.Ops, bg)
		st.Pop()
		off := op.Offset(image.Pt((w-tdims.Size.X)/2, 0)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		off.Pop()
		// 回填基线（纵向偏移为 0，基线原样穿过）。缺了它行内的 Baseline 对齐会
		// 把胶囊当作「基线在底边」处理：要么自己下沉，要么把整行文字顶下去。
		return layout.Dimensions{Size: image.Pt(w, h), Baseline: tdims.Baseline}
	}
}

// emptyRow 无数据占位
func (u *ui) emptyRow(gtx layout.Context) layout.Dimensions {
	gtx.Constraints.Min = gtx.Constraints.Max
	return layout.Center.Layout(gtx, lbl(u.th, "输入目标主机，点击「开始」进行探测", 13, colDim, font.Normal))
}

// footer 页脚：探测间隔/Ping 大小/作者链接/版本/协议
func (u *ui) footer(gtx layout.Context) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Bottom: unit.Dp(10)}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			// 撑满宽度：flexSpacer 按 Constraints.Min 回填自身宽度，父级不给
			// Min == Max 时弹性空档就是 0 宽，右侧技术栈贴不到右缘。
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(lbl(u.th, fmt.Sprintf("探测间隔 %d ms · Ping 大小 %d 字节 · 作者：",
					u.snap.cfg.IntervalMS, u.snap.cfg.Size), 11, colDim, font.Normal)),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if u.btnLink.Clicked(gtx) {
						openURL(authorURL)
					}
					return u.btnLink.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						macro := op.Record(gtx.Ops)
						dims := lbl(u.th, "abluns", 11, colAccent, font.Normal)(gtx)
						call := macro.Stop()
						if u.btnLink.Hovered() { // 悬停时显示下划线
							paint.FillShape(gtx.Ops, colAccent,
								clip.Rect{Min: image.Pt(0, dims.Size.Y-1), Max: image.Pt(dims.Size.X, dims.Size.Y)}.Op())
						}
						call.Add(gtx.Ops)
						return dims
					})
				}),
				layout.Rigid(lbl(u.th, " · "+appVersion+" · ", 11, colDim, font.Normal)),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if u.btnLicense.Clicked(gtx) {
						u.openLicense()
					}
					col := colDim
					if u.btnLicense.Hovered() { // 可点击弹出许可证对话框，悬停变主色提示
						col = colAccent
					}
					return u.btnLicense.Layout(gtx, lbl(u.th, licenseNotice, 11, col, font.Normal))
				}),
				layout.Flexed(1, flexSpacer),
				layout.Rigid(lbl(u.th, techStack, 11, colDim, font.Normal)),
			)
		})
}

// dialogLayer 模态层：遮罩 + 对话框（选项 / 许可证，页脚互斥入口不会同开）
func (u *ui) dialogLayer(gtx layout.Context) layout.Dimensions {
	if !u.opts.open && !u.lic.open {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	scrim, card := &u.opts.scrim, layout.Widget(u.dialogCard)
	if u.lic.open {
		scrim, card = &u.lic.scrim, u.licenseCard
	}
	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			// Stack 会把 Stacked 子项的 Constraints.Min 清零，而 widget.Clickable 以
			// Constraints.Min 作为自身裁剪范围——不显式铺满就会得到一个空裁剪框，
			// 遮罩既画不出来、也点不到。这里强制撑满整窗。
			//
			// 遮罩只挡不关：点击窗内任意位置都不关闭对话框，只有「取消」「关闭」按钮能关。
			// 仍保留 Clickable 是为了吞掉点击——遮罩本身要是没有指针处理器，
			// 事件会穿透到下面的表格与输入框。
			gtx.Constraints.Min = gtx.Constraints.Max
			return scrim.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				paint.FillShape(gtx.Ops, colScrim, clip.Rect{Max: gtx.Constraints.Max}.Op())
				return layout.Dimensions{Size: gtx.Constraints.Max}
			})
		}),
		layout.Stacked(card),
	)
}

// dialogTitle 对话框标题条：标题文字 + 底部分隔线。
//
// 分隔线画在「含内边距的整块」底边，而不是标题文字盒的底边。layout.Background
// 的背景子项拿到的是内容尺寸（layout/stack.go:137-150），若把 Background 放在
// Inset 内部，线就紧贴文字下沿，与下方正文的间距全压在 Inset 的 Bottom 上，
// 视觉上标题与分割线粘在一起（选项、许可证两个弹窗共用此条）。
func dialogTitle(th *material.Theme, txt string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Background{}.Layout(gtx,
			func(gtx layout.Context) layout.Dimensions {
				sz := gtx.Constraints.Min
				paint.FillShape(gtx.Ops, colLine,
					clip.Rect{Min: image.Pt(0, sz.Y-1), Max: image.Pt(sz.X, sz.Y)}.Op())
				return layout.Dimensions{Size: sz}
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(13), Bottom: unit.Dp(13), Left: unit.Dp(18), Right: unit.Dp(18)}.Layout(gtx,
					func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(lbl(th, txt, 14.5, colText, font.SemiBold)),
							layout.Flexed(1, flexSpacer),
						)
					})
			})
	}
}

// dialogCard 选项对话框（400dp 宽）
func (u *ui) dialogCard(gtx layout.Context) layout.Dimensions {
	gtx.Constraints.Max.X = gtx.Dp(400)
	return panel(gtx, gtx.Dp(14), colPanel, colLine, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(dialogTitle(u.th, "选项")),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { // 表单
				return layout.Inset{Top: unit.Dp(16), Bottom: unit.Dp(16), Left: unit.Dp(18), Right: unit.Dp(18)}.Layout(gtx,
					func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return u.optRow(gtx, "间隔（秒）：", &u.opts.iv, &u.opts.ivHit)
							}),
							layout.Rigid(vgap(13)),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return u.optRow(gtx, "Ping大小(字节)：", &u.opts.size, &u.opts.sizeHit)
							}),
							layout.Rigid(vgap(13)),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return u.optRow(gtx, "列表中的最大主机数：", &u.opts.maxRows, &u.opts.maxRowsHit)
							}),
							layout.Rigid(vgap(13)),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return u.optCheck(gtx, "解析名称：", &u.opts.resolve)
							}),
							layout.Rigid(vgap(13)),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return u.optRow(gtx, "归属地APIKey：", &u.opts.key, &u.opts.keyHit)
							}),
						)
					})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { // 按钮区
				return layout.Background{}.Layout(gtx,
					func(gtx layout.Context) layout.Dimensions {
						sz := gtx.Constraints.Min
						// 必须裁剪到自身盒内：paint.Fill 是无界填充，会覆盖整块卡片，
						// 把先绘制好的标题与表单一起涂掉。
						paint.FillShape(gtx.Ops, colFootBg, clip.Rect{Max: sz}.Op())
						paint.FillShape(gtx.Ops, colLine, clip.Rect{Max: image.Pt(sz.X, 1)}.Op())
						return layout.Dimensions{Size: sz}
					},
					func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(13), Bottom: unit.Dp(13), Left: unit.Dp(18), Right: unit.Dp(18)}.Layout(gtx,
							func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Flexed(1, flexSpacer),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return u.primaryButton(gtx, &u.opts.ok, "保存", false, u.applyOptions)
									}),
									layout.Rigid(hgap(9)),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return u.lineButton(gtx, &u.opts.cancel, "取消", func() { u.opts.open = false })
									}),
								)
							})
					})
			}),
		)
	})
}

// licenseCard 许可证对话框（460dp 宽）：标题 + 可滚动 LICENSE 全文 + 关闭按钮，
// 骨架与 dialogCard 同源（panel 圆角描边 / 标题条 / 页脚按钮条）
func (u *ui) licenseCard(gtx layout.Context) layout.Dimensions {
	gtx.Constraints.Max.X = gtx.Dp(460)
	// 卡片限高：按自然高度（约 476dp）居中时，最小窗口 380dp 下卡片上下都会被裁掉，
	// 页脚「关闭」落到窗口外点不到。正文用 Flexed 吸收差额：窗口够高保持原高度，
	// 不够高先压协议区，页脚始终留在视口内。
	maxH := gtx.Dp(476)
	if lim := gtx.Constraints.Max.Y - 2*gtx.Dp(16); lim < maxH {
		maxH = max(lim, gtx.Dp(200))
	}
	gtx.Constraints.Max.Y = maxH
	return panel(gtx, gtx.Dp(14), colPanel, colLine, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(dialogTitle(u.th, "许可证")),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { // 协议全文
				return layout.Inset{Top: unit.Dp(14), Bottom: unit.Dp(14), Left: unit.Dp(18), Right: unit.Dp(18)}.Layout(gtx,
					func(gtx layout.Context) layout.Dimensions {
						// material.List 自带可见滚动条：正文远超一屏时，
						// 只靠滚轮没有任何可滚动提示（标题与正文都无滚动条）。
						lst := material.List(u.th, &u.lic.list)
						lst.Indicator.Color, lst.Indicator.HoverColor = colScroll, colScrollHv
						lst.Indicator.MajorMinLen = unit.Dp(24)
						return lst.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
							return lbl(u.th, licenseText, 12, colText, font.Normal)(gtx)
						})
					})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { // 按钮区
				return layout.Background{}.Layout(gtx,
					func(gtx layout.Context) layout.Dimensions {
						sz := gtx.Constraints.Min
						// 必须裁剪到自身盒内：paint.Fill 是无界填充，会覆盖整块卡片，
						// 把先绘制好的标题与正文一起涂掉。
						paint.FillShape(gtx.Ops, colFootBg, clip.Rect{Max: sz}.Op())
						paint.FillShape(gtx.Ops, colLine, clip.Rect{Max: image.Pt(sz.X, 1)}.Op())
						return layout.Dimensions{Size: sz}
					},
					func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(13), Bottom: unit.Dp(13), Left: unit.Dp(18), Right: unit.Dp(18)}.Layout(gtx,
							func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Flexed(1, flexSpacer),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return u.lineButton(gtx, &u.lic.close, "关闭", func() { u.lic.open = false })
									}),
								)
							})
					})
			}),
		)
	})
}

// optLabel 选项对话框的定宽标签（134dp）。
// 必须回填固定宽度，否则 Flex 按文字自然宽分配，各行的输入框起点会参差不齐。
func optLabel(th *material.Theme, txt string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		w := gtx.Dp(134)
		gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
		l := material.Label(th, unit.Sp(13), txt)
		l.Color, l.MaxLines = colText, 1
		d := l.Layout(gtx)
		return layout.Dimensions{Size: image.Pt(w, d.Size.Y)}
	}
}

// optRow 表单项：定宽标签 + 数字输入框。hit 是该行「按下即聚焦」层的指针标签。
func (u *ui) optRow(gtx layout.Context, labelTxt string, ed *widget.Editor, hit *pointerTag) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(optLabel(u.th, labelTxt)),
		layout.Rigid(hgap(10)),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			w, h := gtx.Constraints.Max.X, gtx.Dp(33)
			box := image.Pt(w, h)
			panel(gtx, gtx.Dp(8), colPanel, colBtnLine, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min, gtx.Constraints.Max = box, box
				layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx,
					func(gtx layout.Context) layout.Dimensions {
						// 同 hostInput：编辑器不响应 Min.Y，须用 Stack{W} 才能垂直居中。
						// 底层子项是整框的按下即聚焦层，兼当占位（否则编辑器命中区
						// 只到文本自然尺寸，空白处点不动，见 optHitLayer）。
						return layout.Stack{Alignment: layout.W}.Layout(gtx,
							layout.Stacked(func(gtx layout.Context) layout.Dimensions {
								return u.optHitLayer(gtx, ed, hit)
							}),
							layout.Stacked(func(gtx layout.Context) layout.Dimensions {
								// 字体沿用主题默认（雅黑），与主输入框一致。不能用 Consolas：
								// 它的 lineGap 特别大且被 gioui 并入行盒 descent（text/gotext.go:807-809
								// 的 -Descent+Gap，见 gio-pitfalls 第 19 条），光标高 = 整个行盒、与
								// 字形刚性绑定在不对称的行盒上 —— 文字居中则光标偏 4px，光标居中则
								// 文字偏 4px，无解。雅黑 lineGap = 0，行盒对称，Stack{W} 块居中后
								// 文字与光标同时落在正中。
								e := material.Editor(u.th, ed, "")
								e.TextSize = unit.Sp(13)
								e.Color = colText
								return e.Layout(gtx)
							}),
						)
					})
				return layout.Dimensions{Size: box}
			})
			return layout.Dimensions{Size: box}
		}),
	)
}

// optHitLayer 选项输入框的「按下即聚焦」层，铺满整框。
//
// 需要它是因为编辑器自身的命中区只到「文本/提示」的自然尺寸（widget/editor.go:759），
// 而选项输入框的提示是空串——空框时命中区几乎零宽，表现为点击输入框大部分区域都
// 无法取得焦点。方案同 hostInput 的 hostHitLayer：用「按下」而非 Clickable 的
// 「点击」（Release 可能被其它手势 grab 而收不到，焦点回不来），本层与失焦兜底
// 在同一帧 gtx.Execute，后入队的 FocusCmd 胜出，焦点不闪。
func (u *ui) optHitLayer(gtx layout.Context, ed *widget.Editor, hit *pointerTag) layout.Dimensions {
	sz := gtx.Constraints.Max
	gtx.Constraints.Min = sz
	defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
	pointer.CursorText.Add(gtx.Ops)
	event.Op(gtx.Ops, hit)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: hit, Kinds: pointer.Press})
		if !ok {
			break
		}
		if pe, ok := ev.(pointer.Event); ok && pe.Kind == pointer.Press {
			gtx.Execute(key.FocusCmd{Tag: ed})
		}
	}
	return layout.Dimensions{Size: sz}
}

// optCheck 表单项：定宽标签 + 复选框
func (u *ui) optCheck(gtx layout.Context, labelTxt string, b *widget.Bool) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(optLabel(u.th, labelTxt)),
		layout.Rigid(hgap(10)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			cb := material.CheckBox(u.th, b, "")
			cb.Size = 16
			cb.Color, cb.IconColor = colDim, colAccent
			return cb.Layout(gtx)
		}),
	)
}

// tooltipLayer 悬停提示：主机名放不下时在鼠标旁显示全称。
//
// 排在主内容之后、toast 与对话框之前 —— 要压在表格之上，又不能盖住模态层。
// 鼠标位置靠一个只旁听 Move/Enter/Leave 的输入处理器取得：PassOp 放行，既不参与
// 命中竞争，也不会把事件从下面的表格、输入框手里抢走。
func (u *ui) tooltipLayer(gtx layout.Context) layout.Dimensions {
	sz := gtx.Constraints.Max
	const kinds = pointer.Move | pointer.Enter | pointer.Leave
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &u.tipTag)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &u.tipTag, Kinds: kinds})
		if !ok {
			break
		}
		if pe, ok := ev.(pointer.Event); ok {
			u.mouse = image.Pt(int(pe.Position.X), int(pe.Position.Y))
		}
	}
	if u.tipText == "" {
		return layout.Dimensions{Size: sz}
	}
	// 宽度上限：长主机名不撑出窗口，超出则折行
	gtx.Constraints.Max.X = max(min(sz.X-gtx.Dp(16), gtx.Dp(460)), gtx.Dp(120))
	macro := op.Record(gtx.Ops)
	tdims := layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(10), Right: unit.Dp(10)}.
		Layout(gtx, lbl(u.th, u.tipText, 11.5, colOnDark, font.Normal))
	call := macro.Stop()
	w, h := tdims.Size.X, tdims.Size.Y
	// 默认落在鼠标右下方；贴到窗口右缘 / 下缘时翻到另一侧，避免被裁
	x, y := u.mouse.X+gtx.Dp(14), u.mouse.Y+gtx.Dp(18)
	if x+w > sz.X {
		x = u.mouse.X - gtx.Dp(14) - w
	}
	if y+h > sz.Y {
		y = u.mouse.Y - gtx.Dp(18) - h
	}
	defer op.Offset(image.Pt(max(x, 0), max(y, 0))).Push(gtx.Ops).Pop()
	st := clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(6)).Push(gtx.Ops)
	paint.Fill(gtx.Ops, colTipBg)
	st.Pop()
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: sz}
}

// toastLayer 底部居中提示条
func (u *ui) toastLayer(gtx layout.Context) layout.Dimensions {
	if u.toast == "" || time.Now().After(u.toastTill) {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	return layout.Stack{Alignment: layout.S}.Layout(gtx,
		// Stack 的自身尺寸取所有子项的最大值，只有一个子项时它就是该子项大小，
		// S 对齐无从体现（提示条会落在左上角）。先放一个撑满窗口的占位子项。
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: gtx.Constraints.Max}
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(18)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return panel(gtx, gtx.Dp(9), colPanel, colLine, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(9), Bottom: unit.Dp(9), Left: unit.Dp(18), Right: unit.Dp(18)}.Layout(gtx,
						lbl(u.th, u.toast, 13, colText, font.Normal))
				})
			})
		}),
	)
}

// 通用绘制与布局辅助

// panel 先按内容自然尺寸测量，再绘制圆角底与 1px 描边
func panel(gtx layout.Context, radius int, bg, border color.NRGBA, content layout.Widget) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	dims := content(gtx)
	call := macro.Stop()
	sz := dims.Size
	if sz.X <= 0 || sz.Y <= 0 {
		return dims
	}
	// 圆角半径不得超过短边的一半：胶囊样式传入的大半径（如 999dp）若直接交给
	// 裁剪路径会生成退化的自交圆角矩形，进而破坏同一批次中其它图元的绘制。
	if maxR := min(sz.X, sz.Y) / 2; radius > maxR {
		radius = maxR
	}
	st := clip.UniformRRect(image.Rectangle{Max: sz}, radius).Push(gtx.Ops)
	defer st.Pop()
	if border.A == 0 {
		paint.Fill(gtx.Ops, bg)
		call.Add(gtx.Ops)
		return dims
	}
	// 1px 描边：底色打满后内缩 1px 再铺内部底色
	paint.Fill(gtx.Ops, border)
	inner := image.Rectangle{Min: image.Pt(1, 1), Max: image.Pt(sz.X-1, sz.Y-1)}
	if inner.Dx() <= 0 || inner.Dy() <= 0 {
		return dims
	}
	ist := clip.UniformRRect(inner, max(radius-1, 0)).Push(gtx.Ops)
	paint.Fill(gtx.Ops, bg)
	// 内容同样裁剪到内框。卡片内的底色元素
	// （表头浅灰、行分隔线、对话框页脚条）都按整卡盒铺开，会把那 1px 描边一并盖住
	// —— 表现为表头比正文宽 1px、与边框不齐平。
	call.Add(gtx.Ops)
	ist.Pop()
	return dims
}

// gradPanel 渐变底 + 圆角（135° 线性渐变）
func gradPanel(gtx layout.Context, radius int, c1, c2 color.NRGBA, content layout.Widget) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	dims := content(gtx)
	call := macro.Stop()
	sz := dims.Size
	st := clip.UniformRRect(image.Rectangle{Max: sz}, radius).Push(gtx.Ops)
	defer st.Pop()
	paint.LinearGradientOp{
		Stop1:  f32.Pt(0, 0),
		Color1: c1,
		Stop2:  f32.Pt(float32(sz.X), float32(sz.Y)),
		Color2: c2,
	}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	call.Add(gtx.Ops)
	return dims
}

// buttonBox 按钮内容盒：固定高度 + 水平留白，垂直居中
func buttonBox(gtx layout.Context, content layout.Widget) layout.Dimensions {
	gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = gtx.Dp(ctrlH), gtx.Dp(ctrlH)
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(14), Right: unit.Dp(14)}.Layout(gtx, content)
	})
}

// lbl 文本标签
func lbl(th *material.Theme, txt string, size unit.Sp, c color.NRGBA, weight font.Weight) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		l := material.Label(th, size, txt)
		l.Color, l.Font.Weight = c, weight
		return l.Layout(gtx)
	}
}

// numText 等宽数值文本（数据行 .num）
func numText(th *material.Theme, txt string, size unit.Sp, c color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		l := material.Label(th, size, txt)
		l.Color, l.Font.Typeface, l.MaxLines = c, "Consolas", 1
		return l.Layout(gtx)
	}
}

// headText 表头文本：11.5sp/500，常规字体（非等宽），单行
func headText(th *material.Theme, txt string, c color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		l := material.Label(th, unit.Sp(11.5), txt)
		l.Color, l.Font.Weight, l.MaxLines = c, font.Medium, 1
		return l.Layout(gtx)
	}
}

// cols 按固定列宽排布 9 个单元格（主机名列弹性），每格左右各 10dp 内边距。
//
// cols 按 width 给出的列宽铺一行单元格。width 由 colWidths 逐帧算好、表头与数据行
// 共用同一份，各行的列边界必然一致。
//
// 交叉轴用 Baseline 而非 Middle：一行里序号(Consolas 12.2sp)、主机名(雅黑 13sp)、
// IP 小字(Consolas 11.5sp)、胶囊(Consolas 11.5sp)字体字号各不相同，各自的
// ascent/descent 也不一样。「按盒高居中」会让每格落在各自的基线上，实测序号比
// 主机名高 3px；「按基线对齐」才是浏览器里同一行单元格的默认表现（td 的
// vertical-align:baseline）。
//
// 每格都要回填 Baseline：本层为了改写 Size.X 得包一层 Rigid，没法直接返回 Inset 的
// 结果，但基线必须原样带出去。丢了它，交叉轴的 Baseline 对齐会把该格当成「基线贴底
// 边」（b = 整个盒高），主机名反而成了整行的对齐基准，其它列被推到它底边那条线上。
func cols(gtx layout.Context, width [10]int, cells [10]layout.Widget) layout.Dimensions {
	kids := make([]layout.FlexChild, 0, 10)
	for i, cell := range cells {
		w, content := width[i], cell
		kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = w
			dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, content)
			return layout.Dimensions{Size: image.Pt(w, dims.Size.Y), Baseline: dims.Baseline}
		}))
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Baseline}.Layout(gtx, kids...)
}

// leftCell 单元格内容左对齐
func leftCell(w layout.Widget) layout.Widget { return w }

// rightCell 单元格内容右对齐（Flexed 占位取子组件返回尺寸，spacer 必须回填 Constraints.Min）。
// 交叉轴同样是 Baseline：这里唯一有实体的子项是文字，spacer 高度为 0 只受基线偏移
// 影响（无可见效果），因此返回的尺寸与基线就是文字的尺寸与基线。
func rightCell(w layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
			layout.Flexed(1, flexSpacer),
			layout.Rigid(w),
		)
	}
}

// flexSpacer 占满剩余空间的弹性 spacer
func flexSpacer(gtx layout.Context) layout.Dimensions {
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Min.X, 0)}
}

// hgap 固定宽度 spacer
func hgap(dp unit.Dp) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(gtx.Dp(dp), 0)}
	}
}

// vgap 固定高度 spacer
func vgap(dp unit.Dp) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(0, gtx.Dp(dp))}
	}
}

// hpad 页面左右留白
func hpad(gtx layout.Context, w layout.Widget) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(14), Right: unit.Dp(14)}.Layout(gtx, w)
}

// brighten 提亮 8%
func brighten(c color.NRGBA) color.NRGBA {
	f := func(v uint8) uint8 { return uint8(min(int(float32(v)*1.08+0.5), 255)) }
	return color.NRGBA{R: f(c.R), G: f(c.G), B: f(c.B), A: c.A}
}
