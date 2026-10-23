//go:build windows

package main

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
)

// 点击回归测试。
//
// 背景：Gio 的 Clickable.layout 会先循环 Update 把本帧事件消费干净，再调用内容
// 函数（widget/button.go:83-90）。因此把 Clicked 写在 Layout 的内容函数里时，
// 事件早已被取走，Clicked 恒为 false —— 表现为「所有按钮点击都无效」。下面两个
// 用例把这个行为固定住，防止再次写反。

// optionBtn 控制卡「选项」按钮的中心坐标（PxPerDp=1，由离屏快照像素测量得到）。
// 控制卡紧贴标题栏下沿（标题栏 48dp，卡占 y=48..103），控件带在卡内 10dp 内边距
// 里即 y=58..93，中心 76。
const (
	optionBtnX = 540
	optionBtnY = 76
)

// newHarness 构造一个不依赖窗口的离屏 ui 及其输入路由
func newHarness() (*ui, *input.Router, *op.Ops) {
	u := newUI()
	return u, new(input.Router), new(op.Ops)
}

// renderFrame 渲染一帧整窗界面并提交本帧的输入操作
func renderFrame(u *ui, router *input.Router, ops *op.Ops, now time.Time) {
	renderFrameAt(u, router, ops, now, image.Pt(winW, winH))
}

// renderFrameAt 同 renderFrame，窗口尺寸可指定：横向滚动只在窄窗下触发
// （表格最小内容宽 = 固定列 632dp + 主机名列 120dp = 752dp，恰等于默认窗口视口）。
func renderFrameAt(u *ui, router *input.Router, ops *op.Ops, now time.Time, size image.Point) {
	ops.Reset()
	u.layout(layout.Context{
		Ops:         ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         now,
		Source:      router.Source(),
		Constraints: layout.Exact(size),
	})
	router.Frame(ops)
}

// TestSnapshotSame 固定「无变化不重绘」的判据：运行状态、计数、配置或任一行统计
// 变了都必须认为不同；完全一致时才能跳过刷新。
func TestSnapshotSame(t *testing.T) {
	base := snapshot{
		running: true, target: "example.com", dest: "1.1.1.1", probes: 10,
		rows: []Row{{No: 1, Name: "a", IP: "1.1.1.1", Sent: 10, Recv: 10}},
		cfg:  DefaultConfig(),
	}
	clone := func() snapshot {
		c := base
		c.rows = append([]Row(nil), base.rows...)
		return c
	}
	if !base.same(clone()) {
		t.Fatal("完全相同的快照被判为不同")
	}
	mutations := []struct {
		name string
		do   func(*snapshot)
	}{
		{"运行状态", func(s *snapshot) { s.running = false }},
		{"目标", func(s *snapshot) { s.target = "other" }},
		{"探测计数", func(s *snapshot) { s.probes++ }},
		{"配置", func(s *snapshot) { s.cfg.Size++ }},
		{"行统计", func(s *snapshot) { s.rows[0].Sent++ }},
		{"行数", func(s *snapshot) { s.rows = nil }},
	}
	for _, m := range mutations {
		s := clone()
		m.do(&s)
		if base.same(s) {
			t.Fatalf("%s 变化后仍被判为相同", m.name)
		}
	}
}

// rowOffsetPx 数据行列表当前的滚动偏移（PxPerDp = 1，像素即 dp）
func rowOffsetPx(u *ui) int {
	return u.listRowOffset(layout.Context{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
}

// clickAt 向输入路由注入一次完整的按下 + 抬起。at 是相对时间戳
// （pointer.Event.Time 为 time.Duration，基准未定义）。
func clickAt(router *input.Router, x, y int, at time.Duration) {
	p := f32.Pt(float32(x), float32(y))
	router.Queue(
		pointer.Event{
			Kind: pointer.Press, Source: pointer.Mouse,
			Position: p, Buttons: pointer.ButtonPrimary, Time: at,
		},
		pointer.Event{
			Kind: pointer.Release, Source: pointer.Mouse,
			Position: p, Buttons: pointer.ButtonPrimary, Time: at + time.Millisecond,
		},
	)
}

// TestClickedInsideLayoutIsLost 固定错误写法的行为：Clicked 位于 Layout 的内容
// 函数内，点击事件被 Layout 自身消费，回调永不触发。
func TestClickedInsideLayoutIsLost(t *testing.T) {
	var (
		router input.Router
		ops    op.Ops
		btn    widget.Clickable
		clicks int
	)
	size := image.Pt(200, 50)
	now := time.Now()

	run := func() {
		ops.Reset()
		gtx := layout.Context{
			Ops: &ops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Now: now, Source: router.Source(), Constraints: layout.Exact(size),
		}
		btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if btn.Clicked(gtx) { // ← 写在内容函数里
				clicks++
			}
			return layout.Dimensions{Size: size}
		})
		router.Frame(&ops)
	}

	run()                        // 注册命中区
	clickAt(&router, 100, 25, 0) // 命中按钮中心
	now = now.Add(time.Millisecond)
	run() // 分发事件

	if clicks != 0 {
		t.Fatalf("Clicked 写在 Layout 内容函数内本应收不到点击，实际收到 %d 次", clicks)
	}
}

