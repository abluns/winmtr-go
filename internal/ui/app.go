//go:build windows

// 界面状态与动作：快照泵、开始/停止、复制/导出、选项与配置落盘。
// 界面状态放在信号里，后台任务的结果经 win.Update 回主线程写入信号。
package ui

import (
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/abluns/winmtr-go/internal/config"
	"github.com/abluns/winmtr-go/internal/engine"
	"github.com/abluns/winmtr-go/internal/geo"
	"github.com/abluns/winmtr-go/internal/params"
	"github.com/abluns/winmtr-go/internal/update"
)

// snapshot 渲染所需的引擎快照
type snapshot struct {
	running bool
	target  string
	dest    string
	probes  int
	rows    []engine.Row
	cfg     engine.Config
}

// same 报告两份快照的渲染内容是否完全一致。一致时无需把新值写进信号：停止后
// 数据不再变化，400ms 轮询若照旧更新，空闲窗口也会一直重绘。
func (s snapshot) same(o snapshot) bool {
	return s.running == o.running && s.target == o.target && s.dest == o.dest &&
		s.probes == o.probes && s.cfg == o.cfg && slices.Equal(s.rows, o.rows)
}

// App 界面状态。控件绑定到信号；窗口外（--shot 与测试）win 为 nil。
type App struct {
	win *mygo.Window
	ctx *ui.Context
	log *log.Logger
	// version 当前版本号，由 main 从 mygo.App.Version() 注入；空 = 开发构建
	version string
	eng     *engine.Engine
	geo     geo.Cache

	// cfgPath 配置文件路径；空 = 不读写盘（离屏与测试环境）
	cfgPath string
	geoKey  string // 归属地接口 KEY（选项对话框配置，随选项落盘 config.toml）

	// updateSource 是检查更新使用的来源（选项对话框配置，随选项落盘 config.toml）。
	updateSource update.Source
	// updateMirror 是更新用的单个 CDN 加速地址（config.toml 的 update_mirror）；
	// 没有这一项或无效时用 params.DefaultMirror。
	updateMirror string
	// updates 查询发行版与下载更新文件的客户端，按 updateMirror 走镜像回退。
	updates *update.Client

	Logo *ui.Bitmap // 标题栏 LOGO 位图，由 main 注入；nil 时界面退化为纯文字

	// 自动更新状态。网络结果与下载进度经 win.Update 回主线程后才写这里。
	installedRelease   string // 最近一次成功安装的 tag（config.toml）
	installedReleaseAt string // 该 tag 的发布时间（RFC3339）
	uState             *ui.Signal[update.State]
	updateLastCheck    time.Time // 上次发起检查的时刻；30 秒冷却防频繁请求触发接口限流
	updateCheckGen     int
	updateCheckCancel  context.CancelFunc
	updateDlgOpen      *ui.Signal[bool]
	updateAskOpen      *ui.Signal[bool]
	updateCancel       context.CancelFunc

	target *ui.Signal[string] // 目标输入框绑定

	// 查询历史：histPath 为空（目录解析失败或离屏测试）时不读写盘。
	// hist 最新在前，最多 params.MaxQueryHistory 条；histOpen 是下拉展开
	// 状态，histIdx 是上下键/悬停高亮的历史项下标，-1 表示无高亮。
	histPath string
	hist     *ui.Signal[[]string]
	histOpen *ui.Signal[bool]
	histIdx  *ui.Signal[int]

	snap   *ui.Signal[snapshot]
	geoRev *ui.Signal[int] // 归属地缓存更新计数，驱动单元格重新读取缓存文本

	optsOpen        *ui.Signal[bool]
	optIV           *ui.Signal[string]  // 间隔（秒），DecimalInput 绑定
	optSize         *ui.Signal[float64] // Ping 大小（字节），NumberInput 绑定
	optMaxRows      *ui.Signal[float64] // 列表中的最大主机数，NumberInput 绑定
	optKey          *ui.Signal[string]  // 归属地 API Key
	optResolve      *ui.Signal[bool]    // 解析名称
	optUpdateSource *ui.Signal[int]     // 更新源分段控件的选中索引，保存时换算成 update.Source
	optMirror       *ui.Signal[string]  // CDN 加速地址输入框，保存时解析
}

