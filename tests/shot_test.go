//go:build windows

// 离屏界面快照：作为测试运行，默认跳过（go test ./... 不受影响）。
//
//	WINMTR_SHOT_DIR=../shots go test ./tests -run TestShot -v
//
// 走 MyGo 的 ui.Render（无窗口内存渲染），得到与窗口内一致的像素；用于
// 界面评审与回归自查。toast 由窗口层托管，离屏单帧抓不到，不在快照内。
package tests

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/abluns/winmtr-go/internal/params"
	winui "github.com/abluns/winmtr-go/internal/ui"
)

// TestShot 生成三张界面快照：空状态 / 运行中 / 选项对话框。
// 设置 WINMTR_SHOT_DIR 才运行（相对路径以 tests/ 为基准）。
func TestShot(t *testing.T) {
	dir := os.Getenv("WINMTR_SHOT_DIR")
	if dir == "" {
		t.Skip("设置 WINMTR_SHOT_DIR 后才会生成界面快照")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	png, err := os.ReadFile(filepath.Join("..", "assets", "icon.png"))
	if err != nil {
		t.Fatal(err)
	}

	a := winui.NewApp()
	a.Logo = winui.DecodeLogo(png)
	a.Refresh() // 取默认配置，否则页脚的间隔/包大小会显示为 0

	renderShot(t, a, filepath.Join(dir, "mygo-empty.png"))

	a.SetTarget("1.1.1.1")
	if err := a.StartSync("1.1.1.1"); err != nil {
		t.Fatal(err)
	}
	defer a.StopEngine()
	time.Sleep(7 * time.Second) // 采集几轮探测数据
	a.Refresh()
	renderShot(t, a, filepath.Join(dir, "mygo-run.png"))

	a.OpenOptions()
	renderShot(t, a, filepath.Join(dir, "mygo-options.png"))
}

// renderShot 离屏渲染一帧并写出 PNG
func renderShot(t *testing.T, a *winui.App, path string) {
	t.Helper()
	img := mygoui.Render(a.View, params.WinWidth, params.WinHeight, 1)
	if img == nil {
		t.Fatal("离屏渲染失败")
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	t.Logf("快照已生成: %s", path)
}