// TestClickedBeforeLayoutWorks 固定修复后的写法：Clicked 在 Layout 之前调用，
// 同一坐标的点击必然触发回调。
func TestClickedBeforeLayoutWorks(t *testing.T) {
	var (
		router input.Router
		ops    op.Ops
		btn    widget.Clickable
		clicks int
	)
	size := image.Pt(200, 50)
	now := time.Now()

	run := func() {
		ops.Reset()
		gtx := layout.Context{
			Ops: &ops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Now: now, Source: router.Source(), Constraints: layout.Exact(size),
		}
		if btn.Clicked(gtx) { // ← 先判定
			clicks++
		}
		btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: size}
		})
		router.Frame(&ops)
	}

	run()
	clickAt(&router, 100, 25, 0)
	now = now.Add(time.Millisecond)
	run()

	if clicks != 1 {
		t.Fatalf("期望收到 1 次点击，实际 %d 次", clicks)
	}
}

// TestOptionButtonOpensDialog 端到端验证：在真实界面布局里点击控制卡的「选项」
// 按钮，应打开选项对话框。
func TestOptionButtonOpensDialog(t *testing.T) {
	u, router, ops := newHarness()
	now := time.Now()

	renderFrame(u, router, ops, now)           // 注册命中区
	clickAt(router, optionBtnX, optionBtnY, 0) // 点击「选项」
	renderFrame(u, router, ops, now.Add(time.Millisecond))

	if !u.opts.open {
		t.Fatal("点击「选项」按钮未打开对话框")
	}
}

// moveAt 向输入路由注入一次鼠标移动
func moveAt(router *input.Router, x, y int, at time.Duration) {
	router.Queue(pointer.Event{
		Kind: pointer.Move, Source: pointer.Mouse,
		Position: f32.Pt(float32(x), float32(y)), Time: at,
	})
}

// TestWindowButtonsHitArea 标题栏窗口按钮的内容只是一个 10dp 图标，若命中区跟着
// 图标尺寸走就只有 10×10，用户几乎点不到。这里把「命中区等于整个 46×48 按钮盒」
// 这一事实固定下来。
func TestWindowButtonsHitArea(t *testing.T) {
	const closeBtnX, closeBtnY = 756, 24 // 标题栏「关闭」按钮中心（按钮盒 y=0..47，图标居中）

	u, router, ops := newHarness()
	now := time.Now()

	renderFrame(u, router, ops, now)
	moveAt(router, closeBtnX, closeBtnY, 0)
	renderFrame(u, router, ops, now.Add(time.Millisecond))

	if !u.btnClose.Hovered() {
		t.Fatal("鼠标位于关闭按钮中心却未判定为 hover，命中区可能被缩成了图标大小")
	}
}

// TestShellExecuteProcResolves 校验「用系统浏览器打开外链」所依赖的 Win32 过程
// 能被解析。ShellExecuteW 位于 shell32.dll，若误声明在 user32.dll 上，编译期不
// 会报错、只在首次调用时 panic，页脚的作者链接会直接把进程打挂。
func TestShellExecuteProcResolves(t *testing.T) {
	if err := procShellExecuteW.Find(); err != nil {
		t.Fatalf("ShellExecuteW 无法解析：%v", err)
	}
}

// hostInputX/Y 主搜索框中心（输入框盒 y=58..93，中心 76）；blankPoints 是若干处
// 「非输入框的空白处」
const (
	hostInputX = 200
	hostInputY = 76
)

// TestPointerTagsDistinct 固定一个踩过的坑：Go 允许同一结构体里的两个零尺寸字段
// 共用地址（&u.hostHit == &u.focusTag 会为 true），而 Gio 以 event.Tag 标签地址
// 区分指针处理器（io/input/router.go:775）。两者一旦撞名，先布局的 focusCatcher
// 会把按下事件取走，输入框聚焦层永远收不到 —— 表现为「点输入框空白处不聚焦」。
// 因此标签字段必须用带一字节的 pointerTag，不能是 struct{}。
func TestPointerTagsDistinct(t *testing.T) {
	u, _, _ := newHarness()
	if any(&u.hostHit) == any(&u.focusTag) {
		t.Fatal("hostHit 与 focusTag 指向同一地址，会被 Gio 当成同一个事件标签")
	}
}

// TestClickBlankInHostInputFocuses 输入框整框任意位置按下都要取得焦点。
//
// 编辑器自身的命中区只到「提示 / 文本」自然尺寸（widget/editor.go:759），空框时
// 提示「域名或 IPv4 地址」只有约一百多像素宽；左内边距、右侧空白与上下窄条此前
// 全都点不动。这里把这些位置逐一固定住，防止命中区再次退化成文字大小。
func TestClickBlankInHostInputFocuses(t *testing.T) {
	pts := []struct {
		name string
		x, y int
	}{
		{"提示文字左侧内边距", 30, hostInputY},
		{"提示文字右侧空白", 300, hostInputY},
		{"靠右空白", 400, hostInputY},
		{"右边缘", 440, hostInputY},
		{"上窄条", 300, hostInputY - 13},
		{"下窄条", 300, hostInputY + 13},
	}
	for _, p := range pts {
		t.Run(p.name, func(t *testing.T) {
			u, router, ops := newHarness()
			now := time.Now()

			renderFrame(u, router, ops, now)
			clickAt(router, p.x, p.y, 0)
			renderFrame(u, router, ops, now.Add(time.Millisecond))

			if !router.Source().Focused(&u.host) {
				t.Fatalf("点击输入框「%s」(%d,%d) 后未取得焦点", p.name, p.x, p.y)
			}
		})
	}
}

