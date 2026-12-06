// 归属地查询：UI 层从引擎快照里 diff 出新出现的 IP 后触发查询，结果按 IP 缓存
// —— 每个 IP 全程只查一次，探测跑多久、路径怎么抖动都不会对同一 IP 重复请求。
// 请求频率的上限由接口侧按 KEY 等级执行，本程序只负责不重复浪费配额。
package geo

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// apiURL 归属地查询接口（AI摩尔，https://www.aimole.cn/docs）：
// GET /api/v1/ip?q=<IPv4>，鉴权走请求头 Authorization: Bearer <KEY>（文档明确
// 仅支持请求头，不支持 URL 参数），响应为统一信封 {"code":200,"message":…,"data":…}。
const apiURL = "https://www.aimole.cn/api/v1/ip"

// Client 查询客户端。查询在独立 goroutine 里进行，挂起不阻塞界面渲染，
// 结果回来后由 notify 回调请求重绘；超时给足余量即可。导出为可替换的测试接缝。
var Client = &http.Client{Timeout: 10 * time.Second}

// Cache IP → 归属地文本缓存。值非空即查询成功；空串表示「已查过但无结果」
// （查询失败 / 未收录 / 私有地址），渲染为「未知」且不再重查 —— 保证每个 IP
// 只发出一次请求，这是防滥用（演变成对接口的攻击工具）的关键约束。
type Cache struct {
	mu     sync.Mutex
	m      map[string]string
	gen    uint64 // 缓存世代；Reset 自增，用于丢弃换 KEY 前发出的在途查询结果
	notify func() // 查询完成后的重绘回调（UI 装配时经 SetNotify 注入；测试环境为 nil）
}

// SetNotify 注入查询完成后的重绘回调；fn 在查询 goroutine 上调用，须自行保证线程安全。
func (g *Cache) SetNotify(fn func()) { g.notify = fn }

// Reset 清空缓存并换一代（KEY 变更后调用，全部 IP 按新 KEY 重查）。
// 自增 gen 让换 KEY 前已经在飞的请求回来时写不进新缓存，避免旧 KEY 的结果混进来。
func (g *Cache) Reset() {
	g.mu.Lock()
	g.m = map[string]string{}
	g.gen++
	g.mu.Unlock()
}

// Text 渲染用：查到过的返回缓存文本，没查过 / 无结果显示「未知」。
func (g *Cache) Text(ip string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if v, ok := g.m[ip]; ok && v != "" {
		return v
	}
	return "未知"
}

// reservedLabel 保留地址的本地判定文案：回环是本机，私有 / 链路本地 / 未指定是
// 局域网。探测中间跳的网关地址很常见，明确标注远比笼统的「未知」清楚；且判定
// 纯本地完成，无需 KEY、不耗接口配额。返回空串表示需要走接口查询。
func reservedLabel(ip string) string {
	p := net.ParseIP(ip)
	switch {
	case p == nil:
		return ""
	case p.IsLoopback():
		return "本机"
	case p.IsPrivate() || p.IsLinkLocalUnicast() || p.IsUnspecified():
		return "局域网"
	}
	return ""
}

// Ensure 确保该 IP 查询过一次：已缓存或未配 KEY 直接返回；保留地址本地判定后
// 按标签缓存、不发网络请求；否则后台查询，结果写回缓存并请求重绘。
//
// 「已缓存检查 → 占位」在同一临界区完成：占位空串与「无结果」一样渲染为「未知」，
// 但能让查询在后台进行期间（最长 10s 超时）后续快照不会为同一 IP 重复发起请求
// ——「每个 IP 只发一次请求」这条防滥用约束因此不依赖任何调用模式。
//
// 失败（含超时、非 200）也按无结果缓存、本会话不再重试：这是有意为之——本软件
// 不做本地节流，缓存是唯一防滥用手段，若失败不缓存，网络抖动期每个 400ms 快照
// 都会为同一批 IP 重新发请求，恰是要避免的请求风暴。
func (g *Cache) Ensure(ip, key string) {
	// 保留地址先于 KEY 检查：没配 KEY 时网关跳也该标「局域网」而不是「未知」
	if label := reservedLabel(ip); label != "" {
		g.mu.Lock()
		if g.m == nil {
			g.m = map[string]string{}
		}
		if _, ok := g.m[ip]; !ok {
			g.m[ip] = label
		}
		g.mu.Unlock()
		return
	}
	g.mu.Lock()
	if g.m == nil {
		g.m = map[string]string{}
	}
	_, ok := g.m[ip]
	gen := g.gen
	if !ok && key != "" {
		g.m[ip] = "" // 占位：与「无结果」同渲染为「未知」，见上
	}
	g.mu.Unlock()
	if ok || key == "" {
		return
	}
	go func() {
		loc := Query(key, ip)
		g.mu.Lock()
		if g.gen == gen { // 换过 KEY：旧请求的结果直接丢弃
			g.m[ip] = loc
		}
		g.mu.Unlock()
		if g.notify != nil {
			g.notify()
		}
	}()
}

// Query 调用归属地接口，成功返回「国家 省 市 区县 运营商」（非空段空格拼接），
// 任何失败返回空串。
func Query(key, ip string) string {
	req, err := http.NewRequest(http.MethodGet, apiURL+"?q="+url.QueryEscape(ip), nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := Client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var gr struct {
		Code int `json:"code"`
		Data *struct {
			Country  string `json:"country"`
			Province string `json:"province"`
			City     string `json:"city"`
			District string `json:"district"`
			ISP      string `json:"isp"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&gr); err != nil || gr.Code != 200 || gr.Data == nil {
		return ""
	}
	return strings.Join(nonEmpty(gr.Data.Country, gr.Data.Province, gr.Data.City, gr.Data.District, gr.Data.ISP), " ")
}

// nonEmpty 过滤掉空串
func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}
