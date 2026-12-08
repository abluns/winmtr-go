//go:build windows

// 界面黑盒回归：MyGo ui.Tester 无窗口运行视图，只经导出 API 与可见文本
// 断言，不镜像内部状态。
package tests

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/abluns/winmtr-go/internal/engine"
	"github.com/abluns/winmtr-go/internal/params"
	winui "github.com/abluns/winmtr-go/internal/ui"
	"github.com/abluns/winmtr-go/internal/update"
)

// newTestApp 构造离屏 App：配置指向临时目录，不读写真实 %AppData%
func newTestApp(t *testing.T) *winui.App {
	t.Helper()
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("Home", t.TempDir())
	a := winui.NewApp()
	return a
}

// optsOpen 选项对话框是否打开：表单标签只出现在选项对话框内
func optsOpen(tt *ui.Tester) bool { return tt.HasText("间隔（秒）：") }

func TestViewRendersTitleAndButtons(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, params.WinWidth, params.WinHeight)
	for _, txt := range []string{"WinMTR", "选项", "复制", "导出", "重置", "采用 Go + MyGo 开发", "检查更新"} {
		if !tt.HasText(txt) {
			t.Errorf("view should show %q, texts: %v", txt, tt.Texts())
		}
	}
	// 停止状态不常驻状态文字（结束提示走原生 toast）
	if tt.HasText("已停止") {
		t.Errorf("stopped view should not pin a status text, texts: %v", tt.Texts())
	}
	// 无窗口环境下点击更新入口不应崩（win 为 nil 时静默不检查）。
	if err := tt.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
}

func TestOptionsSaveKeepsConfigAndCancelCloses(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, params.WinWidth, params.WinHeight)
	if err := tt.Click("选项"); err != nil {
		t.Fatal(err)
	}
	if !optsOpen(tt) {
		t.Fatal("options dialog should open")
	}
	// 直接保存：回填的默认值必须原样落进引擎（回填坏值会被校验拦下弹 toast）
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if optsOpen(tt) {
		t.Error("save should close the dialog")
	}
	if !tt.HasText("选项已保存") {
		t.Errorf("expected saved toast, texts: %v", tt.Texts())
	}
	c := a.Engine().GetConfig()
	if c.IntervalMS != 1000 || c.Size != 64 || c.MaxRows != 30 || !c.Resolve {
		t.Errorf("config changed after saving defaults: %+v", c)
	}

	if err := tt.Click("选项"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if optsOpen(tt) {
		t.Error("cancel should close the dialog")
	}
}