// TestClickBlankClearsFocus 校验失焦兜底：点搜索框取得焦点后，再点任意空白处
// 必须丢失焦点。这里覆盖页面留白、卡片间隙、表头、表格空白区、页脚五处 —— 其中
// 表格区被列表的滚动处理器与行 hover 处理器覆盖，需要 PassOp 放行才能穿透。
func TestClickBlankClearsFocus(t *testing.T) {
	blanks := []struct {
		name string
		x, y int
	}{
		{"页面左留白", 5, 300},
		{"控制卡与表格卡之间", 300, 108},
		{"表头", 300, 129},
		{"表格空白区", 300, 300},
		{"页脚", 600, 545},
	}
	for _, b := range blanks {
		t.Run(b.name, func(t *testing.T) {
			u, router, ops := newHarness()
			now := time.Now()

			renderFrame(u, router, ops, now)
			clickAt(router, hostInputX, hostInputY, 0) // 先点搜索框取得焦点
			renderFrame(u, router, ops, now.Add(time.Millisecond))
			if !router.Source().Focused(&u.host) {
				t.Fatal("点击搜索框未取得焦点")
			}

			clickAt(router, b.x, b.y, 100*time.Millisecond) // 再点空白处
			renderFrame(u, router, ops, now.Add(2*time.Millisecond))
			if router.Source().Focused(&u.host) {
				t.Fatalf("点击「%s」(%d,%d) 后搜索框仍持有焦点", b.name, b.x, b.y)
			}
		})
	}
}

// TestClickBlankInRowsClearsFocus 与上一条同因，但表格里已经有数据行：行 hover 的
// Clickable 与列表滚动处理器都覆盖该区域，仍应能穿透到失焦兜底。主机名列还多一层
// 单元格级的悬停判定器（hostCell），同样不得挡住按下事件。
func TestClickBlankInRowsClearsFocus(t *testing.T) {
	for _, p := range []struct {
		name string
		x, y int
	}{
		{"数值列", 300, 200},
		{"主机名列", hostCellX, 200},
	} {
		t.Run(p.name, func(t *testing.T) {
			u, router, ops := newHarness()
			rows := make([]Row, 12)
			for i := range rows {
				rows[i] = Row{No: i + 1, IP: "1.1.1.1", Sent: 3, Recv: 3}
			}
			u.snap = snapshot{rows: rows}
			now := time.Now()

			renderFrame(u, router, ops, now)
			clickAt(router, hostInputX, hostInputY, 0)
			renderFrame(u, router, ops, now.Add(time.Millisecond))
			if !router.Source().Focused(&u.host) {
				t.Fatal("点击搜索框未取得焦点")
			}

			clickAt(router, p.x, p.y, 100*time.Millisecond) // 表格正文的一行上
			renderFrame(u, router, ops, now.Add(2*time.Millisecond))
			if router.Source().Focused(&u.host) {
				t.Fatalf("点击表格「%s」(%d,%d) 后搜索框仍持有焦点", p.name, p.x, p.y)
			}
		})
	}
}

// dialogCancelX/Y 选项对话框「取消」按钮中心（PxPerDp=1，离屏快照像素测量）。
// 表单新增「归属地APIKey」一行后卡片增高 46px：卡片 190..590 × 108..450（原
// 131..427），页脚按钮带随底缘下移，「取消」中心 398 -> 421。
const (
	dialogCancelX = 545
	dialogCancelY = 421
)

// TestDialogScrimClickDoesNotClose 选项对话框只能由「取消」关闭。
//
// 遮罩此前带「点击任意处关闭」，与需求不符。这里固定两件事：点遮罩不关、点「取消」
// 才关；顺带确认遮罩确实吞掉了点击 —— 遮罩若没有指针处理器，事件会穿透到下面的
// 表格与搜索框，表现为点一下遮罩就把输入框聚焦了。
func TestDialogScrimClickDoesNotClose(t *testing.T) {
	u, router, ops := newHarness()
	now := time.Now()

	renderFrame(u, router, ops, now)
	clickAt(router, optionBtnX, optionBtnY, 0)
	renderFrame(u, router, ops, now.Add(time.Millisecond))
	if !u.opts.open {
		t.Fatal("点击「选项」按钮未打开对话框")
	}

	// 遮罩上的两处空白：卡片左侧、卡片下方
	for _, p := range []struct {
		name string
		x, y int
	}{
		{"卡片左侧", 60, 280},
		{"卡片下方", 300, 500},
	} {
		clickAt(router, p.x, p.y, 2*time.Millisecond)
		renderFrame(u, router, ops, now.Add(2*time.Millisecond))
		if !u.opts.open {
			t.Fatalf("点击遮罩「%s」(%d,%d) 关闭了对话框，应只能由「取消」关闭", p.name, p.x, p.y)
		}
		if router.Source().Focused(&u.host) {
			t.Fatalf("点击遮罩「%s」把焦点透传给了搜索框，遮罩未吞掉点击", p.name)
		}
	}

	clickAt(router, dialogCancelX, dialogCancelY, 3*time.Millisecond)
	renderFrame(u, router, ops, now.Add(3*time.Millisecond))
	if u.opts.open {
		t.Fatal("点击「取消」未关闭对话框")
	}
}

// TestDialogCancelSchedulesRedraw 点击「取消」后必须主动排下一帧。
//
// 对话框在本帧已经按旧状态画过；只把 open 置 false 而不排帧，窗口会停在旧画面
// 上，直到鼠标移动或下一次快照刷新才消失，表现为「点了取消有明显延迟」。
func TestDialogCancelSchedulesRedraw(t *testing.T) {
	u, router, ops := newHarness()
	now := time.Now()

	renderFrame(u, router, ops, now)
	clickAt(router, optionBtnX, optionBtnY, 0)
	renderFrame(u, router, ops, now.Add(time.Millisecond))
	if !u.opts.open {
		t.Fatal("点击「选项」按钮未打开对话框")
	}
	router.WakeupTime() // 清掉打开对话框那一帧可能留下的 wakeup

	clickAt(router, dialogCancelX, dialogCancelY, 2*time.Millisecond)
	renderFrame(u, router, ops, now.Add(2*time.Millisecond))
	if u.opts.open {
		t.Fatal("点击「取消」未关闭对话框")
	}
	if _, ok := router.WakeupTime(); !ok {
		t.Fatal("点击「取消」后没有安排下一帧，对话框会停留在旧画面上")
	}
}