// NewApp 构造界面状态：探测引擎与配置加载。logger 与 version 可为空
// （离屏与测试环境）。
func NewApp(logger *log.Logger, version string) *App {
	a := &App{
		log:             logger,
		version:         version,
		eng:             engine.NewEngine(),
		updateMirror:    params.DefaultMirror,
		target:          ui.NewSignal(""),
		histOpen:        ui.NewSignal(false),
		histIdx:         ui.NewSignal(-1),
		snap:            ui.NewSignalFunc(snapshot{}, nil),
		geoRev:          ui.NewSignal(0),
		uState:          ui.NewSignal(update.State{}),
		updateDlgOpen:   ui.NewSignal(false),
		updateAskOpen:   ui.NewSignal(false),
		optsOpen:        ui.NewSignal(false),
		optIV:           ui.NewSignal(""),
		optSize:         ui.NewSignal(float64(0)),
		optMaxRows:      ui.NewSignal(float64(0)),
		optKey:          ui.NewSignal(""),
		optResolve:      ui.NewSignal(false),
		optUpdateSource: ui.NewSignal(0),
		optMirror:       ui.NewSignal(""),
	}
	a.cfgPath, _ = config.Path() // 解析失败则不读写盘，选项维持默认
	a.histPath, _ = config.QueryListPath()
	a.hist = ui.NewSignalFunc(config.ReadQueryList(a.histPath, params.MaxQueryHistory), nil)
	a.loadConfig()
	a.uState.Set(update.State{Source: a.updateSource})
	a.updates = update.NewClient(a.updateMirror)
	return a
}

// Focus 唤起已有窗口：二次启动的实例经 OnSecondInstance 调到这里。
func (a *App) Focus() {
	if a.win == nil {
		return
	}
	a.win.Show()
	a.win.Focus()
}

// Attach 绑定窗口并启动 400ms 快照泵。窗口创建后立即调用；
// 归属地查询完成后递增 geoRev，经 win.Update 回主线程写信号。
func (a *App) Attach(win *mygo.Window) {
	a.win = win
	a.geo.SetNotify(func() {
		win.Update(func() {
			a.geoRev.Update(func(n int) int { return n + 1 })
		})
	})
	a.startPump()
}

// StartWith 预填目标并开始探测（启动参数与测试用）。
func (a *App) StartWith(target string) {
	a.target.Set(target)
	a.toggle()
}

// SetTarget 只预填目标，不开始探测（--shot 用）。
func (a *App) SetTarget(target string) { a.target.Set(target) }

// Refresh 取一次引擎状态到快照并触发归属地查询（--shot 与测试用；窗口版由
// 快照泵的 win.Update 内完成同一件事）。
func (a *App) Refresh() {
	a.snap.Set(a.captureSnapshot())
	a.geoRefresh(a.snap.Peek().rows)
}

// Engine 返回探测引擎（测试注入回包样本用）。
func (a *App) Engine() *engine.Engine { return a.eng }

// UpdateMirror 返回当前生效的 CDN 加速地址（测试用）。
func (a *App) UpdateMirror() string { return a.updateMirror }

// UpdateSource 返回当前更新源（测试与离屏快照用）。
func (a *App) UpdateSource() update.Source { return a.updateSource }

// StartSync 同步开始探测（--shot 与测试用；窗口版走 toggle 的异步路径）
func (a *App) StartSync(target string) error {
	a.target.Set(target)
	return a.eng.Start(target)
}

// StopEngine 停止探测并等待 worker 退出（--shot 收尾用）
func (a *App) StopEngine() { a.eng.Stop() }

// OpenOptions 打开选项对话框（--shot 与对话框入口共用）
func (a *App) OpenOptions() { a.openOptions() }

