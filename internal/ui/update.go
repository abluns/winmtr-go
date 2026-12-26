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

// updatePhase 是更新下载流程的阶段，空值表示当前没有进行中的下载。
type updatePhase string

const (
	updatePhaseIdle     updatePhase = ""
	updatePhaseDownload updatePhase = "download"
	updatePhaseVerify   updatePhase = "verify"
	updatePhaseApply    updatePhase = "apply"
)

// updateState 是一次更新检查/下载的完整状态。
type updateState struct {
	phase      updatePhase
	checking   bool
	checked    bool
	available  bool
	err        string
	latest     *update.Release
	source     update.Source
	cancelling bool
	progress   int64
	total      int64
}

// editUpdate 原地修改更新状态；调用方负责在修改后请求重绘。
func (a *App) editUpdate(fn func(*updateState)) {
	fn(&a.uState)
}

// CheckUpdate 点击页脚状态时查询最新发行版。冷却期内重复点击不发起请求，
// 只弹出一条带剩余秒数的 toast 提示（每次点击刷新），状态文字保持不变。
func (a *App) CheckUpdate() {
	state := a.uState
	if state.checking || state.phase != updatePhaseIdle || a.win == nil {
		return
	}
	if remain := params.UpdateCheckCooldown - time.Since(a.updateLastCheck); remain > 0 {
		secs := int((remain + time.Second - 1) / time.Second)
		a.showToast(updateCooldownTipID, "请稍后再试", fmt.Sprintf("刚检查过更新，剩余 %d 秒", secs), false)
		return
	}
	a.updateLastCheck = time.Now()
	src := a.updateSource
	a.updateCheckGen++
	gen := a.updateCheckGen
	ctx, cancel := context.WithCancel(context.Background())
	a.updateCheckCancel = cancel
	a.editUpdate(func(s *updateState) {
		s.checking = true
		s.err = ""
	})
	a.win.Invalidate()
	win := a.win
	go func() {
		defer cancel()
		ctx, timeoutCancel := context.WithTimeout(ctx, params.UpdateCheckTimeout)
		defer timeoutCancel()
		rel, err := a.updates.LatestFromSource(ctx, src)
		win.Update(func() {
			// 检查期间用户切换了更新源或重新发起检查，旧结果直接丢弃。
			if gen != a.updateCheckGen || src != a.updateSource {
				return
			}
			a.updateCheckCancel = nil
			toastTitle, toastMessage := "", ""
			a.editUpdate(func(s *updateState) {
				s.checking = false
				s.checked = true
				s.latest = nil
				s.source = src
				s.available = false
				switch {
				case errors.Is(err, update.ErrNoRelease):
					// 来源暂无发行版时按已是最新处理，不展示仓库状态文案。
					toastTitle, toastMessage = "已是最新版本", "当前版本 v"+params.AppVersion+" 已是最新"
				case err != nil:
					s.err = "检查更新失败（" + update.SourceName(src) + "）：" + err.Error()
				default:
					s.latest = rel
					installedAt, _ := time.Parse(time.RFC3339, a.installedReleaseAt)
					s.available = update.IsNewer(rel, params.AppVersion, a.installedRelease, installedAt)
					if !s.available {
						toastTitle, toastMessage = "已是最新版本", "当前版本 v"+params.AppVersion+" 已是最新"
					}
				}
			})
			if toastTitle != "" {
				a.showToast("update-result", toastTitle, toastMessage, false)
			}
			a.win.Invalidate()
		})
	}()
}

// updateStatusText 页脚更新状态文案：检查中 / 下载中 / 失败 / 有新版本 / 已是最新。
func updateStatusText(s updateState) string {
	switch {
	case s.checking:
		return "正在检查更新…"
	case s.phase != updatePhaseIdle:
		return "正在下载更新…"
	case s.err != "":
		return "检查更新失败"
	case s.latest != nil && s.available:
		latest, _ := update.ParseVersion(s.latest.TagName)
		return fmt.Sprintf("发现新版本 %s，点击下载更新", latest.String())
	case s.checked:
		return "已是最新版本"
	default:
		return "检查更新"
	}
}

// updateStatusColor 状态文字配色：异常红、有新版本强调色、其余次要色。
func updateStatusColor(t *mygoui.Theme, s updateState) mygoui.Color {
	switch {
	case s.err != "":
		return t.Danger
	case s.latest != nil && s.available:
		return t.Accent
	default:
		return t.TextMuted
	}
}

// onUpdateStatus 点击页脚状态文字：有更新则弹确认框，否则重新检查。
func (a *App) onUpdateStatus() {
	state := a.uState
	if state.checking || state.phase != updatePhaseIdle {
		return
	}
	if state.available && state.latest != nil {
		a.askUpdate = true
		return
	}
	a.CheckUpdate()
}

// titleOfUpdate 更新确认框与进度框标题。
func titleOfUpdate(rel *update.Release) string {
	if rel == nil {
		return "更新软件"
	}
	if v, ok := update.ParseVersion(rel.TagName); ok {
		return "更新到 " + v.String()
	}
	return "更新软件"
}