// TestColsKeepsBaseline 固定一个坑：cols 会给每个格子套一层「定宽 / 弹性」包装来改写
// Size.X，而 layout.Dimensions 的 Baseline 零值就是 0，很容易顺手丢掉。丢掉之后
// 交叉轴的 Baseline 对齐会把该格当成「基线贴底边」（ascent = 整个盒高），它反而成了
// 全行的对齐基准，别的列被推到它底边那条线上 —— 表现就是序号、主机名、数值的基线
// 互相错开（实测差 3px，即用户报告的「小字和 1.1.1.1 / one.one.one.one 没垂直对齐」）。
func TestColsKeepsBaseline(t *testing.T) {
	// 盒子只回尺寸与基线，不画东西
	box := func(h, bl int) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(10, h), Baseline: bl}
		}
	}
	// 前两格是「ascent 最大」的候选（序号列与主机名列），后面几格矮一些
	cells := [10]layout.Widget{box(20, 5), box(20, 8)} // ascent 15 / 12
	for i := 2; i < 10; i++ {
		cells[i] = box(14, 4) // ascent 10
	}
	var ops op.Ops
	gtx := layout.Context{
		Ops: &ops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: time.Now(),
		Constraints: layout.Constraints{Max: image.Pt(752, 32)},
	}
	dims := cols(gtx, [10]int{100, 100, 100, 100, 100, 100, 100, 100, 100, 100}, cells)
	if want := 20 - 15; dims.Baseline != want {
		t.Fatalf("cols 基线 = %d，期望 %d（块高 %d − 最大 ascent 15）：包装层把子项的 Baseline 丢了",
			dims.Baseline, want, dims.Size.Y)
	}
}

// TestRowHoverCoversWholeRow 数据行 hover 的命中区应是整行（32dp），而不是内容那
// 19dp —— 整行（含上下留白）都要能触发高亮，而不只是内容那 19dp。
func TestRowHoverCoversWholeRow(t *testing.T) {
	u, router, ops := newHarness()
	u.snap = snapshot{rows: []Row{{No: 1, IP: "1.1.1.1", Sent: 1, Recv: 1}}}
	now := time.Now()

	renderFrame(u, router, ops, now)
	moveAt(router, 300, 149, 0) // 行 1 上沿（行 146..177，行分隔线落在 177/209/241…）
	renderFrame(u, router, ops, now.Add(time.Millisecond))

	if !u.hover[0].Hovered() {
		t.Fatal("鼠标位于数据行上沿却未判定为 hover，行命中区可能被缩成了内容高度")
	}
}

// TestScrollAxisRouting 表格的两个滚动轴互不干扰：纵向滚轮只动数据行列表，横向滚轮
// 只动横向列表。两条滚动条各驱动一个 layout.List（层级上横向在外、纵向在内），
// Gio 的输入路由按 pointer.Filter.ScrollX / ScrollY 把滚动增量按轴分给各自的处理器
// （io/input/pointer.go:337 clampScroll）。接反了就会互相带动。
func TestScrollAxisRouting(t *testing.T) {
	const w, h = 620, 420 // 窄窗：卡片内容 592px < 最小内容宽 752px，横向可滚动
	u, router, ops := newHarness()
	rows := make([]Row, 40)
	for i := range rows {
		rows[i] = Row{No: i + 1, IP: "1.1.1.1", Sent: 3, Recv: 3}
	}
	u.snap = snapshot{rows: rows}
	now := time.Now()
	size := image.Pt(w, h)
	renderFrameAt(u, router, ops, now, size)

	at := f32.Pt(300, 300) // 表格正文上
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: at, Time: 0})
	router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at,
		Scroll: f32.Pt(0, 200), Time: time.Millisecond})
	renderFrameAt(u, router, ops, now.Add(time.Millisecond), size)
	if off := rowOffsetPx(u); off != 200 {
		t.Fatalf("纵向滚轮后数据行偏移 = %d，期望 200", off)
	}
	if off := u.hlist.Position.Offset; off != 0 {
		t.Fatalf("纵向滚轮把横向列表也滚了：offset = %d", off)
	}

	router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at,
		Scroll: f32.Pt(120, 0), Time: 2 * time.Millisecond})
	renderFrameAt(u, router, ops, now.Add(2*time.Millisecond), size)
	if off := u.hlist.Position.Offset; off == 0 {
		t.Fatal("横向滚轮没有滚动横向列表")
	}
	if off := rowOffsetPx(u); off != 200 {
		t.Fatalf("横向滚轮把纵向列表也滚了：偏移 %d -> %d", 200, off)
	}
}

// dragAt 向输入路由注入一次「按下 → 移动 → 抬起」。
//
// 中间那步必须是 pointer.Move：Gio 只在指针处于按下状态时把 Move 内部转成 Drag
// （io/input/pointer.go:758），直接投递 Drag 会 panic（:771 unsupported pointer
// event type）。
func dragAt(router *input.Router, x0, y0, x1, y1 int, at time.Duration) {
	p0, p1 := f32.Pt(float32(x0), float32(y0)), f32.Pt(float32(x1), float32(y1))
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: p0, Buttons: pointer.ButtonPrimary, Time: at},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: p1, Buttons: pointer.ButtonPrimary, Time: at + time.Millisecond},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p1, Buttons: pointer.ButtonPrimary, Time: at + 2*time.Millisecond},
	)
}

