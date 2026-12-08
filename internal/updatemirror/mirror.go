// Package updatemirror 让更新请求先直连 GitHub，迟迟没有响应时依次改走镜像。
// 镜像只换地址：发行版信息与下载内容仍按原地址校验（SHA256），镜像换不了内容。
package updatemirror

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/netproxy"

	"github.com/abluns/winmtr-go/internal/params"
)

// Transport 先直连 GitHub，params.MirrorTimeout 内没有响应头就按顺序试 mirrors；
// 直连失败过一次后，之后的请求先走镜像，镜像都不行再回退直连。
//
// 直连只要有应答就算数，哪怕状态码是 404：网络是通的，换镜像只会得到同样的
// 结果。镜像则必须返回 4xx 以下才算可用——镜像给 403 说明它代理不了这个地址
// （例如不代理 API），接着试下一个。直连连不上、镜像又都答非所问时返回直连的
// 错误（说清"连不上"），只有镜像明确答 404 时才把 404 交出去：资源确实不存在。
type Transport struct {
	// Base 实际发请求的传输层；为空时用 netproxy.Transport()，保留系统代理。
	Base http.RoundTripper
	// Mirrors 是镜像前缀，原始地址整个接在后面；为空则不做镜像。
	Mirrors []string
	// Timeout 是每个地址的上限；0 表示 params.MirrorTimeout。
	Timeout time.Duration
	// Match 判断主机是否需要镜像；为空时只镜像 GitHub 的主机。
	Match func(host string) bool

	preferMirror atomic.Bool
}

// New 返回走系统代理、只镜像 GitHub 主机的传输层；mirrors 为空则只直连。
func New(mirrors []string) *Transport {
	return &Transport{
		Base:    netproxy.Transport().Clone(),
		Mirrors: mirrors,
		Timeout: params.MirrorTimeout,
	}
}

// RoundTrip 实现 http.RoundTripper。
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.Base
	if base == nil {
		base = netproxy.Transport()
	}
	match := t.Match
	if match == nil {
		match = params.IsGitHubHost
	}
	if len(t.Mirrors) == 0 || !match(req.URL.Hostname()) {
		return base.RoundTrip(req)
	}

	timeout := t.deadline()
	tried := false
	var notFound *http.Response
	if t.preferMirror.Load() {
		var resp *http.Response
		resp, notFound = t.mirror(base, req, timeout)
		tried = true
		if resp != nil {
			return resp, nil
		}
	}
	resp, err := attempt(base, req, timeout)
	if err == nil {
		closeBody(notFound)
		return resp, nil
	}
	// 调用方取消、或证书校验失败时不换地址：前者不是网络问题，后者说明有人在
	// 中间，把请求改走第三方只会让流量和令牌都交给对方。
	if req.Context().Err() != nil || certError(err) {
		closeBody(notFound)
		return nil, err
	}
	t.preferMirror.Store(true)
	if !tried {
		var resp *http.Response
		if resp, notFound = t.mirror(base, req, timeout); resp != nil {
			return resp, nil
		}
	}
	if notFound != nil {
		return notFound, nil
	}
	return nil, fmt.Errorf("直连与 %d 个镜像都不可用：%w", len(t.Mirrors), err)
}

// mirror 依次试镜像：返回第一个状态码小于 400 的应答，以及试过的第一个 404
// （资源确实不存在时交给调用方）；其余应答都已关闭。
func (t *Transport) mirror(base http.RoundTripper, req *http.Request, timeout time.Duration) (resp, notFound *http.Response) {
	for _, prefix := range t.Mirrors {
		m, err := mirrorRequest(req, prefix)
		if err != nil {
			continue // 前缀写坏当作这个镜像不可用
		}
		r, err := attempt(base, m, timeout)
		if err != nil {
			if req.Context().Err() != nil {
				break
			}
			continue
		}
		if usable(r) {
			closeBody(notFound)
			return r, nil
		}
		if r.StatusCode == http.StatusNotFound && notFound == nil {
			notFound = r
			continue
		}
		r.Body.Close()
	}
	return nil, notFound
}

func (t *Transport) deadline() time.Duration {
	if t.Timeout > 0 {
		return t.Timeout
	}
	return params.MirrorTimeout
}

// mirrorRequest 返回把地址换成镜像前缀的请求副本。令牌与 Cookie 只发给原地址：
// 镜像地址来自配置，不能把凭据交给第三方。
func mirrorRequest(req *http.Request, prefix string) (*http.Request, error) {
	u, err := url.Parse(prefix + req.URL.String())
	if err != nil {
		return nil, fmt.Errorf("镜像地址 %s 无效：%w", prefix, err)
	}
	m := req.Clone(req.Context())
	m.URL = u
	m.Host = ""
	m.Header.Del("Authorization")
	m.Header.Del("Cookie")
	return m, nil
}

// attempt 发一次请求，timeout 内没有响应头就放弃。成功时上下文由响应体关闭时
// 释放，超时的那一刻刚好到达的响应按超时处理：它的请求已被取消，读不出内容。
func attempt(base http.RoundTripper, req *http.Request, timeout time.Duration) (*http.Response, error) {
	ctx, cancel := context.WithCancel(req.Context())
	timer := time.AfterFunc(timeout, cancel)
	resp, err := base.RoundTrip(req.Clone(ctx))
	if err != nil {
		timer.Stop()
		cancel()
		return nil, err
	}
	if !timer.Stop() {
		resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("GET %s：%v 内没有响应", req.URL.Redacted(), timeout)
	}
	resp.Body = &cancelBody{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

type cancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelBody) Close() error {
	defer b.cancel()
	return b.ReadCloser.Close()
}

// usable 镜像的应答要状态码小于 400 才算可用。
func usable(resp *http.Response) bool { return resp.StatusCode < 400 }

func closeBody(resp *http.Response) {
	if resp != nil {
		resp.Body.Close()
	}
}

// certError 判断错误是否来自 TLS 证书校验：这类错误不该靠换地址绕过。
func certError(err error) bool {
	var verify *tls.CertificateVerificationError
	if errors.As(err, &verify) {
		return true
	}
	var unknown x509.UnknownAuthorityError
	if errors.As(err, &unknown) {
		return true
	}
	var host x509.HostnameError
	if errors.As(err, &host) {
		return true
	}
	var invalid x509.CertificateInvalidError
	return errors.As(err, &invalid)
}
