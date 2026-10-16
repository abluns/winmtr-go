//go:build windows

package main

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
)

const (
	maxHops      = 30
	probeTimeout = time.Second // 单个探测包超时
	protoICMP    = 1
	ipflagDF     = 0x02 // IPFLAG_DONT_FRAGMENT，同 WinMTR
)

// Config 运行参数，对应 WinMTR「选项」对话框；运行中可改，即时生效
type Config struct {
	IntervalMS int  `json:"intervalMs"` // 相邻探测包间隔（毫秒），默认 1000
	Size       int  `json:"size"`       // Ping大小（字节），默认 64
	MaxRows    int  `json:"maxRows"`    // 列表中的最大主机数，默认 128
	Resolve    bool `json:"resolve"`    // 解析名称
}

// DefaultConfig 返回与 WinMTR 默认值一致的运行参数。
func DefaultConfig() Config {
	return Config{IntervalMS: 1000, Size: 64, MaxRows: 128, Resolve: true}
}

// sanitize 约束到合法范围，避免异常值打爆探测
func (c Config) sanitize() Config {
	c.IntervalMS = min(max(c.IntervalMS, 100), 10000)
	c.Size = min(max(c.Size, 1), 1024)
	c.MaxRows = min(max(c.MaxRows, 1), 128)
	return c
}

// Windows IP 状态码（ipexport.h）
const (
	ipSuccess           = 0
	ipStatusBase        = 11000
	ipReqTimedOut       = 11010
	ipTTLExpiredTransit = 11013
	ipTTLExpiredReassem = 11014
	ipStatusBaseMax     = 11018
)

var (
	modiphlpapi         = syscall.NewLazyDLL("iphlpapi.dll")
	procIcmpCreateFile  = modiphlpapi.NewProc("IcmpCreateFile")
	procIcmpSendEcho    = modiphlpapi.NewProc("IcmpSendEcho")
	procIcmpCloseHandle = modiphlpapi.NewProc("IcmpCloseHandle")
)

const invalidHandleValue = ^uintptr(0)

// statusText 把目标不可达类的 IP 状态码翻成 WinMTR 风格的错误文案，显示在主机名列。
// 与 WinMTR 一致：仅 IP_SUCCESS 与 IP_TTL_EXPIRED_TRANSIT 计为有效回应。
func statusText(status uint32) string {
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
	ok     bool   // 是否收到可识别回应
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
	n, _, _ := procIcmpSendEcho.Call(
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
		return icmpReply{status: ipReqTimedOut} // 超时（GetLastError=IP_REQ_TIMEDOUT）或失败
	}
	// ICMP_ECHO_REPLY x64 布局：Address@0（网络序 4 字节）、Status@4、RoundTripTime@8（毫秒）
	status := binary.LittleEndian.Uint32(reply[4:8])
	rtt := time.Duration(binary.LittleEndian.Uint32(reply[8:12])) * time.Millisecond
	from := append(net.IP(nil), reply[0:4]...)
	return icmpReply{from: from, rtt: rtt, status: status, echo: status == ipSuccess, ok: true}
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
	hops    [maxHops]*hopStats
	maxHop  int // 当前已知路径长度，同 WinMTR 的 GetMax()
	target  string
	destIP  net.IP
	running bool
	probes  int
	cfg     Config

	cancel context.CancelFunc
	done   chan struct{}
}

// NewEngine 创建空闲状态的探测引擎，使用 DefaultConfig 作为初始参数。
func NewEngine() *Engine {
	return &Engine{maxHop: maxHops, done: make(chan struct{}), cfg: DefaultConfig()}
}

func (e *Engine) GetConfig() Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

func (e *Engine) SetConfig(c Config) {
	e.mu.Lock()
	e.cfg = c.sanitize()
	e.mu.Unlock()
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
	e.target = extractHost(host)
	e.destIP = dest
	e.running = true
	e.cancel = cancel
	e.done = make(chan struct{})
	e.maxHop = maxHops
	e.hops = [maxHops]*hopStats{}
	e.probes = 0
	e.mu.Unlock()

	// 同 WinMTR：每个 TTL 一个常驻 goroutine，并发探测
	var wg sync.WaitGroup
	for ttl := 1; ttl <= maxHops; ttl++ {
		wg.Add(1)
		go func(t int) {
			defer wg.Done()
			e.worker(ctx, dest, t)
		}(ttl)
	}
	go func() {
		wg.Wait()
		e.mu.Lock()
		e.running = false
		e.mu.Unlock()
		close(e.done)
	}()
	return nil
}