// hostCellX / hostRow1Y 主机名单元格内的采样点：控制卡 y=48..103，表头 y=114..146，
// 行 1 为 y=146..178；主机名列去掉 44dp 序号列、再让开 10dp 内边距，从 x=58 起。
const (
	hostCellX  = 100
	hostRow1Y  = 162
	valueCellX = 600 // 同一行的「平均(ms)」列
)

// TestHostNameTooltipOnOverflow 主机名放不下时，鼠标悬停该单元格要弹出全称，
// 移到同一行的数值列则收起 —— 悬停判定必须是单元格级，不能借用覆盖整行的 hover。
//
// 判据是「自然宽 > 可用宽」而不是 widget.Label 的截断标记：Gio 默认不拆词，超长
// 域名不会折行、也不带省略号，而是整行溢出后被卡片裁掉，截断标记对它恒为 0。
func TestHostNameTooltipOnOverflow(t *testing.T) {
	long := strings.Repeat("very-long-hostname.", 12) + "example.com"
	u, router, ops := newHarness()
	u.snap = snapshot{rows: []Row{{No: 1, Name: long, IP: "1.1.1.1", Sent: 1, Recv: 1}}}
	now := time.Now()

	renderFrame(u, router, ops, now)
	if u.tipText != "" {
		t.Fatalf("鼠标尚未进入窗口就弹出了提示：%q", u.tipText)
	}

	moveAt(router, hostCellX, hostRow1Y, 0)
	renderFrame(u, router, ops, now.Add(time.Millisecond))
	if want := long + " (1.1.1.1)"; u.tipText != want {
		t.Fatalf("悬停超长主机名未弹出全称提示：got %q want %q", u.tipText, want)
	}
	// 单元格级悬停判定器不得影响整行 hover 高亮（整行都是命中区）
	if !u.hover[0].Hovered() {
		t.Fatal("悬停主机名单元格后整行 hover 高亮丢失")
	}

	moveAt(router, valueCellX, hostRow1Y, 2*time.Millisecond)
	renderFrame(u, router, ops, now.Add(2*time.Millisecond))
	if u.tipText != "" {
		t.Fatalf("鼠标移到数值列后仍弹出主机名提示：%q", u.tipText)
	}
}

// TestHostNameTooltipNotOnShortName 主机名放得下时不该弹提示。
// 样本须是 120dp 默认列宽（内框 100px）下确实放得下的：仅 IP 一项。
func TestHostNameTooltipNotOnShortName(t *testing.T) {
	u, router, ops := newHarness()
	u.snap = snapshot{rows: []Row{{No: 1, Name: "one.one.one.one", IP: "1.1.1.1", Sent: 1, Recv: 1}}}
	u.colW[hostCol] = 320 // 把主机名列拖宽到放得下该样本（320dp 内框 300px）

	now := time.Now()

	renderFrame(u, router, ops, now)
	moveAt(router, hostCellX, hostRow1Y, 0)
	renderFrame(u, router, ops, now.Add(time.Millisecond))
	if u.tipText != "" {
		t.Fatalf("主机名并未超出列宽却弹出了提示：%q", u.tipText)
	}
}

// colBoundaryX 主机名列右缘（= 列边界 1）在窗口坐标下的横坐标：卡片左边距 14dp +
// 序号列 44dp + 主机名列默认渲染宽 120dp。默认 780dp 窗口下卡片内框 752dp，新增
// 归属地列（80dp）后固定列合计 632dp，主机名列保持下限 120dp（见 colWidths），
// 表格内容宽 752dp 恰好铺满视口、不出横向滚动条。
// 表头纵向占 y=114..146（控制卡 y=48..103，其后 gap 10dp）。
const (
	colBoundaryX = 14 + 44 + 120
	colHeaderY   = 130
)

// TestColResizeByHeaderDrag 表头列边界可拖动改列宽：把主机名列拉宽后，超长主机名能
// 整行显示，不必再靠横向滚动或悬停提示去看全称。
func TestColResizeByHeaderDrag(t *testing.T) {
	u, router, ops := newHarness()
	now := time.Now()
	renderFrame(u, router, ops, now)
	if got := u.colPx[hostCol]; got != 120 {
		t.Fatalf("默认窗口下主机名列渲染宽 = %d，期望 120（列边界坐标由它推出）", got)
	}

	// 向右拖 120px：主机名列 120 -> 240，表格内容宽 752 -> 872，超出视口出横向滚动条
	dragAt(router, colBoundaryX, colHeaderY, colBoundaryX+120, colHeaderY, 0)
	renderFrame(u, router, ops, now.Add(time.Millisecond))
	if got := u.colW[hostCol]; got != 240 {
		t.Fatalf("向右拖 120px 后主机名列宽 = %ddp，期望 240", got)
	}

	// 列宽要到下一帧才反映到渲染尺寸上（colPx 在 tableCard 开头按当前 colW 算出）
	renderFrame(u, router, ops, now.Add(2*time.Millisecond))
	if got := u.colPx[hostCol]; got != 240 {
		t.Fatalf("拖动后本帧渲染宽 = %d，期望 240", got)
	}
	total := 0
	for _, cw := range u.colPx {
		total += cw
	}
	if want := 632 + 240; total != want {
		t.Fatalf("表格内容宽 = %d，期望 %d（其余列不应受影响）", total, want)
	}

	// 向左拖回并越过下限：clamp 到 colMinW，不会把列拖没
	dragAt(router, colBoundaryX+120, colHeaderY, colBoundaryX-500, colHeaderY, 3*time.Millisecond)
	renderFrame(u, router, ops, now.Add(3*time.Millisecond))
	if got := u.colW[hostCol]; got != colMinW {
		t.Fatalf("向左超量拖动后主机名列宽 = %ddp，期望下限 %d", got, colMinW)
	}
	// 显式宽度要真正生效：旧模型会让主机名再吸收 80px 余量、渲染回 120dp，
	// 表现为「主机名列拖窄无效」。
	renderFrame(u, router, ops, now.Add(4*time.Millisecond))
	if got := u.colPx[hostCol]; got != colMinW {
		t.Fatalf("主机名列渲染宽 = %d，期望 %d（显式宽度不应再被余量撑回）", got, colMinW)
	}
}

