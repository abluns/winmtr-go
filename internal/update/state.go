// Package update 的界面状态与文案：更新检查/下载的纯逻辑，便于在 tests 下单测。
package update

import (
	"fmt"
	"strings"

	"github.com/abluns/winmtr-go/internal/params"
)

// Phase 是更新下载流程的阶段，空值表示当前没有进行中的下载。
type Phase string

const (
	PhaseIdle     Phase = ""
	PhaseDownload Phase = "download"
	PhaseVerify   Phase = "verify"
	PhaseApply    Phase = "apply"
)

// State 是一次更新检查/下载的完整状态。所有字段收在同一个可比较值里，
// 便于界面用信号承载并在变化时自动刷新。
type State struct {
	Phase      Phase
	Checking   bool
	Checked    bool
	Available  bool
	Err        string
	Latest     *Release
	Source     Source
	Cancelling bool
	Progress   int64
	Total      int64
}

// StatusText 页脚更新状态文案：检查中 / 下载中 / 失败 / 有新版本 / 已是最新。
func StatusText(s State) string {
	switch {
	case s.Checking:
		return "正在检查更新…"
	case s.Phase != PhaseIdle:
		return "正在下载更新…"
	case s.Err != "":
		return "检查更新失败"
	case s.Latest != nil && s.Available:
		latest, _ := ParseVersion(s.Latest.TagName)
		return fmt.Sprintf("发现新版本 %s，点击下载更新", latest.String())
	case s.Checked:
		return "已是最新版本"
	default:
		return "检查更新"
	}
}

// ProgressText 下载进度弹框状态行。
func ProgressText(s State) string {
	if s.Cancelling {
		return "正在取消更新…"
	}
	switch s.Phase {
	case PhaseDownload:
		if s.Total > 0 {
			return fmt.Sprintf("正在下载 %s / %s", FormatBytes(s.Progress), FormatBytes(s.Total))
		}
		return "正在下载新版安装包…"
	case PhaseVerify:
		return "正在校验 SHA256…"
	case PhaseApply:
		return "校验通过，正在关闭并安装…"
	default:
		return "准备更新…"
	}
}

// ProgressValue 进度条取值 0~1；总量未知时用 0。
func ProgressValue(s State) float64 {
	if s.Total <= 0 {
		return 0
	}
	return float64(s.Progress) / float64(s.Total)
}

// ResolveMirror 解析界面或配置中的 CDN 加速地址：留空或非法时回退默认镜像。
// 第二个返回值表示输入非空但无效。
func ResolveMirror(raw string) (string, bool) {
	if strings.TrimSpace(raw) == "" {
		return params.DefaultMirror, false
	}
	mirror, ok := ParseMirror(raw)
	if !ok {
		return params.DefaultMirror, true
	}
	return mirror, false
}

// FormatBytes 把字节数显示成 B/KB/MB/GB/TB，供更新进度与清理结果共用。
func FormatBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	value := float64(n)
	units := []string{"KB", "MB", "GB", "TB"}
	for _, unit := range units {
		value /= 1024
		if value < 1024 || unit == "TB" {
			return fmt.Sprintf("%.1f %s", value, unit)
		}
	}
	return fmt.Sprintf("%d B", n)
}