// Stop 停止探测并等待 worker 退出，最多阻塞 3 秒；未在运行时不做任何事。
func (e *Engine) Stop() {
	e.mu.Lock()
	running, cancel, done := e.running, e.cancel, e.done
	e.mu.Unlock()
	if !running {
		return
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

// Reset 清空各跳统计与探测计数，不改变运行状态与配置。
func (e *Engine) Reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.hops = [maxHops]*hopStats{}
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
func (e *Engine) shrinkMax(ttl int) {
	e.mu.Lock()
	if ttl < e.maxHop {
		e.maxHop = ttl
	}
	e.mu.Unlock()
}

func (e *Engine) worker(ctx context.Context, dest net.IP, ttl int) {
	if ctx.Err() != nil || ttl > e.curMax() {
		return
	}
	// 每 worker 独立 ICMP 句柄（同 WinMTR 每线程一个），避免共享句柄并发回应串扰
	pr, err := newProber()
	if err != nil {
		e.recordFail(ttl, err.Error())
		return
	}
	defer pr.close()
	for {
		if ctx.Err() != nil {
			return
		}
		if ttl > e.curMax() {
			return
		}
		cfg := e.GetConfig()
		sendAt := time.Now()
		e.mu.Lock()
		e.probes++
		e.mu.Unlock()
		reply := pr.probe(ttl, dest, pingPayload(cfg.Size), probeTimeout)
		switch {
		case reply.echo || reply.status == ipTTLExpiredTransit:
			// 同 WinMTR：仅 IP_SUCCESS 与 IP_TTL_EXPIRED_TRANSIT 计为有效回应
			e.record(ttl, reply.from, reply.rtt, true)
			if reply.echo {
				e.shrinkMax(ttl)
			}
		default:
			e.recordFail(ttl, statusText(reply.status))
		}
		if elapsed := time.Since(sendAt); elapsed < time.Duration(cfg.IntervalMS)*time.Millisecond {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(cfg.IntervalMS)*time.Millisecond - elapsed):
			}
		}
	}
}

func (e *Engine) record(ttl int, from net.IP, rtt time.Duration, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	h := e.hops[ttl-1]
	if h == nil {
		h = &hopStats{}
		e.hops[ttl-1] = h
	}
	h.sent++
	if !ok {
		return
	}
	h.errText = ""
	if h.ip == nil {
		h.ip = append(net.IP(nil), from...)
		go e.resolveHost(ttl-1, h.ip)
	} else if !h.ip.Equal(from) {
		// 路径变化：重置该跳统计
		h = &hopStats{ip: append(net.IP(nil), from...)}
		e.hops[ttl-1] = h
		go e.resolveHost(ttl-1, h.ip)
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
}

// recordFail 记一次无回应的探测（超时/不可达），只计发送不计接收（同 WinMTR）
func (e *Engine) recordFail(ttl int, errText string) {
	e.mu.Lock()
	defer e.mu.Unlock()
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

func (e *Engine) resolveHost(slot int, ip net.IP) {
	if !e.GetConfig().Resolve {
		return // 未勾选「解析名称」：不做反向 DNS
	}
	names, err := net.LookupAddr(ip.String())
	name := ""
	if err == nil && len(names) > 0 {
		name = strings.TrimSuffix(names[0], ".")
	}
	e.mu.Lock()
	if h := e.hops[slot]; h != nil && h.ip.Equal(ip) {
		h.hostname = name
	}
	e.mu.Unlock()
}

// extractHost 从用户输入中提取主机名/IP：容忍 http(s):// 前缀、端口、路径等冗余部分，
// 如 "http://118.196.53.240:8005/" → "118.196.53.240"、"example.com/path" → "example.com"
func extractHost(input string) string {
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
	host = extractHost(host)
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			return v4, nil
		}
		return nil, errors.New("仅支持 IPv4 目标")
	}
	addrs, err := net.LookupHost(host)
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

// Row 单跳统计快照，序列化为 JSON 供前端渲染。
type Row struct {
	No    int     `json:"no"`
	Name  string  `json:"name"`
	IP    string  `json:"ip"`
	Err   string  `json:"err,omitempty"`
	Loss  float64 `json:"loss"`
	Sent  int     `json:"sent"`
	Recv  int     `json:"recv"`
	Best  string  `json:"best"`
	Avg   string  `json:"avg"`
	Worst string  `json:"worst"`
	Last  string  `json:"last"`
}

// Snapshot 返回当前各跳统计的只读快照：只覆盖到当前已知路径长度，且不超过 MaxRows。
func (e *Engine) Snapshot() []Row {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows := make([]Row, 0, maxHops)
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