// TestColResizeNonHostKeepsHostWidth 拖动归属地列（主机名右侧的列）的右缘时，只应改变
// 归属地列：主机名列保持原宽、被拖边界跟手。旧模型把卡片余量无条件灌给主机名列，
// 缩窄归属地列时余量反向加到主机名上，看起来就是「拖归属地，主机名反而变宽」。
func TestColResizeNonHostKeepsHostWidth(t *testing.T) {
	u, router, ops := newHarness()
	now := time.Now()
	renderFrame(u, router, ops, now)
	if got := u.colPx[hostCol]; got != hostMinW {
		t.Fatalf("默认窗口下主机名列渲染宽 = %d，期望 %d", got, hostMinW)
	}
	geoX := colBoundaryX + 80 // 归属地列右缘：序号 44 + 主机名 120 + 归属地 80
	total := func() int {
		n := 0
		for _, cw := range u.colPx {
			n += cw
		}
		return n
	}

	// 向左拖 40：归属地 80 -> 40，主机名保持 120；内容宽 712，右侧留白。
	dragAt(router, geoX, colHeaderY, geoX-40, colHeaderY, 0)
	renderFrame(u, router, ops, now.Add(time.Millisecond))
	renderFrame(u, router, ops, now.Add(2*time.Millisecond))
	if got := u.colPx[hostCol]; got != hostMinW {
		t.Fatalf("拖窄归属地列后主机名列宽 = %d，期望保持 %d（被反向撑大了）", got, hostMinW)
	}
	if got := u.colPx[2]; got != 40 {
		t.Fatalf("归属地列宽 = %d，期望 40", got)
	}
	if got := total(); got != 712 {
		t.Fatalf("缩窄后表格内容宽 = %d，期望 712（归属地缩到 40 后固定列 592 + 主机名 120）", got)
	}

	// 再向右拖 80：归属地 40 -> 120，主机名仍 120；内容宽 792，出横向滚动条。
	dragAt(router, geoX-40, colHeaderY, geoX+40, colHeaderY, 3*time.Millisecond)
	renderFrame(u, router, ops, now.Add(4*time.Millisecond))
	renderFrame(u, router, ops, now.Add(5*time.Millisecond))
	if got := u.colPx[hostCol]; got != hostMinW {
		t.Fatalf("拖宽归属地列后主机名列宽 = %d，期望保持 %d", got, hostMinW)
	}
	if got := u.colPx[2]; got != 120 {
		t.Fatalf("归属地列宽 = %d，期望 120", got)
	}
	if got := total(); got != 792 {
		t.Fatalf("加宽后表格内容宽 = %d，期望 792", got)
	}
}

// TestColHandleHover 鼠标移进列边界应点亮该边界（用于画 1px 竖线），移开即熄灭。
// 顺带固定「命中带只有 8dp 宽」——离得远的表头空白不属于任何边界。
func TestColHandleHover(t *testing.T) {
	u, router, ops := newHarness()
	now := time.Now()
	renderFrame(u, router, ops, now)

	moveAt(router, colBoundaryX, colHeaderY, 0)
	renderFrame(u, router, ops, now.Add(time.Millisecond))
	if !u.colHot[hostCol] {
		t.Fatal("鼠标位于主机名列右缘却未点亮该列边界")
	}

	moveAt(router, colBoundaryX-40, colHeaderY, 2*time.Millisecond) // 边界左侧 40px，超出 ±4dp 命中带
	renderFrame(u, router, ops, now.Add(2*time.Millisecond))
	if u.colHot[hostCol] {
		t.Fatal("鼠标移到命中带之外仍点亮列边界，命中带可能过宽")
	}
}

// TestOptionEditorWholeBoxFocusable 选项输入框的整框都要能取得焦点。
//
// 编辑器命中区只到「文本/提示」自然尺寸（widget/editor.go:759），而选项输入框的
// 提示是空串，空框时命中区几乎零宽 —— 点击输入框大部分区域都拿不到焦点。修复
// 方案与 hostInput 相同：optRow 底层铺一块整框的「按下即聚焦」层（optHitLayer）。
// 这里对每个输入行各点一次「远离文字的右侧空白」，四行都必须能聚焦。
func TestOptionEditorWholeBoxFocusable(t *testing.T) {
	rows := []struct {
		name string
		ed   func(*ui) *widget.Editor
		hit  func(*ui) *pointerTag
	}{
		{"间隔", func(u *ui) *widget.Editor { return &u.opts.iv }, func(u *ui) *pointerTag { return &u.opts.ivHit }},
		{"Ping大小", func(u *ui) *widget.Editor { return &u.opts.size }, func(u *ui) *pointerTag { return &u.opts.sizeHit }},
		{"最大主机数", func(u *ui) *widget.Editor { return &u.opts.maxRows }, func(u *ui) *pointerTag { return &u.opts.maxRowsHit }},
		{"归属地APIKey", func(u *ui) *widget.Editor { return &u.opts.key }, func(u *ui) *pointerTag { return &u.opts.keyHit }},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			u, router, ops := newHarness()
			ed, hit := r.ed(u), r.hit(u)
			now := time.Now()
			layoutRow := func() {
				ops.Reset()
				gtx := layout.Context{
					Ops: ops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
					Now: now, Source: router.Source(),
					Constraints: layout.Exact(image.Pt(400, 60)),
				}
				u.optRow(gtx, r.name+"：", ed, hit)
				router.Frame(ops)
			}

			layoutRow()                 // 注册命中区
			clickAt(router, 370, 30, 0) // 输入框右侧空白（文本自然宽度之外）
			layoutRow()                 // 分发事件
			if !router.Source().Focused(ed) {
				t.Fatalf("点击选项输入框「%s」右侧空白未取得焦点", r.name)
			}
		})
	}
}