func TestOptionsUpdateSourcePersists(t *testing.T) {
	a := newTestApp(t)
	if got := a.UpdateSource(); got != update.SourceGitHub {
		t.Fatalf("默认更新源 = %s，期望 GitHub", got)
	}
	tt := ui.NewTester(a.View, params.WinWidth, params.WinHeight)
	if err := tt.Click("选项"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("更新源：") {
		t.Fatalf("选项对话框应显示更新源，texts: %v", tt.Texts())
	}
	if err := tt.Click("GitCode"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if got := a.UpdateSource(); got != update.SourceGitCode {
		t.Fatalf("保存后更新源 = %s，期望 GitCode", got)
	}
	// 重新构造 App 验证落盘回填。
	if got := winui.NewApp().UpdateSource(); got != update.SourceGitCode {
		t.Fatalf("重启后更新源 = %s，期望 GitCode", got)
	}
}

func TestMirrorFieldOnlyForGitHub(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, params.WinWidth, params.WinHeight)
	if err := tt.Click("选项"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("CDN加速镜像：") {
		t.Fatalf("GitHub 源应显示 CDN 加速镜像，texts: %v", tt.Texts())
	}
	if err := tt.Click("GitCode"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("CDN加速镜像：") {
		t.Fatalf("GitCode 源不应显示 CDN 加速镜像，texts: %v", tt.Texts())
	}
	if err := tt.Click("GitHub"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("CDN加速镜像：") {
		t.Fatalf("切回 GitHub 后应重新显示 CDN 加速镜像，texts: %v", tt.Texts())
	}
}

func TestApplyOptionsInterval(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, params.WinWidth, params.WinHeight)
	if err := tt.Click("选项"); err != nil {
		t.Fatal(err)
	}
	// 点击表单标签聚焦原生数字输入；越界值由 DecimalInput 拦下，不回写绑定值
	if err := tt.Click("间隔（秒）："); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("99")
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if optsOpen(tt) {
		t.Error("save should close the dialog")
	}
	if c := a.Engine().GetConfig(); c.IntervalMS != 1000 {
		t.Errorf("out-of-range input changed IntervalMS = %d, want 1000", c.IntervalMS)
	}

	// 合法值走保存路径
	if err := tt.Click("选项"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("间隔（秒）："); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("0.15")
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if optsOpen(tt) || !tt.HasText("选项已保存") {
		t.Error("valid input should save and close")
	}
	if c := a.Engine().GetConfig(); c.IntervalMS != 150 {
		t.Errorf("IntervalMS = %d, want 150", c.IntervalMS)
	}
}

func TestEscapeClosesDialogs(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, params.WinWidth, params.WinHeight)
	if err := tt.Click("选项"); err != nil {
		t.Fatal(err)
	}
	if !optsOpen(tt) {
		t.Fatal("dialog should be open")
	}
	tt.Key(0, ui.KeyEscape)
	if optsOpen(tt) {
		t.Error("escape should close the dialog")
	}
}

func TestCopyEmptyShowsToast(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, params.WinWidth, params.WinHeight)
	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("暂无数据") {
		t.Errorf("expected toast, texts: %v", tt.Texts())
	}
}

func TestTableRendersRows(t *testing.T) {
	a := newTestApp(t)
	e := a.Engine()
	c := engine.DefaultConfig()
	c.Resolve = false // 注入的是文档保留地址，不发真实反向解析
	e.SetConfig(c)
	id := e.BeginRun()
	e.InjectProbe(id, 1, net.IPv4(93, 184, 216, 34).To4(), 2*time.Millisecond)
	e.InjectProbe(id, 2, net.IPv4(1, 1, 1, 1).To4(), 3*time.Millisecond)
	e.InjectMiss(id, 2, "") // 第 2 跳丢一半
	e.InjectMiss(id, 3, "目标主机不可达。")
	a.Refresh()

	tt := ui.NewTester(a.View, params.WinWidth, params.WinHeight)
	for _, txt := range []string{"93.184.216.34", "1.1.1.1", "0.00%", "50.00%", "100.00%", "目标主机不可达。", "归属地"} {
		if !tt.HasText(txt) {
			t.Errorf("table should show %q, texts: %v", txt, tt.Texts())
		}
	}
}

// TestStatusPillReflectsRunning 回环探测一跳，验证运行状态胶囊的实时文案。
// 依赖本机 ICMP（普通用户即可）；沙箱禁 ping 时跳过。
func TestStatusPillReflectsRunning(t *testing.T) {
	a := newTestApp(t)
	if err := a.StartSync("127.0.0.1"); err != nil {
		t.Skipf("回环探测不可用：%v", err)
	}
	defer a.StopEngine()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.Refresh()
		if len(a.Engine().Snapshot()) > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	a.Refresh()
	tt := ui.NewTester(a.View, params.WinWidth, params.WinHeight)
	want := "运行中 · 127.0.0.1 (127.0.0.1)"
	found := false
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, want) {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("pill text missing, texts: %v", tt.Texts())
	}
}

// writeConfig 往临时 %AppData% 写一份 config.toml。
func writeConfig(t *testing.T, body string) {
	t.Helper()
	dir := filepath.Join(os.Getenv("APPDATA"), "winmtr-go")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateMirrorsLoadFromConfig(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("Home", t.TempDir())
	// 非 HTTPS 的项被忽略，其余按顺序保留。
	writeConfig(t, `update_mirrors = "https://a.example/, http://bad.example, https://b.example/gh-proxy"`)

	got := winui.NewApp().UpdateMirrors()
	want := []string{"https://a.example/", "https://b.example/gh-proxy/"}
	if len(got) != len(want) {
		t.Fatalf("镜像 = %v，期望 %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("镜像[%d] = %q，期望 %q", i, got[i], want[i])
		}
	}
}

func TestUpdateMirrorsDefaultWhenUnset(t *testing.T) {
	a := newTestApp(t)
	if got := a.UpdateMirrors(); len(got) != len(params.DefaultMirrors()) {
		t.Fatalf("未配置时应使用默认镜像，得到 %v", got)
	}
}

func TestOptionsSaveKeepsUpdateMirrors(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, params.WinWidth, params.WinHeight)
	if err := tt.Click("选项"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("CDN加速镜像：") {
		t.Fatalf("选项对话框在 GitHub 源下应显示 CDN 加速镜像，texts: %v", tt.Texts())
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	// 保存后镜像列表原样落盘，重启仍生效。
	if got := winui.NewApp().UpdateMirrors(); len(got) != len(params.DefaultMirrors()) {
		t.Fatalf("保存后镜像 = %v，期望默认列表", got)
	}
}