// startPump 每 400ms 拉一次引擎快照，变化时经 win.Update 送进界面。
func (a *App) startPump() {
	go func() {
		t := time.NewTicker(400 * time.Millisecond)
		defer t.Stop()
		var last snapshot
		first := true
		for range t.C {
			s := a.captureSnapshot()
			// 停止后统计不再变化：快照与上次一致就不必再写信号，否则空闲
			// 窗口每 400ms 也会重绘一次；运行中数据每轮都在变，照常刷新。
			if !first && s.same(last) {
				continue
			}
			first, last = false, s
			a.win.Update(func() {
				a.snap.Set(s)
				a.geoRefresh(s.rows)
			})
		}
	}()
}

// captureSnapshot 从引擎取一份完整状态。引擎内部有锁，可在任意 goroutine 调用。
func (a *App) captureSnapshot() snapshot {
	target, dest, probes := a.eng.Status()
	return snapshot{
		running: a.eng.Running(),
		target:  target,
		dest:    dest,
		probes:  probes,
		rows:    a.eng.Snapshot(),
		cfg:     a.eng.GetConfig(),
	}
}

// geoRefresh 对快照里出现的 IP 触发一次归属地查询。缓存的并发安全由 Cache
// 自己的锁保证；真正的网络请求由 Ensure 内部再开 goroutine。
func (a *App) geoRefresh(rows []engine.Row) {
	for _, r := range rows {
		if r.IP != "" {
			a.geo.Ensure(r.IP, a.geoKey)
		}
	}
}

// toggle 开始/停止探测。
//
// 启动时的域名解析、停止时等待 worker 退出都可能耗上秒级，不能放在界面
// 线程上：前者在 DNS 慢时会让窗口卡住，后者要等当前探测包超时（Stop 最长
// 3 秒）。两者都丢到后台，结果用 toast 回报；界面状态由 400ms 快照自然跟上。
func (a *App) toggle() {
	if a.eng.Running() {
		go func() {
			a.eng.Stop()
			// 停止后标题栏不再常驻状态文字，结束提示统一走原生 toast
			a.notify("已停止")
		}()
		return
	}
	target := strings.TrimSpace(a.target.Peek())
	if target == "" {
		a.show("请输入目标主机")
		return
	}
	needKey := a.geoKey == ""
	go func() {
		if err := a.eng.Start(target); err != nil {
			a.notify(err.Error())
			return
		}
		if needKey {
			a.notify("请配置归属地 API Key")
		}
		a.recordQuery(target)
	}()
}

// recordQuery 记录一次成功发起的查询：窗口模式下经 win.Update 回主线程
// 改状态并落盘；离屏与测试没有窗口，直接在当前 goroutine 处理。
func (a *App) recordQuery(target string) {
	if a.win != nil {
		a.win.Update(func() { a.addHistory(target) })
		return
	}
	a.addHistory(target)
}

// addHistory 目标去重后置顶，超出上限淘汰最旧，随后落盘（主线程调用）。
// 域名大小写不敏感，同一目标合并并保留最新写法。
func (a *App) addHistory(target string) {
	next := append([]string{target}, slices.DeleteFunc(slices.Clone(a.hist.Peek()), func(s string) bool {
		return strings.EqualFold(s, target)
	})...)
	if len(next) > params.MaxQueryHistory {
		next = next[:params.MaxQueryHistory]
	}
	a.hist.Set(next)
	a.closeHist()
	a.saveHistory()
}

// clearHistory 清空全部查询记录并落盘（主线程调用）。
func (a *App) clearHistory() {
	a.hist.Set(nil)
	a.closeHist()
	a.saveHistory()
}

// removeHistory 删除第 i 条历史并落盘（主线程调用）。键盘高亮跟随条目前移，
// 删掉的正是高亮项时清除高亮。
func (a *App) removeHistory(i int) {
	hist := a.hist.Peek()
	if i < 0 || i >= len(hist) {
		return
	}
	next := slices.Delete(slices.Clone(hist), i, i+1)
	a.hist.Set(next)
	idx := a.histIdx.Peek()
	switch {
	case idx == i, len(next) == 0:
		a.histIdx.Set(-1)
	case idx > i:
		a.histIdx.Set(idx - 1)
	}
	a.saveHistory()
}

// closeHist 收起下拉并清除高亮，避免残留的高亮项影响下一次回车提交。
func (a *App) closeHist() {
	a.histOpen.Set(false)
	a.histIdx.Set(-1)
}