// TestConfigRoundTrip 选项落盘往返：写入 config.ini 后 loadConfig 能原样恢复
// 探测参数与 KEY（harness 的 cfgPath 为空，需显式指向临时目录）。
func TestConfigRoundTrip(t *testing.T) {
	u, _, _ := newHarness()
	u.cfgPath = filepath.Join(t.TempDir(), "config.ini")
	if err := writeConfig(u.cfgPath, map[string]string{
		"interval": "0.5",
		"size":     "64",
		"max_rows": "30",
		"resolve":  "1",
		"geo_key":  "sk_test_roundtrip",
	}); err != nil {
		t.Fatalf("writeConfig: %v", err)
	}
	u.loadConfig()
	c := u.engine.GetConfig()
	if c.IntervalMS != 500 || c.Size != 64 || c.MaxRows != 30 || !c.Resolve {
		t.Fatalf("加载后的引擎配置不符：IntervalMS=%d Size=%d MaxRows=%d Resolve=%v",
			c.IntervalMS, c.Size, c.MaxRows, c.Resolve)
	}
	if u.geoKey != "sk_test_roundtrip" {
		t.Fatalf("geoKey = %q，期望 sk_test_roundtrip", u.geoKey)
	}
}

// TestConfigSaveLoadRoundTrip 经真实写路径的往返：saveConfig 落盘后 loadConfig
// 必须原样恢复。曾经 interval 以固定 1 位小数序列化，0.15s 落盘成 0.1 被有损
// 截断，重启后用户设置被静默改写——本测试钉死该坑（TestConfigRoundTrip 直写
// 文件、绕过 saveConfig，覆盖不到写侧格式）。
func TestConfigSaveLoadRoundTrip(t *testing.T) {
	u, _, _ := newHarness()
	u.cfgPath = filepath.Join(t.TempDir(), "config.ini")
	u.geoKey = "sk_test_roundtrip"
	want := Config{IntervalMS: 150, Size: 65, MaxRows: 30, Resolve: false}
	if err := u.saveConfig(want); err != nil {
		t.Fatalf("saveConfig: %v", err)
	}
	u.loadConfig()
	if got := u.engine.GetConfig(); got != want {
		t.Fatalf("经落盘往返后配置不符：got %+v，want %+v", got, want)
	}
	if u.geoKey != "sk_test_roundtrip" {
		t.Fatalf("geoKey = %q，期望 sk_test_roundtrip", u.geoKey)
	}
}

// TestConfigBadValuesFallback 配置里缺键、越界值、注释行与 section 头都按无效
// 处理，全部维持默认值。
func TestConfigBadValuesFallback(t *testing.T) {
	u, _, _ := newHarness()
	u.cfgPath = filepath.Join(t.TempDir(), "config.ini")
	if err := os.WriteFile(u.cfgPath, []byte(
		"# 注释\n\ninterval = 99\nsize = abc\n[sec]\nmax_rows = -1\n; 注释\nresolve = maybe\n"), 0o644); err != nil {
		t.Fatalf("写配置: %v", err)
	}
	u.loadConfig()
	if got := u.engine.GetConfig(); got != DefaultConfig() {
		t.Fatalf("非法配置未回退默认值： %+v", got)
	}
	if u.geoKey != "" {
		t.Fatalf("geoKey = %q，期望空", u.geoKey)
	}
}

// TestOptionEditorBackspaceAfterFocus 预置旧值的选项输入框，点击聚焦后退格必须
// 能删到旧值。
//
// SetText 会把光标钉在文本开头（widget/editor.go:886 显式 SetCaret(0, 0)），而
// 「按下即聚焦」层只聚焦不定位光标 —— 光标留在 0 时打字插在最前、退格删不到
// 旧值。openOptions 的修法是回填后把光标移到末尾；本用例模拟该行为并固定住。
func TestOptionEditorBackspaceAfterFocus(t *testing.T) {
	u, router, ops := newHarness()
	ed := &u.opts.iv
	ed.SetText("1.0")
	ed.SetCaret(ed.Len(), ed.Len()) // openOptions 的修法
	now := time.Now()

	layoutRow := func() {
		ops.Reset()
		gtx := layout.Context{
			Ops: ops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Now: now, Source: router.Source(),
			Constraints: layout.Exact(image.Pt(400, 60)),
		}
		u.optRow(gtx, "间隔（秒）：", ed, &u.opts.ivHit)
		router.Frame(ops)
	}

	layoutRow()                 // 注册命中区
	clickAt(router, 370, 30, 0) // 点击输入框右侧空白 → 聚焦
	layoutRow()                 // 分发按下事件、执行 FocusCmd
	if !router.Source().Focused(ed) {
		t.Fatal("点击输入框空白处未取得焦点")
	}

	router.Queue(key.Event{Name: key.NameDeleteBackward, State: key.Press})
	layoutRow()
	if got := ed.Text(); got != "1." {
		t.Fatalf("聚焦后退格应删掉末尾的 0，文本 = %q，期望 %q", got, "1.")
	}
}

