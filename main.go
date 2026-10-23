//go:build windows

// WinMTR-Go 主程序：Gio（gioui.org）纯 Go 自绘界面。渲染与窗口层无浏览器内核、
// 无 CGo，Win32 交互见 native.go；探测引擎直接复用 trace.go。
package main

import (
	_ "embed"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/io/clipboard"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

const (
	appTitle   = "WinMTR-Go"
	appVersion = "v0.1.6"
	// authorURL 页脚作者外链，点击后交给系统默认浏览器打开
	authorURL = "https://www.aimole.cn"
	// toastDur toast 驻留时长
	toastDur = 1800 * time.Millisecond
	// techStack 页脚右侧的开发技术栈标注
	techStack = "采用 Go + Gio 开发"
	// licenseNotice 页脚协议标注，完整文本见仓库根目录 LICENSE
	licenseNotice = "MIT + Commons Clause"
	// 窗口默认尺寸（dp）
	winW, winH = 780, 560
)

// licenseText 仓库根目录 LICENSE 的全文，构建时嵌入单文件二进制，供页脚点击
// 协议标注后的许可证对话框展示（exe 分发不带源码目录，运行时读不到该文件）。
// string 型按官方文档以空白导入 embed（实测本工具链下具名导入报「未使用」）
//
//go:embed LICENSE
var licenseText string

// snapshot 渲染所需的引擎快照
type snapshot struct {
	running bool
	target  string
	dest    string
	probes  int
	rows    []Row
	cfg     Config
}

// same 报告两份快照的渲染内容是否完全一致。一致时无需把这帧送进 UI、也无需请求
// 重绘：停止后数据不再变化，400ms 轮询若照旧 Invalidate，空闲窗口也会一直重绘。
func (s snapshot) same(o snapshot) bool {
	return s.running == o.running && s.target == o.target && s.dest == o.dest &&
		s.probes == o.probes && s.cfg == o.cfg && slices.Equal(s.rows, o.rows)
}

// options 选项对话框状态
type options struct {
	open    bool
	scrim   widget.Clickable
	ok      widget.Clickable
	cancel  widget.Clickable
	resolve widget.Bool
	iv      widget.Editor // 间隔（秒）
	size    widget.Editor // Ping 大小（字节）
	maxRows widget.Editor // 列表中的最大主机数
	key     widget.Editor // 归属地 API Key（aimole /api/v1/ip）
	// 各输入行的「按下即聚焦」层标签（见 ui.optHitLayer）。标签以地址区分，
	// 必须每行一个，不能共用。
	ivHit, sizeHit, maxRowsHit, keyHit pointerTag
}

// licenseDlg 许可证对话框：页脚点击协议标注弹出，展示嵌入的 LICENSE 全文
type licenseDlg struct {
	open  bool
	scrim widget.Clickable
	close widget.Clickable
	list  widget.List // 全文超出卡高时竖向滚动（material.List 会给可见滚动条）
}

// pointerTag 自定义指针事件标签。
//
// 不能写成 struct{}：Go 允许同一结构体里的两个零尺寸字段共用地址（实测
// &u.hostHit == &u.focusTag 为 true），而 Gio 以标签地址区分指针处理器
// （io/input/router.go:775 的 handlers map 以 event.Tag 为键），两者会被当成
// 同一个标签 —— 先布局的一方把按下事件取走，另一方便永远收不到。
// 留一个字节把地址撑开，保证每个标签互不相同。
type pointerTag struct{ _ byte }

// colDrag 列宽拖拽的进行态（一次按下到抬起算一次拖拽）
type colDrag struct {
	on  bool
	col int // 正在拖动的列索引
	x0  int // 按下时的指针横坐标（表格内容坐标，像素）
	w0  int // 按下时该列的实际渲染宽度（像素，见 colHandle）
}

// ui 界面状态与控件集合
type ui struct {
	w       *app.Window
	th      *material.Theme
	engine  *Engine
	logoSrc image.Image // 标题栏 LOGO 的原始位图（icon.ico 最大条目），供按 DPI 重采样
	logo    image.Image // 当前 DPI 下重采样后的显示位图（见 logoView）

	host                                               widget.Editor
	hostHit                                            pointerTag // 输入框铺满的「按下即聚焦」层的事件标签
	focusTag                                           pointerTag // 全窗失焦兜底的指针事件标签
	btnLink                                            widget.Clickable
	btnLicense                                         widget.Clickable
	btnStart, btnOptions, btnCopy, btnExport, btnReset widget.Clickable
	btnMin, btnMax, btnClose                           widget.Clickable
	hover                                              [maxHops]widget.Clickable // 数据行 hover 底色
	hostHover                                          [maxHops]widget.Clickable // 主机名单元格悬停（每行独立，见 hostCell）
	geoHover                                           [maxHops]widget.Clickable // 归属地单元格悬停（每行独立，同 hostCell）
	list                                               widget.List
	hlist                                              layout.List      // 表格横向滚动（零值即 Axis: Horizontal）
	hbar                                               widget.Scrollbar // 横向滚动条状态（竖条复用 list 内嵌的那个）
	// colW 用户拖拽表头后各列的宽度（dp）；0 表示该列尚未被拖动过、取默认值 colWDef[i]。
	// colPx 是本帧实际渲染的宽度（像素），由 colWidths 在 tableCard 里算好，表头与数据
	// 行共用同一份，两行才严格对齐。
	colW  [10]int
	colPx [10]int
	// colTags 表头各列右缘拖拽命中带的指针标签（每列一个，见 colHandle）
	colTags [10]pointerTag
	// colHot 鼠标当前悬停的列边界（用于画 1px 竖线）；colDrag 是拖拽进行态
	colHot  [10]bool
	colDrag colDrag

	opts      options
	lic       licenseDlg
	geoKey    string   // 归属地接口 KEY（选项对话框配置，随选项落盘 config.ini）
	geo       geoCache // IP → 归属地文本缓存
	cfgPath   string   // 配置文件路径（%AppData%\winmtr-go\config.ini）；空 = 不读写盘（离屏测试环境）
	hwnd      uintptr
	maximized bool
	focused   bool // 窗口是否有焦点；失焦时停止状态圆点的呼吸动画，避免后台空转重绘

	toast     string
	toastTill time.Time
	toastCh   chan string
	tipTag    pointerTag  // 悬停提示的鼠标位置旁听层标签（只旁听 Move/Enter/Leave）
	tipText   string      // 非空表示本帧要在鼠标旁显示的主机名全称
	mouse     image.Point // 最近一次鼠标位置（px，窗口客户坐标）

	snap   snapshot
	snapCh chan snapshot
}

// newUI 构造界面状态与全部控件。窗口版、离屏快照与测试 harness 共用这一份，
// 避免三处结构体字面量各自漂移（窗口相关的 w/cfgPath/geo.inv 由调用方补齐）。
func newUI() *ui {
	u := &ui{
		th:      newTheme(),
		engine:  NewEngine(),
		focused: true,
		list:    widget.List{Axis: layout.Vertical},
		lic:     licenseDlg{list: widget.List{List: layout.List{Axis: layout.Vertical}}},
		toastCh: make(chan string, 1),
		snapCh:  make(chan snapshot, 1),
	}
	u.initEditors()
	return u
}

func main() {
	// 离屏渲染界面快照：WinMTR-Go.exe --shot <目录>
	if len(os.Args) > 1 && os.Args[1] == "--shot" {
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "用法: WinMTR-Go.exe --shot <输出目录>")
			os.Exit(2)
		}
		if err := runShots(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	go func() {
		w := new(app.Window)
		w.Option(
			app.Title(appTitle),
			app.Size(winW, winH),
			// 最小尺寸锁在默认窗口大小：可以继续放大，但不能缩到打开时的尺寸以下，
			// 避免表格、页脚和选项对话框被压坏。MinSize 与 Size 同为 dp，随 DPI 缩放。
			app.MinSize(winW, winH),
			// 无边框：客户区铺满整个窗口；拖动/双击最大化/边缘缩放由系统按
			// system.ActionInputOp(ActionMove) 声明的区域处理，标题栏自绘
			app.Decorated(false),
		)
		// 窗口居中：Gio 在 Windows 上以 CW_USEDEFAULT 创建窗口（app/os_windows.go:195），
		// 落点由系统级联决定 —— 实测 (182,182)，远不在屏幕中央。ActionCenter 会按所在
		// 显示器的工作区重新摆正（app/os_windows.go:1043-1056）。此处 driver 尚未建立，
		// Perform 会把动作排进 initialActions，窗口创建完成后立即生效。
		w.Perform(system.ActionCenter)
		if err := run(w); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main()
}

// run 驱动窗口事件循环：即时模式每帧重建组件树，400ms 拉取一次引擎快照
func run(w *app.Window) error {
	u := newUI()
	u.w = w
	// 只解码原始位图，缩放交给 logoView 按当前 DPI 需要的物理边长做（见该函数注释）
	u.logoSrc = loadAppIcon(iconICO)
	u.cfgPath, _ = configPath() // 解析失败则不读写盘，选项维持默认
	u.loadConfig()
	u.geo.inv = w.Invalidate // 归属地查询完成后请求重绘

	// 便捷参数：WinMTR-Go.exe 223.5.5.5 启动即自动开始探测。
	// 以 '-' 开头的参数是开关而不是目标主机，避免把未知开关当域名去解析。
	if len(os.Args) > 1 && os.Args[1] != "" && !strings.HasPrefix(os.Args[1], "-") {
		u.host.SetText(os.Args[1])
		u.toggle()
	}

	go func() {
		t := time.NewTicker(400 * time.Millisecond)
		defer t.Stop()
		var last snapshot
		first := true
		for range t.C {
			s := u.captureSnapshot()
			// 停止后统计不再变化：快照与上次一致就不必再送 UI、更不必请求重绘。
			// 否则空闲窗口每 400ms 也会整窗重绘一次；运行中数据每轮都在变，照常刷新。
			if !first && s.same(last) {
				continue
			}
			select {
			case u.snapCh <- s:
				last, first = s, false
				w.Invalidate()
			default:
				// 通道满：本次不更新 last，下个 tick 会带着更新后的数据重试。
			}
		}
	}()

	var ops op.Ops
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			// 异步停机（与 toggle 一致）：统计数据纯内存、进程随即退出，
			// 同步等待最多卡关窗 3 秒却买不到任何正确性
			go u.engine.Stop()
			return e.Err
		case app.ConfigEvent:
			wasFocused := u.focused
			u.maximized = e.Config.Mode == app.Maximized
			u.focused = e.Config.Focused
			// 重新获得焦点时把呼吸动画接上（statusDot 只在有焦点时持续请求重绘）。
			if u.focused && !wasFocused && u.snap.running {
				w.Invalidate()
			}
		case app.Win32ViewEvent:
			u.attachWindow(uintptr(e.HWND))
		case app.FrameEvent:
			u.pump()
			gtx := app.NewContext(&ops, e)
			u.layout(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

// initEditors 初始化输入控件：单行、数字过滤、回车提交
func (u *ui) initEditors() {
	u.host.SingleLine = true
	u.host.Submit = true
	u.opts.iv.SingleLine, u.opts.iv.Filter = true, "0123456789."
	u.opts.size.SingleLine, u.opts.size.Filter = true, "0123456789"
	u.opts.maxRows.SingleLine, u.opts.maxRows.Filter = true, "0123456789"
	u.opts.key.SingleLine = true // KEY 为 40 位字符，不做字符过滤
}

// captureSnapshot 从引擎取一份完整状态。引擎内部有锁，可在任意 goroutine 调用。
// 窗口版的 400ms 轮询与离屏快照（pullSnapshot）共用，避免字段增删时两处漂移。
func (u *ui) captureSnapshot() snapshot {
	target, dest, probes := u.engine.Status()
	return snapshot{
		running: u.engine.Running(),
		target:  target,
		dest:    dest,
		probes:  probes,
		rows:    u.engine.Snapshot(),
		cfg:     u.engine.GetConfig(),
	}
}

// pump 取走最新快照与待显示的 toast（每帧至多一次）
func (u *ui) pump() {
	select {
	case s := <-u.snapCh:
		u.snap = s
		u.geoRefresh(s.rows) // 快照里新出现的 IP 触发一次归属地查询（UI goroutine，geoKey 因此无需同步）
	default:
	}
	select {
	case m := <-u.toastCh:
		u.toast, u.toastTill = m, time.Now().Add(toastDur)
		go func() {
			time.Sleep(toastDur)
			u.invalidate() // 到期重绘一次以抹掉 toast
		}()
	default:
	}
}

// invalidate 请求下一帧重绘。离屏测试没有真实窗口（w == nil）时忽略。
func (u *ui) invalidate() {
	if u.w != nil {
		u.w.Invalidate()
	}
}

// showToast 弹出提示（线程安全：非 UI goroutine 亦可用）
func (u *ui) showToast(msg string) {
	select {
	case u.toastCh <- msg:
	default:
	}
	u.invalidate()
}

// geoRefresh 比对快照里出现的 IP，触发归属地查询。只在 pump（UI goroutine）里
// 调用——geoKey 与缓存查询入口因此单 goroutine 访问，无需同步；真正的网络请求
// 由 ensure 内部再开 goroutine。缓存命中或未配 KEY 时是零开销空操作；渲染层
// （geoCell）只读缓存、不触发请求。
func (u *ui) geoRefresh(rows []Row) {
	for _, r := range rows {
		if r.IP != "" {
			u.geo.ensure(r.IP, u.geoKey)
		}
	}
}

// toggle 开始/停止探测。
//
// 启动时的域名解析、停止时等待 worker 退出都可能耗上秒级，不能放在渲染
// goroutine 上：前者在 DNS 慢时会让窗口「未响应」，后者要等当前探测包超时
// （Stop 最长 3 秒）。两者都丢到后台，结果用 toast 回报；界面状态由 400ms
// 快照自然跟上。
func (u *ui) toggle() {
	if u.engine.Running() {
		go u.engine.Stop()
		return
	}
	target := strings.TrimSpace(u.host.Text())
	if target == "" {
		u.showToast("请输入目标主机")
		return
	}
	needKey := u.geoKey == "" // 在 UI goroutine 上读，避免与 applyOptions 竞争
	go func() {
		if err := u.engine.Start(target); err != nil {
			u.showToast(err.Error())
			return
		}
		if needKey {
			u.showToast("请配置归属地 API Key")
		}
	}()
}

// tsv 生成复制/导出共用的 TSV 文本。列序与界面表格一致，主机名后为归属地。
func (u *ui) tsv() string {
	var b strings.Builder
	b.WriteString("主机名\t归属地\t丢包率\t发送\t接收\t最佳\t平均\t最差\t最近\r\n")
	for _, r := range u.snap.rows {
		host := hostFull(r)
		loss := strconv.FormatFloat(r.Loss, 'f', 2, 64) + "%"
		fmt.Fprintf(&b, "%s\t%s\t%s\t%d\t%d\t%s\t%s\t%s\t%s\r\n",
			host, u.geo.text(r.IP), loss, r.Sent, r.Recv, r.Best, r.Avg, r.Worst, r.Last)
	}
	return b.String()
}

// copyTSV 复制统计到系统剪贴板
func (u *ui) copyTSV(gtx layout.Context) {
	if len(u.snap.rows) == 0 {
		u.showToast("暂无数据")
		return
	}
	gtx.Execute(clipboard.WriteCmd{Type: "text/plain", Data: io.NopCloser(strings.NewReader(u.tsv()))})
	u.showToast("已复制到剪贴板")
}

// export 另存为 .txt（系统保存对话框在独立 goroutine 中弹出，避免阻塞渲染）
func (u *ui) export() {
	if len(u.snap.rows) == 0 {
		u.showToast("暂无数据")
		return
	}
	name := "mtr_" + safeFileName(u.snap.target) + ".txt"
	if u.snap.target == "" {
		name = "mtr_export.txt"
	}
	data, hwnd := u.tsv(), u.hwnd
	go func() {
		path, ok := saveFileDialog(hwnd, name)
		if !ok {
			return // 用户取消：静默返回
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			u.showToast("导出失败：" + err.Error())
			return
		}
		u.showToast("已导出到 " + filepath.Base(path))
	}()
}

// safeFileName 去掉 Windows 文件名非法字符。导出默认名由用户输入拼成，
// 兜底的 target 可能带着 ':'、'/' 之类（如未按 URL 解析成功的原始输入）。
func safeFileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, s)
	return strings.TrimRight(s, " .")
}

// openOptions 打开选项对话框，回填当前配置
func (u *ui) openOptions() {
	c := u.engine.GetConfig()
	// 与 saveConfig 同用最短往返表示，回显与落盘一致（150ms 显示 0.15 而非 0.1）
	u.opts.iv.SetText(strconv.FormatFloat(float64(c.IntervalMS)/1000, 'f', -1, 64))
	u.opts.size.SetText(strconv.Itoa(c.Size))
	u.opts.maxRows.SetText(strconv.Itoa(c.MaxRows))
	u.opts.resolve.Value = c.Resolve
	u.opts.key.SetText(u.geoKey)
	// SetText 会把光标钉在文本开头（widget/editor.go:886 显式 SetCaret(0, 0)），
	// 且「按下即聚焦」层只聚焦不定位光标 —— 不重置的话，聚焦后打字插在最前、
	// 退格前面无字符可删，旧值既改不了也删不掉。移到末尾即「点开就能续写/退格」。
	for _, ed := range [...]*widget.Editor{&u.opts.iv, &u.opts.size, &u.opts.maxRows, &u.opts.key} {
		ed.SetCaret(ed.Len(), ed.Len())
	}
	u.opts.open = true
}

// openLicense 打开许可证对话框，从协议全文开头显示
func (u *ui) openLicense() {
	u.lic.list.Position.First, u.lic.list.Position.Offset = 0, 0
	u.lic.open = true
}

// applyOptions 校验并保存选项（范围与选项对话框的提示一致）
func (u *ui) applyOptions() {
	iv, err := strconv.ParseFloat(strings.TrimSpace(u.opts.iv.Text()), 64)
	if err != nil || iv < minIntervalSec || iv > maxIntervalSec {
		u.showToast(fmt.Sprintf("间隔需在 %g ~ %g 秒之间", minIntervalSec, maxIntervalSec))
		return
	}
	size, err := strconv.Atoi(strings.TrimSpace(u.opts.size.Text()))
	if err != nil || size < minSize || size > maxSize {
		u.showToast(fmt.Sprintf("Ping大小需在 %d ~ %d 字节之间", minSize, maxSize))
		return
	}
	maxRows, err := strconv.Atoi(strings.TrimSpace(u.opts.maxRows.Text()))
	if err != nil || maxRows < 1 || maxRows > maxHops {
		u.showToast(fmt.Sprintf("最大主机数需在 1 ~ %d 之间", maxHops))
		return
	}
	c := u.engine.GetConfig()
	c.IntervalMS = int(math.Round(iv * 1000))
	c.Size = size
	c.MaxRows = maxRows
	c.Resolve = u.opts.resolve.Value
	u.engine.SetConfig(c)
	// KEY 变更后清空归属地缓存，已有 IP 按新 KEY 重新查询
	if key := strings.TrimSpace(u.opts.key.Text()); key != u.geoKey {
		u.geoKey = key
		u.geo.reset()
	}
	u.opts.open = false
	if err := u.saveConfig(c); err != nil {
		u.showToast("选项已保存，但写入配置失败：" + err.Error())
		return
	}
	u.showToast("选项已保存")
}

// perform 转交窗口动作给系统（最小化/最大化切换/关闭）
func (u *ui) perform(act system.Action) {
	if act == system.ActionMaximize && u.maximized {
		act = system.ActionUnmaximize
	}
	u.w.Perform(act)
}

// newTheme 构建主题：加载系统微软雅黑（中文，常规+粗体）与 Consolas（数字），失败时回退内置字体
func newTheme() *material.Theme {
	th := material.NewTheme()
	// 字体目录取 %WINDIR%，不写死 C:\Windows —— 系统装在别的盘时会静默读失败，
	// 而回退到内置 gofont 没有中文字形，界面会整片变成豆腐块。
	fontDir := filepath.Join(os.Getenv("WINDIR"), "Fonts")
	var fonts []font.FontFace
	for _, f := range []struct{ path, name string }{
		{filepath.Join(fontDir, "msyh.ttc"), "Microsoft YaHei"},
		{filepath.Join(fontDir, "msyhbd.ttc"), "Microsoft YaHei"},
		{filepath.Join(fontDir, "consola.ttf"), "Consolas"},
		{filepath.Join(fontDir, "consolab.ttf"), "Consolas"},
	} {
		fonts = append(fonts, loadFaces(f.path, f.name)...)
	}
	if len(fonts) > 0 {
		th.Shaper = text.NewShaper(text.WithCollection(fonts))
		th.Face = fonts[0].Font.Typeface
	}
	th.TextSize = unit.Sp(13)
	return th
}

// loadFaces 读取字体文件并展开为字体面（.ttc 集合按面展开），读取或解析失败返回 nil。
// 只保留请求的字体名：msyh*.ttc 里还带一份 "Microsoft YaHei UI"，界面从未使用，
// 留在 Shaper 的字体集合里只会白占内存。
func loadFaces(path, typeface string) []font.FontFace {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	if ff, err := opentype.ParseCollection(b); err == nil && len(ff) > 0 {
		out := make([]font.FontFace, 0, len(ff))
		for _, f := range ff {
			if f.Font.Typeface == font.Typeface(typeface) {
				out = append(out, f)
			}
		}
		if len(out) > 0 {
			return out
		}
		return ff // 字体元数据与预期不符时保留全部，避免界面退化成豆腐块
	}
	f, err := opentype.Parse(b)
	if err != nil {
		return nil
	}
	return []font.FontFace{{Font: font.Font{Typeface: font.Typeface(typeface)}, Face: f}}
}
