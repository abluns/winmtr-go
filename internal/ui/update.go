//go:build windows

// 更新检查：点击页脚状态手动检查发行版（GitHub / GitCode 按选项设置，默认
// GitHub）并展示状态（30 秒冷却，不在启动时自动检查，避免用户量上来后频繁请求
// 触发接口限流）；有更新时下载、校验 SHA256，交给辅助进程覆盖 exe 并重启。
// 网络请求一律在后台 goroutine，结果经 win.Update 回主线程，界面状态只在主线程读写。
package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"

	"github.com/abluns/winmtr-go/internal/apply"
	"github.com/abluns/winmtr-go/internal/params"
	"github.com/abluns/winmtr-go/internal/update"
)

// updateCooldownTipID 冷却提示的 toast ID：固定不变，连续点击时原位刷新剩余
// 秒数并重新计时，不叠出多条提示。
const updateCooldownTipID = "update-cooldown"

// CheckUpdate 点击页脚状态时查询最新发行版。冷却期内重复点击不发起请求，
// 只弹出一条带剩余秒数的 toast 提示（每次点击刷新），状态文字保持不变。
func (a *App) CheckUpdate() {
	if a.updateChecking || a.win == nil {
		return
	}
	if remain := params.UpdateCheckCooldown - time.Since(a.updateLastCheck); remain > 0 {
		secs := int((remain + time.Second - 1) / time.Second)
		a.showToast(updateCooldownTipID, fmt.Sprintf("刚检查过，请稍后再试（剩余 %d 秒）", secs))
		return
	}
	a.updateLastCheck = time.Now()
	src := a.updateSource
	a.updateChecking = true
	a.updateErr = ""
	a.win.Invalidate()
	win := a.win
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), params.UpdateCheckTimeout)
		defer cancel()
		rel, err := a.updates.LatestFromSource(ctx, src)
		win.Update(func() {
			a.updateChecking = false
			// 检查期间用户在选项里切换了来源，旧来源的结果直接丢弃。
			if src != a.updateSource {
				return
			}
			a.updateChecked = true
			a.latestRelease = nil
			a.latestSource = src
			a.updateAvailable = false
			a.updateNoRelease = false
			switch {
			case errors.Is(err, update.ErrNoRelease):
				a.updateNoRelease = true
			case err != nil:
				a.updateErr = "检查更新失败（" + update.SourceName(src) + "）：" + err.Error()
			default:
				a.latestRelease = rel
				installedAt, _ := time.Parse(time.RFC3339, a.installedReleaseAt)
				a.updateAvailable = update.IsNewer(rel, params.AppVersion, a.installedRelease, installedAt)
			}
			a.win.Invalidate()
		})
	}()
}

// updateStatusText 页脚更新状态文案：检查中 / 失败 / 无发行版 / 有新版本 / 已是最新。
func (a *App) updateStatusText() string {
	switch {
	case a.updateChecking:
		return "正在检查更新…"
	case a.updateDownloading:
		return "正在下载更新…"
	case a.updateErr != "":
		return "检查更新失败"
	case a.updateNoRelease:
		return "仓库还没有发布版本"
	case a.latestRelease != nil && a.updateAvailable:
		latest, _ := update.ParseVersion(a.latestRelease.TagName)
		return fmt.Sprintf("发现新版本 %s，点击下载更新", latest.String())
	case a.updateChecked:
		return "已是最新版本"
	default:
		return "检查更新"
	}
}

// updateStatusColor 状态文字配色：异常红、有新版本强调色、其余次要色。
func (a *App) updateStatusColor(t *mygoui.Theme) mygoui.Color {
	switch {
	case a.updateErr != "":
		return t.Danger
	case a.latestRelease != nil && a.updateAvailable:
		return t.Accent
	default:
		return t.TextMuted
	}
}

// onUpdateStatus 点击页脚状态文字：有更新则弹确认框，否则重新检查。
func (a *App) onUpdateStatus() {
	if a.updateChecking || a.updateDownloading {
		return
	}
	if a.updateAvailable {
		a.askUpdate = true
		return
	}
	a.CheckUpdate()
}

