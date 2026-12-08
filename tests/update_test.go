package tests

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abluns/winmtr-go/internal/update"
)

func TestParseVersionAndCompare(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"v0.1.0", "0.1.0"},
		{"0.2", "0.2"},
		{"release-1.2.3-beta", "1.2.3"},
		{"1.2.3.4", "1.2.3.4"},
	}
	for _, c := range cases {
		v, ok := update.ParseVersion(c.in)
		if !ok || v.String() != c.want {
			t.Fatalf("ParseVersion(%q) = %q, %v", c.in, v.String(), ok)
		}
	}
	if _, ok := update.ParseVersion("dev"); ok {
		t.Fatal("dev 不应解析出版本号")
	}

	v010, _ := update.ParseVersion("0.1.0")
	v020, _ := update.ParseVersion("v0.2.0")
	v0100, _ := update.ParseVersion("0.1")
	if v010.Compare(v020) != -1 || v020.Compare(v010) != 1 || v010.Compare(v0100) != 0 {
		t.Fatal("版本比较结果错误")
	}
}

func TestIsNewer(t *testing.T) {
	created := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	rel := func(tag string, at time.Time) *update.Release {
		return &update.Release{TagName: tag, CreatedAt: at}
	}

	if !update.IsNewer(rel("v0.2.0", created), "0.1.0", "", time.Time{}) {
		t.Fatal("更高版本号应提示更新")
	}
	if update.IsNewer(rel("v0.0.9", created), "0.1.0", "", time.Time{}) {
		t.Fatal("更低版本号不应提示更新")
	}
	// 本地构建与远程同版本时不应误报，即使远程创建时间更晚。
	if update.IsNewer(rel("v0.1.0", created), "0.1.0", "", time.Time{}) {
		t.Fatal("同版本本地构建不应提示更新")
	}
	// 同版本但确认从该 tag 安装过，且发行版重发（时间更晚）→ 提示。
	installedAt := created.Add(-time.Hour)
	if !update.IsNewer(rel("v0.1.0", created), "0.1.0", "v0.1.0", installedAt) {
		t.Fatal("同版本重发应提示更新")
	}
	if update.IsNewer(rel("v0.1.0", created), "0.1.0", "v0.1.0", created.Add(time.Hour)) {
		t.Fatal("已安装的版本不早于发行时间不应提示")
	}
}

func TestParseChecksum(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"sha256sum", "abc123  winmtr-go.exe\n", "abc123"},
		{"带星号", "abc123 *winmtr-go.exe\n", "abc123"},
		{"BSD", "SHA256 (winmtr-go.exe) = abc123\n", "abc123"},
		{"裸哈希", "abc123\n", "abc123"},
	}
	for _, c := range cases {
		// 用合法长度哈希替换占位，避免被正则拒绝。
		h := sha256.Sum256([]byte("x"))
		text := strings.ReplaceAll(c.text, "abc123", hex.EncodeToString(h[:]))
		want := strings.ReplaceAll(c.want, "abc123", hex.EncodeToString(h[:]))
		got, err := update.ParseChecksum(text, "winmtr-go.exe")
		if err != nil || got != want {
			t.Errorf("%s: ParseChecksum = %q, %v；期望 %q", c.name, got, err, want)
		}
	}
	if _, err := update.ParseChecksum("# 空文件\n", "winmtr-go.exe"); err == nil {
		t.Fatal("无哈希值应报错")
	}
}

func TestVerifySHA256(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "winmtr-go.exe")
	data := []byte("fake executable")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(data)
	want := hex.EncodeToString(h[:])
	if err := update.VerifySHA256(p, want); err != nil {
		t.Fatalf("正确哈希应通过：%v", err)
	}
	if err := update.VerifySHA256(p, strings.Repeat("0", 64)); err == nil {
		t.Fatal("错误哈希应失败")
	}
}

func TestLatestFromSourceBaseLocalServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"tag_name":"v0.2.0","name":"release","created_at":"2026-01-02T00:00:00Z","assets":[{"name":"winmtr-go.exe","browser_download_url":"http://example/winmtr-go.exe","type":"","digest":"sha256:","size":1}]}`)
	}))
	defer srv.Close()

	client := update.NewClient(nil)
	rel, err := client.LatestFromSourceBase(context.Background(), update.SourceGitCode, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if rel.TagName != "v0.2.0" {
		t.Fatalf("tag = %q", rel.TagName)
	}
	asset, err := rel.WindowsAsset()
	if err != nil || asset.Name != "winmtr-go.exe" {
		t.Fatalf("WindowsAsset = %+v, %v", asset, err)
	}

	// 仓库无发行版时返回 ErrNoRelease。
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv2.Close()
	if _, err := client.LatestFromSourceBase(context.Background(), update.SourceGitCode, srv2.URL); !errors.Is(err, update.ErrNoRelease) {
		t.Fatalf("无发行版应返回 ErrNoRelease，实际 %v", err)
	}
}

func TestDownloadAndChecksum(t *testing.T) {
	data := []byte("binary payload")
	h := sha256.Sum256(data)
	sum := hex.EncodeToString(h[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/winmtr-go.exe":
			_, _ = w.Write(data)
		case "/winmtr-go.exe.sha256":
			fmt.Fprintf(w, "%s  winmtr-go.exe\n", sum)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "winmtr-go.exe")
	var lastDone, lastTotal int64
	client := update.NewClient(nil)
	err := client.Download(context.Background(), srv.URL+"/winmtr-go.exe", dest, func(done, total int64) {
		lastDone, lastTotal = done, total
	})
	if err != nil {
		t.Fatal(err)
	}
	if lastDone != int64(len(data)) || lastTotal != int64(len(data)) {
		t.Fatalf("进度回调 = %d/%d", lastDone, lastTotal)
	}
	if err := update.VerifySHA256(dest, sum); err != nil {
		t.Fatal(err)
	}

	text, err := client.FetchText(context.Background(), srv.URL+"/winmtr-go.exe.sha256", 1<<10)
	if err != nil {
		t.Fatal(err)
	}
	got, err := update.ParseChecksum(text, "winmtr-go.exe")
	if err != nil || got != sum {
		t.Fatalf("ParseChecksum = %q, %v", got, err)
	}
}

func TestParseMirrors(t *testing.T) {
	cases := []struct {
		in      string
		want    []string
		dropped int
	}{
		{"", nil, 0},
		{"https://ghfast.top/", []string{"https://ghfast.top/"}, 0},
		{"https://ghfast.top", []string{"https://ghfast.top/"}, 0},
		{"https://a.example/ , https://b.example/gh-proxy", []string{"https://a.example/", "https://b.example/gh-proxy/"}, 0},
		{"http://a.example/, https://b.example/", []string{"https://b.example/"}, 1},
		{"not a url", nil, 3},
	}
	for _, c := range cases {
		got, dropped := update.ParseMirrors(c.in)
		if len(got) != len(c.want) {
			t.Errorf("ParseMirrors(%q) = %v，期望 %v", c.in, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("ParseMirrors(%q)[%d] = %q，期望 %q", c.in, i, got[i], c.want[i])
			}
		}
		if dropped != c.dropped {
			t.Errorf("ParseMirrors(%q) 忽略 %d 项，期望 %d", c.in, dropped, c.dropped)
		}
	}
}
