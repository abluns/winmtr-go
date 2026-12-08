//go:build windows

package tests

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abluns/winmtr-go/internal/updatemirror"
)

// newMirrorTransport 把所有主机都当作 GitHub：直连走 direct，镜像按顺序指向 mirrors。
func newMirrorTransport(direct *httptest.Server, mirrors []*httptest.Server, timeout time.Duration) *updatemirror.Transport {
	prefixes := make([]string, 0, len(mirrors))
	for _, m := range mirrors {
		prefixes = append(prefixes, m.URL+"/")
	}
	return &updatemirror.Transport{
		Base:    http.DefaultTransport,
		Mirrors: prefixes,
		Timeout: timeout,
		Match:   func(string) bool { return true },
	}
}

// mirrorServer 返回一个记请求次数、固定状态码与内容的服务器。
func mirrorServer(t *testing.T, name string, status int, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		w.WriteHeader(status)
		io.WriteString(w, name)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// hangingServer 返回一个一直不响应的服务器，测试结束时才放行。
func hangingServer(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		<-hang
	}))
	t.Cleanup(func() {
		close(hang)
		srv.Close()
	})
	return srv
}

func mirrorGet(t *testing.T, rt http.RoundTripper, url string, header ...string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		return 0, "error: " + err.Error()
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读取响应体: %v", err)
	}
	return resp.StatusCode, string(body)
}

func TestDirectResponseSkipsMirror(t *testing.T) {
	var mirrorHits atomic.Int32
	direct := mirrorServer(t, "", http.StatusNotFound, nil)
	mirror := mirrorServer(t, "mirror", http.StatusOK, &mirrorHits)

	code, _ := mirrorGet(t, newMirrorTransport(direct, []*httptest.Server{mirror}, time.Second), direct.URL+"/update.json")
	if code != http.StatusNotFound {
		t.Errorf("状态码 = %d，期望直连的 404", code)
	}
	if got := mirrorHits.Load(); got != 0 {
		t.Errorf("直连有应答时不应走镜像，镜像收到 %d 次请求", got)
	}
}

func TestTimeoutFallsBackToMirror(t *testing.T) {
	direct := hangingServer(t, nil)
	var mirrorHits atomic.Int32
	mirror := mirrorServer(t, "mirror", http.StatusOK, &mirrorHits)

	code, body := mirrorGet(t, newMirrorTransport(direct, []*httptest.Server{mirror}, 200*time.Millisecond), direct.URL+"/update.json")
	if code != http.StatusOK || body != "mirror" {
		t.Errorf("超时后应改走镜像，得到 %d %q", code, body)
	}
}

func TestMirrorsTriedInOrder(t *testing.T) {
	direct := hangingServer(t, nil)
	first := hangingServer(t, nil) // 第一个镜像也超时
	var secondHits atomic.Int32
	second := mirrorServer(t, "second", http.StatusOK, &secondHits)

	rt := newMirrorTransport(direct, []*httptest.Server{first, second}, 200*time.Millisecond)
	if _, body := mirrorGet(t, rt, direct.URL+"/update.json"); body != "second" {
		t.Errorf("第一个镜像超时后应改走第二个镜像，得到 %q", body)
	}
	if got := secondHits.Load(); got != 1 {
		t.Errorf("第二个镜像请求数 = %d，期望 1", got)
	}
}

func TestRefusedMirrorFallsToNext(t *testing.T) {
	direct := hangingServer(t, nil)
	var firstHits, secondHits atomic.Int32
	// 第一个镜像代理不了这个地址（例如不代理 API），第二个可以。
	first := mirrorServer(t, "refused", http.StatusForbidden, &firstHits)
	second := mirrorServer(t, "second", http.StatusOK, &secondHits)

	rt := newMirrorTransport(direct, []*httptest.Server{first, second}, 200*time.Millisecond)
	if code, body := mirrorGet(t, rt, direct.URL+"/update.json"); code != http.StatusOK || body != "second" {
		t.Errorf("镜像答 403 后应改走下一个镜像，得到 %d %q", code, body)
	}
}

func TestAllMirrorsRefusedReportsUnreachable(t *testing.T) {
	direct := hangingServer(t, nil)
	var hits atomic.Int32
	first := mirrorServer(t, "refused", http.StatusForbidden, &hits)
	second := mirrorServer(t, "broken", http.StatusInternalServerError, &hits)

	rt := newMirrorTransport(direct, []*httptest.Server{first, second}, 200*time.Millisecond)
	code, body := mirrorGet(t, rt, direct.URL+"/update.json")
	if code != 0 || !strings.Contains(body, "都不可用") {
		t.Errorf("镜像都答非所问时应报直连不可用，得到 %d %q", code, body)
	}
}

