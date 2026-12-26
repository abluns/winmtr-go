//go:build windows

package tests

import (
	"testing"

	"github.com/abluns/winmtr-go/internal/params"
	"github.com/abluns/winmtr-go/internal/update"
)

func TestUpdateStatusText(t *testing.T) {
	rel := &update.Release{TagName: "v0.2.9"}
	cases := []struct {
		name  string
		state update.State
		want  string
	}{
		{"idle", update.State{}, "检查更新"},
		{"checking", update.State{Checking: true}, "正在检查更新…"},
		{"downloading", update.State{Phase: update.PhaseDownload}, "正在下载更新…"},
		{"failed", update.State{Err: "boom", Checked: true}, "检查更新失败"},
		{"available", update.State{Available: true, Latest: rel, Checked: true}, "发现新版本 0.2.9，点击下载更新"},
		{"latest", update.State{Checked: true}, "已是最新版本"},
	}
	for _, tc := range cases {
		if got := update.StatusText(tc.state); got != tc.want {
			t.Errorf("%s: update.StatusText = %q，期望 %q", tc.name, got, tc.want)
		}
	}
}

func TestUpdateProgress(t *testing.T) {
	states := []update.State{
		{Phase: update.PhaseVerify},
		{Phase: update.PhaseApply},
		{Phase: update.PhaseDownload, Cancelling: true},
		{Phase: update.PhaseDownload, Progress: 512, Total: 1024},
	}
	wants := []string{"正在校验 SHA256…", "校验通过，正在关闭并安装…", "正在取消更新…", "正在下载 512 B / 1.0 KB"}
	for i, state := range states {
		if got := update.ProgressText(state); got != wants[i] {
			t.Errorf("states[%d] update.ProgressText = %q，期望 %q", i, got, wants[i])
		}
	}
	if got := update.ProgressValue(update.State{Progress: 512, Total: 1024}); got != 0.5 {
		t.Errorf("update.ProgressValue = %v，期望 0.5", got)
	}
	if got := update.ProgressValue(update.State{}); got != 0 {
		t.Errorf("总量未知时进度 = %v，期望 0", got)
	}
}

func TestResolveMirrorFallsBackToDefault(t *testing.T) {
	for _, raw := range []string{"", "   "} {
		got, invalid := update.ResolveMirror(raw)
		if got != params.DefaultMirror || invalid {
			t.Errorf("update.ResolveMirror(%q) = %q, %v，期望默认镜像且不算无效", raw, got, invalid)
		}
	}
	for _, raw := range []string{"not-a-url", "http://insecure.example.com/", "https://a.example.com/,https://b.example.com/"} {
		got, invalid := update.ResolveMirror(raw)
		if got != params.DefaultMirror || !invalid {
			t.Errorf("update.ResolveMirror(%q) = %q, %v，期望回退默认并报告无效", raw, got, invalid)
		}
	}
	if got, invalid := update.ResolveMirror("https://m1.example.com"); got != "https://m1.example.com/" || invalid {
		t.Errorf("update.ResolveMirror 自定义地址 = %q, %v", got, invalid)
	}
}