// beginUpdateDownload 下载发行版 exe 到临时目录并校验 SHA256。
// 校验通过后关闭当前程序，由更新辅助进程覆盖 exe 并重启。
func (a *App) beginUpdateDownload() {
	rel := a.latestRelease
	if rel == nil || !a.updateAvailable || a.win == nil {
		return
	}
	exeAsset, err := rel.WindowsAsset()
	if err != nil {
		a.show("无法更新：" + err.Error())
		return
	}
	if _, ok := exeAsset.SHA256(); !ok {
		if _, err := rel.ChecksumAsset(exeAsset.Name); err != nil {
			a.show("无法更新：" + err.Error() + "。请发布者附带 winmtr-go.exe.sha256")
			return
		}
	}

	dir, err := os.MkdirTemp("", "winmtr-go-update-")
	if err != nil {
		a.show("更新失败：创建临时目录失败：" + err.Error())
		return
	}
	dest := filepath.Join(dir, filepath.Base(exeAsset.Name))

	ctx, cancel := context.WithCancel(context.Background())
	a.updateCancel = cancel
	a.updateCancelling = false
	a.updateDownloading = true
	a.updateDlgOpen = true
	a.updatePhase = "download"
	a.updateProg, a.updateTotal = 0, 0
	win := a.win
	go func() {
		want, err := a.updates.Checksum(ctx, rel, exeAsset)
		if err == nil {
			err = a.updates.Download(ctx, exeAsset.URL, dest, func(done, total int64) {
				win.Update(func() {
					a.updateProg, a.updateTotal = done, total
					a.win.Invalidate()
				})
			})
		}
		if err == nil {
			win.Update(func() { a.updatePhase = "verify"; a.win.Invalidate() })
			err = update.VerifySHA256(dest, want)
		}
		if err != nil {
			win.Update(func() {
				a.resetUpdateState()
				_ = os.RemoveAll(dir)
				if errors.Is(err, context.Canceled) {
					a.show("已取消更新")
				} else {
					a.show("更新失败：" + err.Error())
				}
			})
			return
		}
		win.Update(func() { a.updatePhase = "apply"; a.win.Invalidate() })
		time.Sleep(600 * time.Millisecond) // 让界面显示「正在安装」
		win.Update(func() { a.applyDownloadedUpdate(rel, dest) })
	}()
}

// applyDownloadedUpdate 启动更新辅助进程并退出当前程序。
func (a *App) applyDownloadedUpdate(rel *update.Release, newExe string) {
	exe, err := os.Executable()
	if err != nil {
		a.resetUpdateState()
		a.show("安装更新失败：" + err.Error() + "\n新版已下载到：" + newExe)
		return
	}
	releasedAt := ""
	if !rel.CreatedAt.IsZero() {
		releasedAt = rel.CreatedAt.Format(time.RFC3339)
	}
	if err := apply.LaunchApply(newExe, exe, rel.TagName, releasedAt); err != nil {
		a.resetUpdateState()
		a.show("安装更新失败：" + err.Error() + "\n新版已下载到：" + newExe)
		return
	}
	// 辅助进程随后覆盖 exe 并重启；当前进程退出后它才能替换文件。
	mygo.App.Quit()
}

// cancelUpdate 请求取消下载，已下载部分随临时目录删除。
func (a *App) cancelUpdate() {
	if a.updateCancel == nil || a.updateCancelling {
		return
	}
	a.updateCancelling = true
	a.updateCancel()
	a.win.Invalidate()
}

// resetUpdateState 清理下载态。
func (a *App) resetUpdateState() {
	a.updateDownloading = false
	a.updateDlgOpen = false
	a.updatePhase = ""
	a.updateCancel = nil
	a.updateCancelling = false
}

// updateProgressText 下载进度弹框状态行。
func (a *App) updateProgressText() string {
	if a.updateCancelling {
		return "正在取消更新…"
	}
	switch a.updatePhase {
	case "download":
		if a.updateTotal > 0 {
			return fmt.Sprintf("正在下载 %s / %s", formatBytes(a.updateProg), formatBytes(a.updateTotal))
		}
		return "正在下载新版安装包…"
	case "verify":
		return "正在校验 SHA256…"
	case "apply":
		return "校验通过，正在关闭并安装…"
	default:
		return "准备更新…"
	}
}

// updateProgressValue 进度条取值 0~1；总量未知时用 0。
func (a *App) updateProgressValue() float64 {
	if a.updateTotal <= 0 {
		return 0
	}
	return float64(a.updateProg) / float64(a.updateTotal)
}

// formatBytes 把字节数转成易读大小。
func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return strconv.FormatInt(n, 10) + " B"
	}
	v := float64(n)
	for _, suffix := range []string{"KB", "MB", "GB"} {
		v /= unit
		if v < unit {
			return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.1f", v), "0"), ".") + " " + suffix
		}
	}
	return fmt.Sprintf("%.1f TB", v/unit)
}