// TestLicenseDialogFooterOpenClose 页脚协议标注点击弹出许可证对话框，「关闭」可关。
//
// 点击坐标不写死：页脚标注横坐标按本帧文案用 textWidth 实测推算，关闭按钮坐标由
// licenseCard 的几何常量（460dp 宽水平居中 / 页脚条内边距 / ctrlH）推出。
func TestLicenseDialogFooterOpenClose(t *testing.T) {
	u, router, ops := newHarness()
	now := time.Now()

	// 度量用 gtx：不进输入路由，只量文字尺寸
	var mops op.Ops
	mgtx := layout.Context{Ops: &mops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	normal := font.Font{Weight: font.Normal}
	prefix := fmt.Sprintf("探测间隔 %d ms · Ping 大小 %d 字节 · 作者：",
		u.snap.cfg.IntervalMS, u.snap.cfg.Size) + "abluns · " + appVersion + " · "

	renderFrame(u, router, ops, now) // 首帧注册页脚命中区
	clickAt(router,
		4+u.textWidth(mgtx, prefix, 11, normal)+u.textWidth(mgtx, licenseNotice, 11, normal)/2,
		winH-17, time.Second)

	now = now.Add(time.Millisecond)
	renderFrame(u, router, ops, now) // 分发点击 → 打开对话框并注册卡片命中区
	if !u.lic.open {
		t.Fatal("点击页脚协议标注未弹出许可证对话框")
	}

	// 关闭按钮：卡片 460dp 水平居中、贴页脚条右内边距 18dp；垂直方向卡片居中，
	// 按钮中心距卡片底缘 13dp + 半个 ctrlH。卡片限高 min(476dp, 视口-32dp)：
	// 默认 560dp 高时取 476dp（正文 Flexed 分到 340dp，与旧布局一致）。
	cardH := min(476, winH-32)
	btnW := u.textWidth(mgtx, "关闭", 13, font.Font{Weight: font.Medium}) + 2*14
	clickAt(router,
		(winW-460)/2+460-18-btnW/2,
		(winH-cardH)/2+cardH-13-ctrlH/2,
		2*time.Second)

	now = now.Add(time.Millisecond)
	renderFrame(u, router, ops, now)
	if u.lic.open {
		t.Fatal("点击「关闭」未关闭许可证对话框")
	}
}

// TestLicenseDialogFitsMinWindow 最小窗口 560×380 下许可证对话框的页脚必须留在
// 视口内：卡片按自然高度 476dp 居中时上下各被裁 48dp，「关闭」会落到窗口外。
// 现在的实现把卡高限到 min(476dp, 视口高-32dp)，正文 Flexed 让出空间。
func TestLicenseDialogFitsMinWindow(t *testing.T) {
	u, router, ops := newHarness()
	u.openLicense()
	now := time.Now()
	size := image.Pt(560, 380)
	renderFrameAt(u, router, ops, now, size) // 注册卡片与按钮命中区

	var mops op.Ops
	mgtx := layout.Context{Ops: &mops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	cardH := min(476, size.Y-32)
	btnW := u.textWidth(mgtx, "关闭", 13, font.Font{Weight: font.Medium}) + 2*14
	clickAt(router,
		(size.X-460)/2+460-18-btnW/2,
		(size.Y-cardH)/2+cardH-13-ctrlH/2,
		time.Second)

	renderFrameAt(u, router, ops, now.Add(time.Millisecond), size)
	if u.lic.open {
		t.Fatal("最小窗口下点击「关闭」未关闭许可证对话框（页脚可能被裁到视口外）")
	}
}

// TestEscapeClosesDialogs 遮罩是「点不关」的，Esc 是兜底出口（极端尺寸下页脚
// 按钮仍可能被挤出视口）。两个对话框都要能被 Esc 关闭。
func TestEscapeClosesDialogs(t *testing.T) {
	u, router, ops := newHarness()
	now := time.Now()

	for _, tc := range []struct {
		name string
		open func()
		is   func() bool
	}{
		{"选项", u.openOptions, func() bool { return u.opts.open }},
		{"许可证", u.openLicense, func() bool { return u.lic.open }},
	} {
		tc.open()
		renderFrame(u, router, ops, now) // 注册 key.Filter
		if !tc.is() {
			t.Fatalf("%s对话框未打开", tc.name)
		}
		router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
		now = now.Add(time.Millisecond)
		renderFrame(u, router, ops, now)
		if tc.is() {
			t.Fatalf("Esc 未关闭%s对话框", tc.name)
		}
	}
}

// TestStatusPillStaysSingleLine 窄窗下状态胶囊只允许一行并省略，不能折成多行
// 把标题栏撑高、压住表格。
func TestStatusPillStaysSingleLine(t *testing.T) {
	u, _, _ := newHarness()
	u.snap = snapshot{
		running: true,
		target:  "a-very-long-target-hostname.example.com",
		dest:    "203.0.113.42",
		probes:  123456,
	}
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(320, 48)),
	}
	d := u.statusPill(gtx)
	if d.Size.Y > 48 {
		t.Fatalf("状态胶囊高 %ddp，超出标题栏 48dp（文字被折行）", d.Size.Y)
	}
	if d.Size.X > 320 {
		t.Fatalf("状态胶囊宽 %ddp，超出给定约束 320dp", d.Size.X)
	}
}
