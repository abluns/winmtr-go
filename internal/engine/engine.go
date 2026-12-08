//go:build windows

package engine

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/abluns/winmtr-go/internal/params"
)

const (
	ipflagDF = 0x02 // IPFLAG_DONT_FRAGMENT，同 WinMTR
)

// Config 运行参数，对应 WinMTR「选项」对话框；运行中可改，即时生效
type Config struct {
	IntervalMS int  // 相邻探测包间隔（毫秒），默认 params.DefaultIntervalMS
	Size       int  // Ping大小（字节），默认 params.DefaultSize
	MaxRows    int  // 列表中的最大主机数，默认 params.MaxHops（上限即 MaxHops）
	Resolve    bool // 解析名称
}

// DefaultConfig 返回与 WinMTR 默认值一致的运行参数。
func DefaultConfig() Config {
	return Config{
		IntervalMS: params.DefaultIntervalMS,
		Size:       params.DefaultSize,
		MaxRows:    params.MaxHops,
		Resolve:    params.DefaultResolve,
	}
}

// sanitize 约束到合法范围，避免异常值打爆探测。最大主机数不可能超过探测跳数，
// 上限取 MaxHops，免得选项里填 128 却只生效 30 行。
func (c Config) sanitize() Config {
	c.IntervalMS = min(max(c.IntervalMS, params.MinIntervalMS), params.MaxIntervalMS)
	c.Size = min(max(c.Size, params.MinSize), params.MaxSize)
	c.MaxRows = min(max(c.MaxRows, 1), params.MaxHops)
	return c
}

// Windows IP 状态码（ipexport.h）
const (
	ipSuccess           = 0
	ipStatusBase        = 11000
	ipReqTimedOut       = 11010
	ipTTLExpiredTransit = 11013
	ipTTLExpiredReassem = 11014
)

var (
	modiphlpapi         = syscall.NewLazyDLL("iphlpapi.dll")
	procIcmpCreateFile  = modiphlpapi.NewProc("IcmpCreateFile")
	procIcmpSendEcho    = modiphlpapi.NewProc("IcmpSendEcho")
	procIcmpCloseHandle = modiphlpapi.NewProc("IcmpCloseHandle")
)

const invalidHandleValue = ^uintptr(0)

// win32ErrorText 把 IcmpSendEcho 的 GetLastError（Win32 错误码）翻成给用户看的文案。
// 这类错误表示请求根本没发出去（如被安全软件/系统策略拒绝），必须和「请求超时」
// 区分开，否则界面上会全部误报成「主机没有响应」。
func win32ErrorText(status uint32) string {
	switch status {
	case 5: // ERROR_ACCESS_DENIED
		return "访问被拒绝（安全策略拦截了 ICMP 请求）"
	case 1231: // ERROR_NETWORK_UNREACHABLE
		return "网络不可达。"
	case 1232: // ERROR_HOST_UNREACHABLE
		return "主机不可达。"
	}
	return fmt.Sprintf("ICMP 请求失败：%s（错误 %d）", syscall.Errno(status).Error(), status)
}

// statusText 把目标不可达类的 IP 状态码翻成 WinMTR 风格的错误文案，显示在主机名列。
// 与 WinMTR 一致：仅 IP_SUCCESS 与 IP_TTL_EXPIRED_TRANSIT 计为有效回应。
func statusText(status uint32) string {
	// IP 状态码从 IP_STATUS_BASE(11000) 起；更小的非零值是 Win32 的 GetLastError。
	if status != 0 && status < ipStatusBase {
		return win32ErrorText(status)
	}
	switch status {
	case ipStatusBase + 1:
		return "回复缓冲区太小。"
	case ipStatusBase + 2:
		return "目标网络不可达。"
	case ipStatusBase + 3:
		return "目标主机不可达。"
	case ipStatusBase + 4:
		return "目标协议不可达。"
	case ipStatusBase + 5:
		return "目标端口不可达。"
	case ipStatusBase + 6:
		return "IP 资源不足。"
	case ipStatusBase + 7:
		return "IP 选项错误。"
	case ipStatusBase + 8:
		return "硬件错误。"
	case ipStatusBase + 9:
		return "数据包太大。"
	case ipReqTimedOut:
		return "" // 请求超时：不算错误名，由界面显示「主机没有响应」
	case ipTTLExpiredTransit:
		return "" // 中间路由正常回应，非错误
	case ipStatusBase + 11:
		return "无效请求。"
	case ipStatusBase + 12:
		return "路由无效。"
	case ipTTLExpiredReassem:
		return "TTL 在分片重组时过期。"
	case ipStatusBase + 15:
		return "参数问题。"
	case ipStatusBase + 16:
		return "源站抑制。"
	case ipStatusBase + 17:
		return "IP 选项太大。"
	case ipStatusBase + 18:
		return "目标地址无效。"
	}
	return "一般失败。"
}

