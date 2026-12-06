//go:build windows

// 归属地查询的离线回归：用 RoundTripper 注入拦下对接口的请求，全程不联网。
// 覆盖信封解析与拼接、保留地址不发请求、「每 IP 只查一次」的防滥用约束
// （含查询在后台进行期间不被重复触发）。
package tests

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abluns/winmtr-go/internal/geo"
)

// rtFunc 把函数伪装成 RoundTripper，替换 Client 后请求根本不出进程
type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// swapHTTP 换掉 Client，返回还原函数（测试非并行，直接换全局即可）
func swapHTTP(t *testing.T, f rtFunc) {
	t.Helper()
	old := geo.Client
	geo.Client = &http.Client{Transport: f}
	t.Cleanup(func() { geo.Client = old })
}

// envelopeResponse 200 + 统一信封的固定响应
func envelopeResponse(body string) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{},
		Body: io.NopCloser(strings.NewReader(body))}, nil
}

// TestGeoQueryParsesEnvelope 信封解析 + 非空段拼接 + Bearer 请求头 + q 参数
func TestGeoQueryParsesEnvelope(t *testing.T) {
	var got *http.Request
	swapHTTP(t, rtFunc(func(r *http.Request) (*http.Response, error) {
		got = r
		return envelopeResponse(`{"code":200,"message":"查询成功","data":{"country":"中国","province":"浙江省","city":"杭州","district":"","isp":"阿里巴巴"}}`)
	}))
	loc := geo.Query("sk_geo_test", "223.5.5.5")
	if want := "中国 浙江省 杭州 阿里巴巴"; loc != want {
		t.Fatalf("拼接结果 = %q，期望 %q（空 district 应被过滤）", loc, want)
	}
	if got == nil {
		t.Fatal("请求未被发出")
	}
	if got.Method != http.MethodGet {
		t.Fatalf("请求方法 = %s，期望 GET", got.Method)
	}
	if auth := got.Header.Get("Authorization"); auth != "Bearer sk_geo_test" {
		t.Fatalf("鉴权头 = %q，期望 Bearer 请求头（文档明确不支持 URL 参数）", auth)
	}
	if q := got.URL.Query().Get("q"); q != "223.5.5.5" {
		t.Fatalf("q 参数 = %q，期望 223.5.5.5", q)
	}
}

// TestGeoQueryFailureReturnsEmpty 非 200 / code 非 200 / data 缺失都返回空串
func TestGeoQueryFailureReturnsEmpty(t *testing.T) {
	bodies := []string{
		`{"code":401,"message":"缺少KEY"}`,
		`{"code":200,"message":"查询成功"}`, // data 缺失
		`not json at all`,
	}
	for _, body := range bodies {
		swapHTTP(t, rtFunc(func(r *http.Request) (*http.Response, error) {
			return envelopeResponse(body)
		}))
		if loc := geo.Query("sk_geo_test", "8.8.8.8"); loc != "" {
			t.Fatalf("响应 %q 应判失败返回空串，得到 %q", body, loc)
		}
	}
}

// TestGeoEnsureOnlyOnce 同一 IP 只发一次请求——包括查询在后台进行期间。
// 这是防滥用（演变成对接口的攻击工具）的关键约束，慢网络下也不得破。
func TestGeoEnsureOnlyOnce(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{})
	done := make(chan struct{})
	var once atomic.Bool
	swapHTTP(t, rtFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if once.CompareAndSwap(false, true) {
			close(started)
		}
		<-done // 挂住首个查询，模拟慢接口
		return envelopeResponse(`{"code":200,"message":"查询成功","data":{"country":"美国"}}`)
	}))
	g := geo.Cache{}

	g.Ensure("8.8.8.8", "sk_geo_test") // 发起查询
	<-started                          // 请求已出、响应尚未回来
	g.Ensure("8.8.8.8", "sk_geo_test") // 后台查询进行中再触发两次
	g.Ensure("8.8.8.8", "sk_geo_test")
	close(done) // 放行响应

	select {
	case <-waitWrite(&g): // 等结果写回缓存
	case <-time.After(2 * time.Second):
		t.Fatal("查询结果未写回缓存")
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("同一 IP 共发出 %d 次请求，期望 1", n)
	}
	if loc := g.Text("8.8.8.8"); loc != "美国" {
		t.Fatalf("缓存文本 = %q，期望 %q", loc, "美国")
	}
	// 失败也按无结果缓存：结果落地后再触发不得重发
	g.Ensure("8.8.8.8", "sk_geo_test")
	if n := calls.Load(); n != 1 {
		t.Fatalf("结果落地后再次触发又发了请求（共 %d 次），缓存去重失效", n)
	}
}

// waitWrite 轮询直到缓存里 8.8.8.8 出现非空结果（写回发生在后台 goroutine）
func waitWrite(g *geo.Cache) <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		for i := 0; i < 200; i++ {
			if g.Text("8.8.8.8") != "未知" {
				close(ch)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		close(ch) // 超时也关闭，由调用方比对 text 断言失败
	}()
	return ch
}

// TestGeoEnsureReservedSkipsRequest 保留地址不发请求、本地判定出标签：
// 回环是「本机」，私有 / 链路本地是「局域网」；且不配 KEY 也照样标注。
func TestGeoEnsureReservedSkipsRequest(t *testing.T) {
	var calls atomic.Int32
	swapHTTP(t, rtFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return envelopeResponse(`{"code":200,"message":"查询成功","data":{"country":"中国"}}`)
	}))
	g := geo.Cache{}
	for _, c := range []struct{ ip, want string }{
		{"192.168.1.1", "局域网"},
		{"169.254.1.1", "局域网"},
		{"127.0.0.1", "本机"},
	} {
		g.Ensure(c.ip, "sk_geo_test")
		if loc := g.Text(c.ip); loc != c.want {
			t.Fatalf("保留地址 %s 应显示「%s」，得到 %q", c.ip, c.want, loc)
		}
	}
	// 无 KEY：保留地址的本地判定不依赖 KEY，依旧出标签
	g.Ensure("192.168.0.1", "")
	if loc := g.Text("192.168.0.1"); loc != "局域网" {
		t.Fatalf("未配 KEY 的网关地址应显示「局域网」，得到 %q", loc)
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("保留地址共发出 %d 次请求，期望 0（不浪费配额）", n)
	}
}

// TestGeoEnsureNoKey 未配 KEY 不发任何请求
func TestGeoEnsureNoKey(t *testing.T) {
	var calls atomic.Int32
	swapHTTP(t, rtFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return envelopeResponse(`{"code":200,"message":"查询成功","data":{"country":"中国"}}`)
	}))
	g := geo.Cache{}
	g.Ensure("8.8.8.8", "")
	if loc := g.Text("8.8.8.8"); loc != "未知" {
		t.Fatalf("未配 KEY 应显示「未知」，得到 %q", loc)
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("未配 KEY 共发出 %d 次请求，期望 0", n)
	}
}
