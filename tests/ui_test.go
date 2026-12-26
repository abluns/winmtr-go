//go:build windows

// 界面黑盒回归：MyGo ui.Tester 无窗口运行视图，只经导出 API 与可见文本
// 断言，不镜像内部状态。
package tests

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/abluns/winmtr-go/internal/config"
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
	a := winui.NewApp(nil, "")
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
	if got := winui.NewApp(nil, "").UpdateSource(); got != update.SourceGitCode {
		t.Fatalf("重启后更新源 = %s，期望 GitCode", got)
	}
}

func TestMirrorFieldOnlyForGitHub(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, params.WinWidth, params.WinHeight)
	if err := tt.Click("选项"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("CDN加速地址：") {
		t.Fatalf("GitHub 源应显示 CDN 加速镜像，texts: %v", tt.Texts())
	}
	if err := tt.Click("GitCode"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("CDN加速地址：") {
		t.Fatalf("GitCode 源不应显示 CDN 加速镜像，texts: %v", tt.Texts())
	}
	if err := tt.Click("GitHub"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("CDN加速地址：") {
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
	dir := filepath.Join(os.Getenv("APPDATA"), config.DirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateMirrorLoadFromConfig(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"单个地址补斜杠", `update_mirror = "https://a.example/gh-proxy"`, "https://a.example/gh-proxy/"},
		{"非法值回退默认", `update_mirror = "http://bad.example"`, params.DefaultMirror},
		{"多地址回退默认", `update_mirror = "https://a.example/, https://b.example/"`, params.DefaultMirror},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("APPDATA", t.TempDir())
			t.Setenv("Home", t.TempDir())
			writeConfig(t, c.body)
			if got := winui.NewApp(nil, "").UpdateMirror(); got != c.want {
				t.Fatalf("镜像 = %q，期望 %q", got, c.want)
			}
		})
	}
}

func TestUpdateMirrorDefaultWhenUnset(t *testing.T) {
	a := newTestApp(t)
	if want := "https://gh-proxy.com/"; params.DefaultMirror != want {
		t.Fatalf("默认镜像常量 = %q，期望 %q", params.DefaultMirror, want)
	}
	if got := a.UpdateMirror(); got != params.DefaultMirror {
		t.Fatalf("未配置时应使用默认镜像，得到 %q", got)
	}
}

func TestOptionsSaveKeepsUpdateMirror(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.View, params.WinWidth, params.WinHeight)
	if err := tt.Click("选项"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("CDN加速地址：") {
		t.Fatalf("选项对话框在 GitHub 源下应显示 CDN 加速地址，texts: %v", tt.Texts())
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if got := winui.NewApp(nil, "").UpdateMirror(); got != params.DefaultMirror {
		t.Fatalf("保存后镜像 = %q，期望默认镜像", got)
	}
}

// writeQueryList 往临时 %AppData% 写一份 querylist.txt（每行一条，最新在前）。
func writeQueryList(t *testing.T, lines ...string) {
	t.Helper()
	dir := filepath.Join(os.Getenv("APPDATA"), config.DirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := ""
	for _, l := range lines {
		body += l + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "querylist.txt"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// readQueryListFile 读回 querylist.txt 的非空行。
func readQueryListFile(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(os.Getenv("APPDATA"), config.DirName, "querylist.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range strings.Split(string(b), "\n") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// TestQueryHistoryLoadKeepsNewestTen 启动加载历史：超出上限的最旧记录被丢弃。
func TestQueryHistoryLoadKeepsNewestTen(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("Home", t.TempDir())
	lines := make([]string, 0, params.MaxQueryHistory+2)
	for i := 0; i < params.MaxQueryHistory+2; i++ {
		lines = append(lines, fmt.Sprintf("host%02d.example.com", i)) // host00 最新
	}
	writeQueryList(t, lines...)

	hist := winui.NewApp(nil, "").History()
	if len(hist) != params.MaxQueryHistory {
		t.Fatalf("历史条数 = %d，期望 %d", len(hist), params.MaxQueryHistory)
	}
	if hist[0] != "host00.example.com" || hist[params.MaxQueryHistory-1] != fmt.Sprintf("host%02d.example.com", params.MaxQueryHistory-1) {
		t.Errorf("历史顺序错误（应最新在前）：%v", hist)
	}
}

// TestRecordQueryDedupesCapsAndPersists 记录查询：去重置顶、淘汰最旧并落盘。
func TestRecordQueryDedupesCapsAndPersists(t *testing.T) {
	a := newTestApp(t)
	a.RecordQuery("example.com")
	a.RecordQuery("Example.COM") // 大小写不敏感去重，保留最新写法
	a.RecordQuery("1.2.3.4")
	hist := a.History()
	if len(hist) != 2 || hist[0] != "1.2.3.4" || hist[1] != "Example.COM" {
		t.Fatalf("历史 = %v，期望 [1.2.3.4 Example.COM]", hist)
	}
	if got := readQueryListFile(t); len(got) != 2 || got[0] != "1.2.3.4" {
		t.Errorf("querylist.txt = %v", got)
	}
	// 超出上限淘汰最旧，内存与落盘一致
	for i := 0; i < params.MaxQueryHistory+2; i++ {
		a.RecordQuery(fmt.Sprintf("h%d.example.com", i))
	}
	wantFirst := fmt.Sprintf("h%d.example.com", params.MaxQueryHistory+1)
	if got := a.History(); len(got) != params.MaxQueryHistory || got[0] != wantFirst {
		t.Errorf("超出上限后历史 = %v，期望 %d 条且最新为 %s", got, params.MaxQueryHistory, wantFirst)
	}
	if got := readQueryListFile(t); len(got) != params.MaxQueryHistory {
		t.Errorf("落盘条数 = %d，期望 %d", len(got), params.MaxQueryHistory)
	}
}

// TestClearQueryHistoryPersists 清空全部查询记录后文件同步清空。
func TestClearQueryHistoryPersists(t *testing.T) {
	a := newTestApp(t)
	a.RecordQuery("example.com")
	a.ClearQueryHistory()
	if got := a.History(); len(got) != 0 {
		t.Fatalf("清空后历史 = %v", got)
	}
	if got := readQueryListFile(t); len(got) != 0 {
		t.Errorf("清空后 querylist.txt = %v", got)
	}
}

// TestRemoveQueryHistory 单条删除：其余条目保序、越界为空操作、删空后落盘。
func TestRemoveQueryHistory(t *testing.T) {
	a := newTestApp(t)
	a.RecordQuery("a.example.com")
	a.RecordQuery("b.example.com")
	a.RecordQuery("c.example.com") // 当前顺序：c b a

	a.RemoveQueryHistory(1) // 删除中间一条
	if got := a.History(); len(got) != 2 || got[0] != "c.example.com" || got[1] != "a.example.com" {
		t.Fatalf("删除中间一条后历史 = %v", got)
	}
	if got := readQueryListFile(t); len(got) != 2 || got[1] != "a.example.com" {
		t.Errorf("删除后 querylist.txt = %v", got)
	}

	a.RemoveQueryHistory(5) // 越界是空操作
	if got := len(a.History()); got != 2 {
		t.Errorf("越界删除改变了历史：%d 条", got)
	}

	a.RemoveQueryHistory(0)
	a.RemoveQueryHistory(0) // 逐条删空
	if got := a.History(); len(got) != 0 {
		t.Fatalf("删空后历史 = %v", got)
	}
	if got := readQueryListFile(t); len(got) != 0 {
		t.Errorf("删空后 querylist.txt = %v", got)
	}
}

// TestQueryHistoryDropdownFlow 下拉交互：点击输入框展开、单条删除、回车按
// 高亮项提交后收起、清除入口清空并落盘。回车提交 [::1]：IPv6 字面量被引擎
// 同步拒绝（仅支持 IPv4），不发起探测、不异步记录历史，测试结果确定。
func TestQueryHistoryDropdownFlow(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("Home", t.TempDir())
	writeQueryList(t, "[::1]", "example.com")
	a := winui.NewApp(nil, "")
	defer a.StopEngine()
	tt := ui.NewTester(a.View, params.WinWidth, params.WinHeight)

	// 初始收起
	if tt.HasText("清除所有查询记录") {
		t.Fatalf("下拉初始应收起，texts: %v", tt.Texts())
	}
	// 点击输入框展开，列出历史与清除入口
	if err := tt.Click("目标主机"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("[::1]") || !tt.HasText("example.com") || !tt.HasText("清除所有查询记录") {
		t.Fatalf("点击输入框后应展开历史，texts: %v", tt.Texts())
	}
	// 上下键高亮后回车：按高亮项发起查询并收起；[::1] 被同步拒绝，历史不变
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if tt.HasText("清除所有查询记录") {
		t.Fatalf("回车后下拉应收起，texts: %v", tt.Texts())
	}
	if got := a.History(); len(got) != 2 || got[0] != "[::1]" {
		t.Errorf("提交失败不应记录历史，得到 %v", got)
	}
	// 再次点击输入框展开，行尾 X：单条删除，下拉保持展开
	if err := tt.Click("目标主机"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("删除 [::1]"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("删除 [::1]") {
		t.Errorf("删除后历史里不应再有 [::1]，texts: %v", tt.Texts())
	}
	if !tt.HasText("example.com") || !tt.HasText("清除所有查询记录") {
		t.Errorf("删除单条后下拉应保持展开，texts: %v", tt.Texts())
	}
	if got := readQueryListFile(t); len(got) != 1 || got[0] != "example.com" {
		t.Errorf("删除单条后 querylist.txt = %v", got)
	}
	// 点击一条记录：仅填入目标并收起，不自动开始查询（运行中会出现「停止」按钮）
	if err := tt.Click("example.com"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("清除所有查询记录") {
		t.Errorf("点击记录后下拉应收起，texts: %v", tt.Texts())
	}
	if tt.HasText("停止") {
		t.Errorf("点击记录不应自动开始查询，texts: %v", tt.Texts())
	}
	if got := a.History(); len(got) != 1 || got[0] != "example.com" {
		t.Errorf("点击记录不应改变历史，得到 %v", got)
	}
	// 清除入口：清空内存与落盘并收起
	if err := tt.Click("目标主机"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("清除所有查询记录"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("清除所有查询记录") {
		t.Fatalf("清除后下拉应收起，texts: %v", tt.Texts())
	}
	if got := a.History(); len(got) != 0 {
		t.Errorf("清除后历史 = %v", got)
	}
	if got := readQueryListFile(t); len(got) != 0 {
		t.Errorf("清除后 querylist.txt = %v", got)
	}
}