type hopStats struct {
	ip       net.IP
	hostname string
	errText  string // 最近一次不可达类错误（WinMTR 显示在主机名列）
	sent     int
	recv     int
	best     time.Duration
	worst    time.Duration
	sum      time.Duration
	last     time.Duration
}

type icmpReply struct {
	from   net.IP
	rtt    time.Duration
	status uint32 // Windows IP 状态码
	echo   bool   // status == IP_SUCCESS，目标应答
}

// prober 基于 IP Helper 的 IcmpSendEcho——与 WinMTR（ICMP.DLL）和系统 tracert 完全相同的机制。
// 不能用 x/net/icmp 原始套接字：Windows 上收不到 Time Exceeded（golang/go#38427），
// 这正是首版中间跳全部无响应的根因。
type prober struct {
	handle uintptr
}

func newProber() (*prober, error) {
	h, _, _ := procIcmpCreateFile.Call()
	if h == 0 || h == invalidHandleValue {
		return nil, errors.New("IcmpCreateFile 失败，无法创建 ICMP 句柄")
	}
	return &prober{handle: h}, nil
}

func (pr *prober) close() {
	if pr.handle != 0 && pr.handle != invalidHandleValue {
		_, _, _ = procIcmpCloseHandle.Call(pr.handle)
		pr.handle = 0
	}
}

// probe 发送一个指定 TTL 的 Echo 请求并同步等待（阻塞至超时，同 WinMTR 每线程阻塞式调用）
func (pr *prober) probe(ttl int, dest net.IP, payload []byte, timeout time.Duration) icmpReply {
	opts := make([]byte, 16) // IP_OPTION_INFORMATION：TTL@0，Flags@2，OptionsData 指针@8
	opts[0] = byte(ttl)
	opts[2] = ipflagDF
	reply := make([]byte, 40+len(payload)+8) // sizeof(ICMP_ECHO_REPLY) + 数据 + 8
	n, _, callErr := procIcmpSendEcho.Call(
		pr.handle,
		uintptr(binary.LittleEndian.Uint32(dest.To4())), // IPAddr：网络序字节按小端取值
		uintptr(unsafe.Pointer(&payload[0])),
		uintptr(len(payload)),
		uintptr(unsafe.Pointer(&opts[0])),
		uintptr(unsafe.Pointer(&reply[0])),
		uintptr(len(reply)),
		uintptr(timeout.Milliseconds()),
	)
	if n == 0 {
		// GetLastError 才能区分「请求超时」和「请求压根没发出去」（如访问被拒绝）。
		// syscall.LazyProc.Call 的 error 恒为 Errno 类型，0 表示没有错误。
		status := uint32(ipReqTimedOut)
		if e, ok := callErr.(syscall.Errno); ok && e != 0 {
			status = uint32(e)
		}
		return icmpReply{status: status}
	}
	// ICMP_ECHO_REPLY x64 布局：Address@0（网络序 4 字节）、Status@4、RoundTripTime@8（毫秒）
	status := binary.LittleEndian.Uint32(reply[4:8])
	rtt := time.Duration(binary.LittleEndian.Uint32(reply[8:12])) * time.Millisecond
	from := append(net.IP(nil), reply[0:4]...)
	return icmpReply{from: from, rtt: rtt, status: status, echo: status == ipSuccess}
}

func pingPayload(size int) []byte {
	p := make([]byte, size)
	for i := range p {
		p[i] = 0x20 // 同 WinMTR：空格填充
	}
	return p
}

// errRunning 已有探测任务进行中，此时再次 Start 返回该错误（对外映射为 409）
var errRunning = errors.New("跟踪已在进行中")