// saveHistory 历史落盘；失败提示但不回滚内存态，下次保存再试。
func (a *App) saveHistory() {
	if a.histPath == "" {
		return
	}
	if err := config.WriteQueryList(a.histPath, a.hist.Peek()); err != nil {
		a.show("写入查询记录失败：" + err.Error())
	}
}

// submitTarget 回车提交：展开中的高亮历史项优先，否则按输入内容开始探测。
func (a *App) submitTarget() {
	hist := a.hist.Peek()
	idx := a.histIdx.Peek()
	if a.histOpen.Peek() && idx >= 0 && idx < len(hist) {
		a.target.Set(hist[idx])
	}
	a.closeHist()
	a.toggle()
}

// selectHistory 点击选中一条历史：填入目标输入框并收起下拉，不自动开始
// 探测——是否查询由用户点「开始」决定（主线程调用）。
func (a *App) selectHistory(i int) {
	hist := a.hist.Peek()
	if i < 0 || i >= len(hist) {
		return
	}
	a.target.Set(hist[i])
	a.closeHist()
}

// moveHistHighlight 上下键在历史项间移动高亮：向下停在末项，向上停在
// 首项；无高亮时向下到首项、向上到末项。没有历史时保持无高亮。
func (a *App) moveHistHighlight(down bool) {
	n := len(a.hist.Peek())
	idx := a.histIdx.Peek()
	switch {
	case n == 0:
		idx = -1
	case down:
		idx = min(idx+1, n-1)
	case idx < 0:
		idx = n - 1
	default:
		idx = max(idx-1, 0)
	}
	a.histIdx.Set(idx)
}

// History 返回当前查询历史（最新在前；测试与展示用）。
func (a *App) History() []string { return slices.Clone(a.hist.Peek()) }

// RecordQuery 记录一次查询目标（去重置顶、截断并落盘）。应用在探测成功
// 发起后自动调用；导出供离屏与测试使用。
func (a *App) RecordQuery(target string) { a.addHistory(target) }

// ClearQueryHistory 清空全部查询记录并落盘。
func (a *App) ClearQueryHistory() { a.clearHistory() }

// RemoveQueryHistory 删除第 i 条查询历史（0 = 最新一条）并落盘。
func (a *App) RemoveQueryHistory(i int) { a.removeHistory(i) }

// notify 后台 goroutine 弹 toast：经 win.Update 回传主线程改状态。
func (a *App) notify(msg string) {
	if a.win == nil {
		return
	}
	a.win.Update(func() { a.show(msg) })
}

// show 弹出 toast（主线程调用）。
func (a *App) show(msg string) {
	a.showToast("", msg, "", false)
}

// showToast 弹出带标题与说明的 toast（主线程调用）：isError 时用错误配色并
// 延长停留时间；id 非空时同 ID 重复调用原位更新文案并重新计时，不叠加多条。
func (a *App) showToast(id, title, desc string, isError bool) {
	if a.ctx == nil {
		return
	}
	t := ui.Toast{ID: id, Title: title, Description: desc, Timeout: 5 * time.Second}
	if isError {
		t.Type = "error"
		t.Timeout = 7 * time.Second
	}
	a.ctx.AddToast(t)
}

// tsv 生成复制/导出共用的 TSV 文本。列序与界面表格一致，主机名后为归属地。
func (a *App) tsv() string {
	var b strings.Builder
	b.WriteString("主机名\t归属地\t丢包率\t发送\t接收\t最佳\t平均\t最差\t最近\r\n")
	for _, r := range a.snap.Peek().rows {
		host := hostFull(r)
		loss := strconv.FormatFloat(r.Loss, 'f', 2, 64) + "%"
		fmt.Fprintf(&b, "%s\t%s\t%s\t%d\t%d\t%s\t%s\t%s\t%s\r\n",
			host, a.geo.Text(r.IP), loss, r.Sent, r.Recv, r.Best, r.Avg, r.Worst, r.Last)
	}
	return b.String()
}