// beginUpdateDownload 下载发行版 exe 到临时目录并校验 SHA256。
// 校验通过后关闭当前程序，由更新辅助进程覆盖 exe 并重启。
func (a *App) beginUpdateDownload() {
	state := a.uState
	rel := state.latest
	if rel == nil || !state.available || a.win == nil {
		return
	}
	exeAsset, err := rel.WindowsAsset()
	if err != nil {
		a.showToast("", "无法更新", err.Error(), true)
		return
	}
	if _, ok := exeAsset.SHA256(); !ok {
		if _, err := rel.ChecksumAsset(exeAsset.Name); err != nil {
			a.showToast("", "无法更新", err.Error()+"。发行版需附带 winmtr-go.exe.sha256", true)
			return
		}
	}

	dir, err := os.MkdirTemp("", "winmtr-go-update-")
	if err != nil {
		a.showToast("", "更新失败", "创建临时目录失败："+err.Error(), true)
		return
	}
	dest := filepath.Join(dir, filepath.Base(exeAsset.Name))

	ctx, cancel := context.WithCancel(context.Background())
	a.updateCancel = cancel
	a.editUpdate(func(s *updateState) {
		s.phase = updatePhaseDownload
		s.cancelling = false
		s.progress, s.total = 0, 0
	})
	a.updateDlgOpen = true
	a.win.Invalidate()
	win := a.win
	go func() {
		want, err := a.updates.Checksum(ctx, rel, exeAsset)
		if err == nil && ctx.Err() != nil {
			err = ctx.Err()
		}
		if err == nil {
			err = a.updates.Download(ctx, exeAsset.URL, dest, func(done, total int64) {
				win.Update(func() {
					a.editUpdate(func(s *updateState) {
						s.progress, s.total = done, total
					})
					a.win.Invalidate()
				})
			})
		}
		if err == nil && ctx.Err() != nil {
			err = ctx.Err()
		}
		if err == nil {
			win.Update(func() {
				a.editUpdate(func(s *updateState) { s.phase = updatePhaseVerify })
				a.win.Invalidate()
			})
			err = update.VerifySHA256(dest, want)
		}
		if err == nil && ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil {
			win.Update(func() {
				a.resetUpdateState()
				_ = os.RemoveAll(dir)
				if errors.Is(err, context.Canceled) {
					a.showToast("", "已取消更新", "下载已取消，未改动程序", false)
				} else {
					a.showToast("", "更新失败", err.Error(), true)
				}
			})
			return
		}
		win.Update(func() {
			a.editUpdate(func(s *updateState) { s.phase = updatePhaseApply })
			a.win.Invalidate()
		})
		time.Sleep(600 * time.Millisecond) // 让界面显示「正在安装」
		win.Update(func() { a.applyDownloadedUpdate(rel, dest) })
	}()
}

// applyDownloadedUpdate 启动更新辅助进程并退出当前程序。
func (a *App) applyDownloadedUpdate(rel *update.Release, newExe string) {
	exe, err := os.Executable()
	if err != nil {
		a.resetUpdateState()
		a.showToast("", "安装更新失败", err.Error()+"\n新版已下载到："+newExe, true)
		return
	}
	releasedAt := ""
	if !rel.CreatedAt.IsZero() {
		releasedAt = rel.CreatedAt.Format(time.RFC3339)
	}
	if err := apply.LaunchApply(newExe, exe, rel.TagName, releasedAt); err != nil {
		a.resetUpdateState()
		a.showToast("", "安装更新失败", err.Error()+"\n新版已下载到："+newExe, true)
		return
	}
	// 辅助进程随后覆盖 exe 并重启；当前进程退出后它才能替换文件。
	mygo.App.Quit()
}

// cancelUpdate 请求取消下载，已下载部分随临时目录删除。
func (a *App) cancelUpdate() {
	if a.updateCancel == nil || a.uState.cancelling {
		return
	}
	a.editUpdate(func(s *updateState) { s.cancelling = true })
	a.updateCancel()
	a.win.Invalidate()
}

// resetUpdateState 清理下载态。先清空 phase 再关弹框，避免拒绝关闭的 Modal
// 把正在关闭的进度框重新打开。
func (a *App) resetUpdateState() {
	a.editUpdate(func(s *updateState) {
		s.phase = updatePhaseIdle
		s.cancelling = false
		s.progress, s.total = 0, 0
	})
	if a.updateCancel != nil {
		a.updateCancel()
		a.updateCancel = nil
	}
	a.updateDlgOpen = false
	if a.win != nil {
		a.win.Invalidate()
	}
}

// updateProgressText 下载进度弹框状态行。
func updateProgressText(s updateState) string {
	if s.cancelling {
		return "正在取消更新…"
	}
	switch s.phase {
	case updatePhaseDownload:
		if s.total > 0 {
			return fmt.Sprintf("正在下载 %s / %s", formatBytes(s.progress), formatBytes(s.total))
		}
		return "正在下载新版安装包…"
	case updatePhaseVerify:
		return "正在校验 SHA256…"
	case updatePhaseApply:
		return "校验通过，正在关闭并安装…"
	default:
		return "准备更新…"
	}
}

// updateProgressValue 进度条取值 0~1；总量未知时用 0。
func updateProgressValue(s updateState) float64 {
	if s.total <= 0 {
		return 0
	}
	return float64(s.progress) / float64(s.total)
}

// formatBytes 把字节数转成易读大小。
func formatBytes(n int64) string {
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