// Engine 探测引擎：每 TTL 一个常驻 goroutine 并发探测，聚合各跳统计与运行状态。
type Engine struct {
	mu      sync.Mutex
	hops    [params.MaxHops]*hopStats
	maxHop  int // 当前已知路径长度，同 WinMTR 的 GetMax()
	target  string
	destIP  net.IP
	running bool
	probes  int
	cfg     Config

	// runID 每轮 Start 自增。worker 记统计、反查主机名、收缩路径前都要比对，
	// 迟到的（上一轮）worker 因此无法污染新一轮的数据。
	runID  uint64
	cancel context.CancelFunc
	done   chan struct{}
}

// NewEngine 创建空闲状态的探测引擎，使用 DefaultConfig 作为初始参数。
func NewEngine() *Engine {
	return &Engine{maxHop: params.MaxHops, done: make(chan struct{}), cfg: DefaultConfig()}
}

// GetConfig 返回当前运行参数的副本。
func (e *Engine) GetConfig() Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

// SetConfig 更新运行参数。运行中把「解析名称」由关改开时，对已记录、尚未反查过
// 的跳补发起一次反查 —— 否则要等路径变化或重启才会出现主机名。
func (e *Engine) SetConfig(c Config) {
	type job struct {
		slot int
		ip   net.IP
	}

	e.mu.Lock()
	wasResolve := e.cfg.Resolve
	e.cfg = c.sanitize()
	id := e.runID
	var jobs []job
	if e.cfg.Resolve && !wasResolve {
		for i, h := range e.hops {
			if h != nil && h.ip != nil && h.hostname == "" {
				jobs = append(jobs, job{slot: i, ip: h.ip})
			}
		}
	}
	e.mu.Unlock()

	for _, j := range jobs {
		go e.resolveHost(id, j.slot, j.ip)
	}
}

// Start 开始对 host 的路径探测；已有任务运行中时返回 errRunning。
// host 容忍协议前缀、端口、路径等冗余输入。
func (e *Engine) Start(host string) error {
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return errRunning
	}
	e.mu.Unlock()

	dest, err := resolveIPv4(host)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	e.mu.Lock()
	if e.running {
		// 并发 Start：先到者还在解析期间已占位，后到者直接拒绝（双开防护）
		e.mu.Unlock()
		cancel()
		return errRunning
	}
	done := make(chan struct{}) // 局部变量：关闭的永远是本轮自己的通道
	e.runID++
	id := e.runID
	e.target = ExtractHost(host)
	e.destIP = dest
	e.running = true
	e.cancel = cancel
	e.done = done
	e.maxHop = params.MaxHops
	e.hops = [params.MaxHops]*hopStats{}
	e.probes = 0
	e.mu.Unlock()

	// 同 WinMTR：每个 TTL 一个常驻 goroutine，并发探测
	var wg sync.WaitGroup
	for ttl := 1; ttl <= params.MaxHops; ttl++ {
		wg.Add(1)
		go func(t int) {
			defer wg.Done()
			e.worker(ctx, id, dest, t)
		}(ttl)
	}
	go func() {
		wg.Wait()
		e.mu.Lock()
		if e.runID == id { // 已被新一轮接管时不要动新一轮的状态
			e.running = false
		}
		e.mu.Unlock()
		close(done)
	}()
	return nil
}

// Stop 停止探测并等待 worker 退出，最多阻塞 3 秒；未在运行时不做任何事。
// 超时后标记本轮结束，避免界面永远停在「运行中」而无法重新开始 —— 迟到的
// worker 由 runID 校验丢弃回写，不会污染下一轮统计。
func (e *Engine) Stop() {
	e.mu.Lock()
	running, cancel, done, id := e.running, e.cancel, e.done, e.runID
	e.mu.Unlock()
	if !running {
		return
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		e.mu.Lock()
		if e.runID == id {
			e.runID++ // 迟到 worker 的回写自此被 runID 校验丢弃，与正常路径行为一致
			e.running = false
		}
		e.mu.Unlock()
	}
}

// Reset 清空各跳统计与探测计数，不改变运行状态与配置。
func (e *Engine) Reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.hops = [params.MaxHops]*hopStats{}
	e.probes = 0
}