// copyTSV 复制统计到系统剪贴板
func (a *App) copyTSV() {
	if len(a.snap.Peek().rows) == 0 {
		a.show("暂无数据")
		return
	}
	if a.ctx != nil {
		a.ctx.Clipboard().SetText(a.tsv())
	} else {
		mygo.Clipboard.WriteText(a.tsv())
	}
	a.show("已复制到剪贴板")
}

// export 另存为 .txt（系统保存对话框是模态阻塞调用，官方允许在独立 goroutine 中执行）
func (a *App) export() {
	snap := a.snap.Peek()
	if len(snap.rows) == 0 {
		a.show("暂无数据")
		return
	}
	name := "mtr_" + safeFileName(snap.target) + ".txt"
	if snap.target == "" {
		name = "mtr_export.txt"
	}
	data := a.tsv()
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      a.win,
			Title:       "导出为",
			DefaultPath: name,
			Filters:     []mygo.FileFilter{{Name: "文本文件 (*.txt)", Extensions: []string{"txt"}}},
		})
		if err != nil || path == "" {
			return // 用户取消：静默返回
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			a.notify("导出失败：" + err.Error())
			return
		}
		a.notify("已导出到 " + filepath.Base(path))
	}()
}

// reset 重置统计
func (a *App) reset() {
	a.eng.Reset()
	a.show("统计已重置")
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

// openOptions 打开选项对话框，回填当前配置。与 saveConfig 同用最短往返表示，
// 回显与落盘一致（150ms 显示 0.15 而非 0.1）。
func (a *App) openOptions() {
	c := a.eng.GetConfig()
	a.optIV.Set(strconv.FormatFloat(float64(c.IntervalMS)/1000, 'f', -1, 64))
	a.optSize.Set(float64(c.Size))
	a.optMaxRows.Set(float64(c.MaxRows))
	a.optResolve.Set(c.Resolve)
	a.optKey.Set(a.geoKey)
	a.optUpdateSource.Set(updateSourceIndex(a.updateSource))
	a.optMirror.Set(a.updateMirror)
	a.optsOpen.Set(true)
}

// applyOptions 校验并保存选项。数字输入已由原生控件限制在范围内，这里只
// 兜底配置回填的异常值（例如手工改坏的 config.toml）。
func (a *App) applyOptions() {
	iv, err := strconv.ParseFloat(strings.TrimSpace(a.optIV.Peek()), 64)
	if err != nil || iv < params.MinIntervalSec || iv > params.MaxIntervalSec {
		a.show(fmt.Sprintf("间隔需在 %g ~ %g 秒之间", params.MinIntervalSec, params.MaxIntervalSec))
		return
	}
	c := a.eng.GetConfig()
	c.IntervalMS = int(float64(iv*1000) + 0.5)
	c.Size = int(math.Round(a.optSize.Peek()))
	c.MaxRows = int(math.Round(a.optMaxRows.Peek()))
	c.Resolve = a.optResolve.Peek()
	a.eng.SetConfig(c)
	// KEY 变更后清空归属地缓存，已有 IP 按新 KEY 重新查询
	if key := strings.TrimSpace(a.optKey.Peek()); key != a.geoKey {
		a.geoKey = key
		a.geo.Reset()
		a.geoRev.Update(func(n int) int { return n + 1 })
	}
	// 更新源切换后清空旧来源的检查结果，页脚回到「检查更新」，下次检查按新来源请求。
	if src := updateSourceAt(a.optUpdateSource.Peek()); src != a.updateSource {
		a.updateSource = src
		a.resetUpdateCheck()
	}
	// CDN 加速地址：留空用默认镜像，非法时回退默认镜像并提示；变了就重建更新客户端。
	mirror, invalid := update.ResolveMirror(a.optMirror.Peek())
	if mirror != a.updateMirror {
		a.updateMirror = mirror
		a.updates = update.NewClient(mirror)
	}
	a.optMirror.Set(mirror)
	a.optsOpen.Set(false)
	if err := a.saveConfig(c); err != nil {
		a.show("选项已保存，但写入配置失败：" + err.Error())
		return
	}
	if invalid {
		a.show("选项已保存，CDN 加速地址须为单个 HTTPS 地址，已使用默认镜像")
		return
	}
	a.show("选项已保存")
}

// loadConfig 启动时从配置文件回填：探测参数写进引擎，KEY 记入内存。
// 取值范围与 applyOptions 相同，非法值直接忽略维持默认。
func (a *App) loadConfig() {
	if a.cfgPath == "" {
		return
	}
	settings, err := config.LoadSettings(a.cfgPath)
	if err != nil {
		a.logf("读取配置失败，使用默认值：%v", err)
		settings = config.Settings{}
	}
	c := a.eng.GetConfig()
	if iv, err := strconv.ParseFloat(settings.Interval, 64); err == nil && iv >= params.MinIntervalSec && iv <= params.MaxIntervalSec {
		c.IntervalMS = int(iv*1000 + 0.5)
	}
	if v, err := strconv.Atoi(settings.Size); err == nil && v >= params.MinSize && v <= params.MaxSize {
		c.Size = v
	}
	if v, err := strconv.Atoi(settings.MaxRows); err == nil && v >= 1 && v <= params.MaxHops {
		c.MaxRows = v
	}
	if settings.Resolve == "0" || settings.Resolve == "1" {
		c.Resolve = settings.Resolve == "1"
	}
	a.eng.SetConfig(c)
	a.geoKey = strings.TrimSpace(settings.GeoKey)
	a.updateSource = update.NormalizeSource(settings.UpdateSource)
	a.installedRelease = strings.TrimSpace(settings.InstalledRelease)
	a.installedReleaseAt = strings.TrimSpace(settings.InstalledReleaseAt)
	// 留空或非法时用默认镜像。
	a.updateMirror, _ = update.ResolveMirror(settings.UpdateMirror)
}

// logf 写诊断日志；未注入日志器（离屏与测试）时静默跳过。
func (a *App) logf(format string, args ...any) {
	if a.log != nil {
		a.log.Printf(format, args...)
	}
}

// saveConfig 保存选项时全量落盘。cfgPath 为空（解析失败或离屏测试环境）时跳过。
func (a *App) saveConfig(c engine.Config) error {
	if a.cfgPath == "" {
		return nil
	}
	resolve := "0"
	if c.Resolve {
		resolve = "1"
	}
	return config.UpdateSettings(a.cfgPath, func(settings *config.Settings) {
		// 'f', -1 取最短往返表示：固定 1 位小数会把 0.15s 有损截断成 0.1，
		// 重启后用户设置被静默改写
		settings.Interval = strconv.FormatFloat(float64(c.IntervalMS)/1000, 'f', -1, 64)
		settings.Size = strconv.Itoa(c.Size)
		settings.MaxRows = strconv.Itoa(c.MaxRows)
		settings.Resolve = resolve
		settings.GeoKey = a.geoKey
		settings.UpdateSource = string(a.updateSource)
		settings.UpdateMirror = a.updateMirror
		settings.InstalledRelease = a.installedRelease
		settings.InstalledReleaseAt = a.installedReleaseAt
	})
}

// updateSourceIndex 返回来源在分段控件里的索引，未知值退回 GitHub（0）。
func updateSourceIndex(s update.Source) int {
	for i, v := range update.Sources() {
		if v == s {
			return i
		}
	}
	return 0
}

// updateSourceAt 返回分段控件索引对应的来源，越界时退回 GitHub。
func updateSourceAt(i int) update.Source {
	sources := update.Sources()
	if i < 0 || i >= len(sources) {
		return update.SourceGitHub
	}
	return sources[i]
}

// resetUpdateCheck 取消进行中的检查并清空当前来源的检查结果与冷却，切换来源后
// 页脚回到「检查更新」，旧来源晚到的响应按代数丢弃。
func (a *App) resetUpdateCheck() {
	a.updateCheckGen++
	if a.updateCheckCancel != nil {
		a.updateCheckCancel()
		a.updateCheckCancel = nil
	}
	a.updateLastCheck = time.Time{}
	a.editUpdate(func(s *update.State) {
		*s = update.State{Source: a.updateSource}
	})
}

// hostFull 主机名的完整文本（悬停提示与复制/导出的 TSV 共用同一口径）
func hostFull(r engine.Row) string {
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
