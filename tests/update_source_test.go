//go:build windows

package tests

import (
	"context"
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

func TestLatestFromSourceRequest(t *testing.T) {
	cases := []struct {
		source update.Source
		path   string
		query  string
		accept string
	}{
		{update.SourceGitHub, "/repos/abluns/winmtr-go/releases/latest", "", "application/json"},
		{update.SourceGitCode, "/repos/abluns/winmtr-go/releases/latest", "type=latest", "application/json"},
	}
	for _, c := range cases {
		t.Run(string(c.source), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != c.path {
					t.Errorf("请求路径 = %q，期望 %q", r.URL.Path, c.path)
				}
				if r.URL.RawQuery != c.query {
					t.Errorf("查询参数 = %q，期望 %q", r.URL.RawQuery, c.query)
				}
				if got := r.Header.Get("Accept"); got != c.accept {
					t.Errorf("Accept = %q，期望 %q", got, c.accept)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(releaseJSON()))
			}))
			defer srv.Close()

			rel, err := update.NewClient(nil).LatestFromSourceBase(context.Background(), c.source, srv.URL)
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
		})
	}
}

func TestGitHubAuthHeader(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "secret-token")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret-token" {
			t.Errorf("Authorization = %q", got)
		}
		_, _ = w.Write([]byte(releaseJSON()))
	}))
	defer srv.Close()

	if _, err := update.NewClient(nil).LatestFromSourceBase(context.Background(), update.SourceGitHub, srv.URL); err != nil {
		t.Fatal(err)
	}
}
