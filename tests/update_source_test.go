//go:build windows

package tests

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abluns/winmtr-go/internal/update"
)

func releaseJSON() string {
	return `{
		"tag_name": "v0.2.3",
		"name": "v0.2.3",
		"prerelease": false,
		"created_at": "2026-12-07T08:46:44Z",
		"assets": [
			{"name": "winmtr-go.exe", "browser_download_url": "https://example.com/winmtr-go.exe",
			 "size": 1024, "digest": "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}
		]
	}`
}

func TestSourcesAndNormalize(t *testing.T) {
	want := []update.Source{update.SourceGitHub, update.SourceGitCode}
	got := update.Sources()
	if len(got) != len(want) {
		t.Fatalf("Sources() = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Sources()[%d] = %s，期望 %s", i, got[i], want[i])
		}
	}
	if update.SourceName(update.SourceGitCode) != "GitCode" {
		t.Fatalf("SourceName(GitCode) = %q", update.SourceName(update.SourceGitCode))
	}
	cases := map[string]update.Source{
		"":        update.SourceGitHub,
		"GITHUB":  update.SourceGitHub,
		"gitcode": update.SourceGitCode,
		"unknown": update.SourceGitHub,
	}
	for in, want := range cases {
		if got := update.NormalizeSource(in); got != want {
			t.Fatalf("NormalizeSource(%q) = %s，期望 %s", in, got, want)
		}
	}
}

func TestLatestFromGitCodeAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/abluns/winmtr-go/releases/latest" {
			t.Errorf("请求路径 = %q", r.URL.Path)
		}
		if r.URL.RawQuery != "type=latest" {
			t.Errorf("查询参数 = %q，期望 type=latest", r.URL.RawQuery)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q，期望 application/json", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(releaseJSON()))
	}))
	defer srv.Close()

	rel, err := update.NewClient("").LatestFromSourceBase(context.Background(), update.SourceGitCode, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := rel.WindowsAsset()
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := exe.SHA256(); !ok || got != strings.Repeat("d", 64) {
		t.Fatalf("digest 解析失败: %q, %v", got, ok)
	}
}

func TestLatestFromGitHubManifest(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path != "/abluns/winmtr-go/releases/latest/download/latest.json" {
			t.Errorf("请求路径 = %q", r.URL.Path)
		}
		if r.URL.RawQuery != "" {
			t.Errorf("查询参数 = %q，期望为空", r.URL.RawQuery)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q，期望 application/json", got)
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("不应发送 Authorization，实际 %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"0.2.8","tag":"v0.2.8","published_at":"2026-12-25T14:26:52Z","notes":"更新说明","assets":{"windows-amd64":{"name":"winmtr-go.exe","url":"http://` + r.Host + `/abluns/winmtr-go/releases/download/v0.2.8/winmtr-go.exe","size":14771712,"sha256":"` + sha + `"}}}`))
	}))
	defer srv.Close()

	rel, err := update.NewClient("").LatestFromSourceBase(context.Background(), update.SourceGitHub, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if hits != 1 {
		t.Fatalf("请求次数 = %d，期望 1", hits)
	}
	if rel.TagName != "v0.2.8" || rel.Name != "0.2.8" {
		t.Fatalf("tag = %q，name = %q", rel.TagName, rel.Name)
	}
	if rel.CreatedAt.IsZero() || rel.Body != "更新说明" {
		t.Fatalf("createdAt = %v，body = %q", rel.CreatedAt, rel.Body)
	}
	if len(rel.Assets) != 1 {
		t.Fatalf("附件数 = %d，期望 1", len(rel.Assets))
	}
	wantURL := srv.URL + "/abluns/winmtr-go/releases/download/v0.2.8/winmtr-go.exe"
	if rel.Assets[0].Name != "winmtr-go.exe" || rel.Assets[0].URL != wantURL || rel.Assets[0].Size != 14771712 {
		t.Errorf("exe 附件 = %+v", rel.Assets[0])
	}
	if got, ok := rel.Assets[0].SHA256(); !ok || got != sha {
		t.Errorf("SHA256 = %q, %v，期望 %q", got, ok, sha)
	}
}

func TestLatestFromGitHubNoRelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	_, err := update.NewClient("").LatestFromSourceBase(context.Background(), update.SourceGitHub, srv.URL)
	if !errors.Is(err, update.ErrNoRelease) {
		t.Fatalf("无发行版应返回 ErrNoRelease，实际 %v", err)
	}
}

func TestLatestFromGitHubBadManifest(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"非 JSON 内容", "not json"},
		{"缺少附件", `{"version":"0.2.8","tag":"v0.2.8","assets":{}}`},
		{"缺少校验值", `{"version":"0.2.8","tag":"v0.2.8","assets":{"windows-amd64":{"name":"winmtr-go.exe","url":"https://example.com/winmtr-go.exe","sha256":"bad"}}}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()
			_, err := update.NewClient("").LatestFromSourceBase(context.Background(), update.SourceGitHub, srv.URL)
			if err == nil {
				t.Fatal("无效更新清单应报错")
			}
		})
	}
}