// Running 报告探测是否进行中。
func (e *Engine) Running() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running
}

// Status 返回目标显示名、解析出的目标 IP 与已发送探测包总数。
func (e *Engine) Status() (target, dest string, probes int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.destIP != nil {
		dest = e.destIP.String()
	}
	return e.target, dest, e.probes
}

func (e *Engine) curMax() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.maxHop
}

// shrinkMax 收到目标 Echo Reply 时收窄路径长度，超出部分的 worker 自行退出（同 WinMTR GetMax）
func (e *Engine) shrinkMax(id uint64, ttl int) {
	e.mu.Lock()
	if e.runID == id && ttl < e.maxHop {
		e.maxHop = ttl
	}
	e.mu.Unlock()
}

func (e *Engine) worker(ctx context.Context, id uint64, dest net.IP, ttl int) {
	if ctx.Err() != nil || ttl > e.curMax() {
		return
	}
	// 每 worker 独立 ICMP 句柄（同 WinMTR 每线程一个），避免共享句柄并发回应串扰
	pr, err := newProber()
	if err != nil {
		e.recordFail(id, ttl, err.Error())
		return
	}
	defer pr.close()
	// 负载与定时器在循环外复用：探测每秒一轮，若每轮都新建切片 / time.After，
	// 30 个 worker 会持续制造无谓的分配。包大小在选项里改动时才重新生成负载。
	payload := pingPayload(e.GetConfig().Size)
	timer := time.NewTimer(0)
	if !timer.Stop() {
		<-timer.C
	}
	defer timer.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if ttl > e.curMax() {
			return
		}
		cfg := e.GetConfig()
		if cfg.Size != len(payload) {
			payload = pingPayload(cfg.Size)
		}
		sendAt := time.Now()
		e.mu.Lock()
		current := e.runID == id
		if current {
			e.probes++
		}
		e.mu.Unlock()
		if !current { // 上一轮已被放弃（Stop 超时）或被新一轮接管
			return
		}
		reply := pr.probe(ttl, dest, payload, params.ProbeTimeout)
		switch {
		case reply.echo || reply.status == ipTTLExpiredTransit:
			// 同 WinMTR：仅 IP_SUCCESS 与 IP_TTL_EXPIRED_TRANSIT 计为有效回应
			e.record(id, ttl, reply.from, reply.rtt)
			if reply.echo {
				e.shrinkMax(id, ttl)
			}
		default:
			e.recordFail(id, ttl, statusText(reply.status))
		}
		if wait := time.Duration(cfg.IntervalMS)*time.Millisecond - time.Since(sendAt); wait > 0 {
			timer.Reset(wait)
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		}
	}
}

// record 记一次有效回应；id 不是当前轮次时整条丢弃（迟到的 worker 回写）。
func (e *Engine) record(id uint64, ttl int, from net.IP, rtt time.Duration) {
	type job struct {
		slot int
		ip   net.IP
	}

	e.mu.Lock()
	if e.runID != id {
		e.mu.Unlock()
		return
	}
	h := e.hops[ttl-1]
	if h == nil {
		h = &hopStats{}
		e.hops[ttl-1] = h
	}
	h.sent++
	h.errText = ""
	var jobs []job
	if h.ip == nil {
		h.ip = append(net.IP(nil), from...)
		jobs = append(jobs, job{slot: ttl - 1, ip: h.ip})
	} else if !h.ip.Equal(from) {
		// 路径变化：重置该跳统计。本次回包就是新路径的第 1 个样本，
		// sent 必须一并置 1，否则会出现「发送 0 / 接收 1」。
		h = &hopStats{ip: append(net.IP(nil), from...), sent: 1}
		e.hops[ttl-1] = h
		jobs = append(jobs, job{slot: ttl - 1, ip: h.ip})
	}
	h.recv++
	h.last = rtt
	if h.recv == 1 || rtt < h.best {
		h.best = rtt
	}
	if rtt > h.worst {
		h.worst = rtt
	}
	h.sum += rtt
	e.mu.Unlock()

	// 与 SetConfig 一致：反查在锁外启动，避免新 goroutine 在临界区内排队抢锁
	for _, j := range jobs {
		go e.resolveHost(id, j.slot, j.ip)
	}
}