func TestMirrorNotFoundIsPreserved(t *testing.T) {
	direct := hangingServer(t, nil)
	var hits atomic.Int32
	mirror := mirrorServer(t, "missing", http.StatusNotFound, &hits)

	rt := newMirrorTransport(direct, []*httptest.Server{mirror}, 200*time.Millisecond)
	if code, _ := mirrorGet(t, rt, direct.URL+"/update.json"); code != http.StatusNotFound {
		t.Errorf("镜像答 404 时应把 404 交给调用方，得到 %d", code)
	}
}

func TestMirrorDropsCredentials(t *testing.T) {
	direct := hangingServer(t, nil)
	leaked := make(chan string, 2)
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked <- r.Header.Get("Authorization") + "|" + r.Header.Get("Cookie")
		io.WriteString(w, "mirror")
	}))
	t.Cleanup(mirror.Close)

	rt := newMirrorTransport(direct, []*httptest.Server{mirror}, 200*time.Millisecond)
	if _, body := mirrorGet(t, rt, direct.URL+"/update.json",
		"Authorization", "Bearer secret", "Cookie", "session=1"); body != "mirror" {
		t.Fatalf("应改走镜像，得到 %q", body)
	}
	if got := <-leaked; got != "|" {
		t.Errorf("镜像收到的凭据 = %q，期望为空", got)
	}
}

func TestCertErrorDoesNotFallBack(t *testing.T) {
	// 自签证书的 TLS 服务器：直连会因证书校验失败而报错。
	direct := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(direct.Close)
	var mirrorHits atomic.Int32
	mirror := mirrorServer(t, "mirror", http.StatusOK, &mirrorHits)

	rt := newMirrorTransport(direct, []*httptest.Server{mirror}, time.Second)
	code, body := mirrorGet(t, rt, direct.URL+"/update.json")
	if code != 0 {
		t.Errorf("证书校验失败应报错，得到 %d %q", code, body)
	}
	if got := mirrorHits.Load(); got != 0 {
		t.Errorf("证书校验失败时不应改走镜像，镜像收到 %d 次请求", got)
	}
}

func TestMirrorPreferredAfterTimeout(t *testing.T) {
	var directHits atomic.Int32
	direct := hangingServer(t, &directHits)
	var mirrorHits atomic.Int32
	mirror := mirrorServer(t, "mirror", http.StatusOK, &mirrorHits)

	rt := newMirrorTransport(direct, []*httptest.Server{mirror}, 100*time.Millisecond)
	if _, body := mirrorGet(t, rt, direct.URL+"/update.json"); body != "mirror" {
		t.Fatalf("第一次请求应改走镜像，得到 %q", body)
	}
	if _, body := mirrorGet(t, rt, direct.URL+"/update.json"); body != "mirror" {
		t.Fatalf("第二次请求应优先走镜像，得到 %q", body)
	}
	if got := directHits.Load(); got != 1 {
		t.Errorf("直连请求数 = %d，期望只有第一次那 1 次", got)
	}
}

func TestBadPrefixIsSkipped(t *testing.T) {
	direct := hangingServer(t, nil)
	var mirrorHits atomic.Int32
	mirror := mirrorServer(t, "mirror", http.StatusOK, &mirrorHits)

	rt := &updatemirror.Transport{
		Base:    http.DefaultTransport,
		Mirrors: []string{"://写坏的地址", mirror.URL + "/"},
		Timeout: 200 * time.Millisecond,
		Match:   func(string) bool { return true },
	}
	if _, body := mirrorGet(t, rt, direct.URL+"/update.json"); body != "mirror" {
		t.Errorf("写坏的前缀应被跳过并改走下一个镜像，得到 %q", body)
	}
}

func TestNonGitHubHostNotMirrored(t *testing.T) {
	var mirrorHits atomic.Int32
	direct := mirrorServer(t, "direct", http.StatusOK, nil)
	mirror := mirrorServer(t, "mirror", http.StatusOK, &mirrorHits)

	// 默认只镜像 GitHub 的主机，测试服务器的主机不在其中。
	rt := &updatemirror.Transport{Base: http.DefaultTransport, Mirrors: []string{mirror.URL + "/"}}
	if _, body := mirrorGet(t, rt, direct.URL+"/update.json"); body != "direct" {
		t.Errorf("非 GitHub 主机应原样直连，得到 %q", body)
	}
	if got := mirrorHits.Load(); got != 0 {
		t.Errorf("非 GitHub 主机不应走镜像，镜像收到 %d 次请求", got)
	}
}