// recordFail 记一次无回应的探测（超时/不可达），只计发送不计接收（同 WinMTR）
func (e *Engine) recordFail(id uint64, ttl int, errText string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.runID != id {
		return
	}
	h := e.hops[ttl-1]
	if h == nil {
		h = &hopStats{}
		e.hops[ttl-1] = h
	}
	h.sent++
	if errText != "" {
		h.errText = errText
	}
}

func (e *Engine) resolveHost(id uint64, slot int, ip net.IP) {
	if !e.GetConfig().Resolve {
		return // 未勾选「解析名称」：不做反向 DNS
	}
	ctx, cancel := context.WithTimeout(context.Background(), params.DNSLookupTimeout)
	defer cancel()
	names, err := net.DefaultResolver.LookupAddr(ctx, ip.String())
	name := ""
	if err == nil && len(names) > 0 {
		name = strings.TrimSuffix(names[0], ".")
	}
	e.mu.Lock()
	if e.runID == id {
		if h := e.hops[slot]; h != nil && h.ip.Equal(ip) {
			h.hostname = name
		}
	}
	e.mu.Unlock()
}

// ExtractHost 从用户输入中提取主机名/IP：容忍 http(s):// 前缀、端口、路径等冗余部分，
// 如 "http://118.196.53.240:8005/" → "118.196.53.240"、"example.com/path" → "example.com"
func ExtractHost(input string) string {
	s := strings.TrimSpace(input)
	if s == "" {
		return ""
	}
	// 无协议时补 authority 前缀，让 url.Parse 按主机解析而非路径
	if !strings.Contains(s, "://") {
		s = "//" + s
	}
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		return u.Hostname()
	}
	return strings.TrimSpace(input)
}

func resolveIPv4(host string) (net.IP, error) {
	host = ExtractHost(host)
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			return v4, nil
		}
		return nil, errors.New("仅支持 IPv4 目标")
	}
	ctx, cancel := context.WithTimeout(context.Background(), params.DNSLookupTimeout)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("域名解析失败: %w", err)
	}
	for _, a := range addrs {
		if ip := net.ParseIP(a); ip != nil {
			if v4 := ip.To4(); v4 != nil {
				return v4, nil
			}
		}
	}
	return nil, errors.New("未找到 IPv4 地址")
}

// Row 单跳统计快照，供界面渲染与复制/导出使用。
type Row struct {
	No    int
	Name  string
	IP    string
	Err   string
	Loss  float64
	Sent  int
	Recv  int
	Best  string
	Avg   string
	Worst string
	Last  string
}

// Snapshot 返回当前各跳统计的只读快照：只覆盖到当前已知路径长度，且不超过 MaxRows。
func (e *Engine) Snapshot() []Row {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows := make([]Row, 0, params.MaxHops)
	maxRows := e.cfg.MaxRows
	for i, h := range e.hops {
		// 只显示到当前已知路径长度，且不超过「列表中的最大主机数」（同 WinMTR）
		if i+1 > e.maxHop || i >= maxRows {
			break
		}
		if h == nil || h.sent == 0 {
			continue // 该跳尚无探测数据：不显示（否则刚打开就是 30 条空行），但不截断后续已有数据的跳
		}
		loss := 0.0
		if h.sent > 0 {
			loss = float64(h.sent-h.recv) * 100 / float64(h.sent)
		}
		name, ip := "", ""
		if h.ip != nil {
			ip = h.ip.String()
			name = h.hostname
		}
		best, avg, worst, last := "", "", "", ""
		if h.recv > 0 {
			best = fmtMs(h.best)
			avg = fmtMs(time.Duration(h.sum / time.Duration(h.recv)))
			worst = fmtMs(h.worst)
			last = fmtMs(h.last)
		}
		rows = append(rows, Row{
			No:    i + 1,
			Name:  name,
			IP:    ip,
			Err:   h.errText,
			Loss:  loss,
			Sent:  h.sent,
			Recv:  h.recv,
			Best:  best,
			Avg:   avg,
			Worst: worst,
			Last:  last,
		})
	}
	return rows
}

func fmtMs(d time.Duration) string {
	return fmt.Sprintf("%d", d.Milliseconds())
}
