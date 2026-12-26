//go:build windows

package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abluns/winmtr-go/internal/config"
)

func TestConfigRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	in := config.Settings{
		Interval:     "0.15",
		Size:         "128",
		MaxRows:      "20",
		Resolve:      "1",
		GeoKey:       "sk_geo_test",
		UpdateSource: "gitcode",
	}
	if err := config.SaveSettings(path, in); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	out, err := config.LoadSettings(path)
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if out.Interval != in.Interval || out.Size != in.Size || out.MaxRows != in.MaxRows ||
		out.Resolve != in.Resolve || out.GeoKey != in.GeoKey || out.UpdateSource != in.UpdateSource {
		t.Errorf("round trip = %+v, want %+v", out, in)
	}
	// 数值键写成 TOML 原生类型，字符串键带引号
	b, _ := os.ReadFile(path)
	for _, want := range []string{
		"interval = 0.15", "size = 128", "max_rows = 20", "resolve = 1", `geo_key = "sk_geo_test"`,
		`update_source = "gitcode"`,
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("TOML 缺少 %q，内容：\n%s", want, b)
		}
	}
	// 键按字典序输出，重复生成文件内容稳定
	if err := config.SaveSettings(path, in); err != nil {
		t.Fatalf("SaveSettings again: %v", err)
	}
	b2, _ := os.ReadFile(path)
	if string(b) != string(b2) {
		t.Error("repeated SaveSettings produced different bytes")
	}
}

func TestConfigNativeTOMLTypes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	content := "interval = 0.2\nresolve = true\ngeo_key = \"sk_x\"\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	settings, err := config.LoadSettings(path)
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if settings.Interval != "0.2" || settings.Resolve != "1" || settings.GeoKey != "sk_x" {
		t.Errorf("unexpected settings: %+v", settings)
	}
}

func TestConfigMissingFile(t *testing.T) {
	settings, err := config.LoadSettings(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatalf("missing file should return zero settings without error, got %v", err)
	}
	if settings.Interval != "" || settings.Size != "" || settings.GeoKey != "" || settings.UpdateMirror != "" {
		t.Errorf("missing file should return zero settings, got %+v", settings)
	}
}

// TestConfigCorruptFileIsNotOverwritten 解析失败时返回错误，UpdateSettings 不覆盖原文件。
func TestConfigCorruptFileIsNotOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	bad := "interval = [broken\n"
	if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := config.LoadSettings(path); err == nil {
		t.Fatal("LoadSettings should report parse error")
	}
	if err := config.UpdateSettings(path, func(s *config.Settings) { s.Interval = "2" }); err == nil {
		t.Fatal("UpdateSettings should report parse error")
	}
	b, _ := os.ReadFile(path)
	if string(b) != bad {
		t.Errorf("损坏配置被改写：%q", b)
	}
}

// TestConfigKeepsUnknownKeys 手工添加的未知键保存后仍在。
func TestConfigKeepsUnknownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("interval = 1\ncustom_key = \"keep\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := config.UpdateSettings(path, func(s *config.Settings) { s.Size = "128" }); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `custom_key = "keep"`) {
		t.Errorf("未知键丢失：\n%s", b)
	}
}

func TestUpdateInstalledReleaseKeepsOtherKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := config.SaveSettings(path, config.Settings{
		Interval:     "1",
		UpdateSource: "github",
	}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if err := config.UpdateInstalledRelease(path, "v0.3.0", "2026-12-26T10:00:00Z"); err != nil {
		t.Fatalf("UpdateInstalledRelease: %v", err)
	}
	settings, err := config.LoadSettings(path)
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if settings.Interval != "1" || settings.UpdateSource != "github" ||
		settings.InstalledRelease != "v0.3.0" || settings.InstalledReleaseAt != "2026-12-26T10:00:00Z" {
		t.Errorf("unexpected settings: %+v", settings)
	}
}

// TestConfigWriteLeavesNoTempFile 写入走临时文件原子替换，成功后目录里只剩配置本身。
func TestConfigWriteLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := config.SaveSettings(path, config.Settings{Interval: "1", Size: "64"}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	// 覆盖已有的配置也必须原子替换，不能写一半
	if err := config.SaveSettings(path, config.Settings{Interval: "2", Size: "128"}); err != nil {
		t.Fatalf("SaveSettings again: %v", err)
	}
	settings, _ := config.LoadSettings(path)
	if settings.Interval != "2" {
		t.Errorf("interval = %q, want 2", settings.Interval)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.toml" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("写入后目录残留：%v", names)
	}
}

// TestConfigWriteRetriesTransientFailure 复现「写入被瞬时拒绝」：目标短暂不可
// 替换（杀软扫描、句柄占用）应在退避后写成功，而不是直接把错误抛给用户。
func TestConfigWriteRetriesTransientFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := config.SaveSettings(path, config.Settings{Interval: "1"}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0o644)
	// 第一次尝试会失败，退避期间解除只读，第二次尝试应成功
	go func() {
		time.Sleep(30 * time.Millisecond)
		_ = os.Chmod(path, 0o644)
	}()

	if err := config.SaveSettings(path, config.Settings{Interval: "3"}); err != nil {
		t.Fatalf("瞬时拒绝后应重试成功，实际：%v", err)
	}
	if settings, _ := config.LoadSettings(path); settings.Interval != "3" {
		t.Errorf("interval = %q, want 3", settings.Interval)
	}
}

// TestConfigWriteFailureKeepsOldContent 替换失败时旧配置必须原样保留。
// 只读目标让 Windows 拒绝 rename（同一路径下 Unix 也会被目录权限拦下），
// 覆盖的是「写到一半损坏」这类真实风险。
func TestConfigWriteFailureKeepsOldContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	old := config.Settings{Interval: "1.5", GeoKey: "sk_old"}
	if err := config.SaveSettings(path, old); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	// 复位只读，保证 TempDir 清理与后续读取都不受影响
	defer os.Chmod(path, 0o644)

	if err := config.SaveSettings(path, config.Settings{Interval: "9"}); err == nil {
		t.Fatal("写入只读目标应返回错误")
	}
	out, _ := config.LoadSettings(path)
	if out.Interval != old.Interval || out.GeoKey != old.GeoKey {
		t.Errorf("失败后旧配置被破坏：%+v", out)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.toml" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("失败后残留临时文件：%v", names)
	}
}

// TestQueryListRoundTrip 查询历史的读写往返：保持顺序、跳过空行、按上限
// 截断；缺失文件与空路径按无历史处理。
func TestQueryListRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "querylist.txt")
	if got := config.ReadQueryList(path, 10); len(got) != 0 {
		t.Fatalf("缺失文件应返回空，得到 %v", got)
	}
	in := []string{"1.1.1.1", "example.com", "demo.test:8080"}
	if err := config.WriteQueryList(path, in); err != nil {
		t.Fatalf("WriteQueryList: %v", err)
	}
	got := config.ReadQueryList(path, 10)
	if len(got) != len(in) {
		t.Fatalf("读回条数 = %d，期望 %d：%v", len(got), len(in), got)
	}
	for i := range in {
		if got[i] != in[i] {
			t.Errorf("第 %d 条 = %q，期望 %q", i, got[i], in[i])
		}
	}
	// limit 只影响读取条数，文件内容不动
	if got := config.ReadQueryList(path, 2); len(got) != 2 || got[0] != "1.1.1.1" {
		t.Errorf("limit 截断错误：%v", got)
	}
	// 空行与首尾空白被清洗
	if err := os.WriteFile(path, []byte("  a.com  \n\nb.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = config.ReadQueryList(path, 10)
	if len(got) != 2 || got[0] != "a.com" || got[1] != "b.com" {
		t.Errorf("空行与空白清洗错误：%v", got)
	}
	// 空路径（离屏环境）静默跳过
	if err := config.WriteQueryList("", in); err != nil {
		t.Errorf("空路径写盘应跳过，得到 %v", err)
	}
	if got := config.ReadQueryList("", 10); got != nil {
		t.Errorf("空路径读取应返回 nil，得到 %v", got)
	}
}

// TestMigrateLegacy 旧目录 winmtr-go 并入新目录 com.aimole.winmtr-go：
// 新目录不存在时整目录改名；两者都在时只补迁新目录缺少的文件，绝不覆盖。
func TestMigrateLegacy(t *testing.T) {
	base := filepath.Join(t.TempDir(), "appdata")
	t.Setenv("APPDATA", base)
	oldDir := filepath.Join(base, "winmtr-go")
	newDir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}

	// 无旧目录：新装用户，无事可做
	if note := config.MigrateLegacy(); note != "" {
		t.Errorf("无旧目录时不应迁移，得到 %q", note)
	}

	// 旧目录存在、新目录不存在：整体改名
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "config.toml"), []byte("interval = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "querylist.txt"), []byte("1.1.1.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if note := config.MigrateLegacy(); note == "" {
		t.Error("旧目录存在时应报告迁移")
	}
	if _, err := os.Stat(filepath.Join(newDir, "config.toml")); err != nil {
		t.Errorf("迁移后新目录缺 config.toml：%v", err)
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Error("整体迁移后旧目录应不复存在")
	}

	// 两者都在：新目录已有的 config.toml、querylist.txt 保留，旧目录独有文件补迁
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "config.toml"), []byte("interval = 9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "querylist.txt"), []byte("2.2.2.2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "winmtr-go.log"), []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if note := config.MigrateLegacy(); note == "" {
		t.Error("补迁发生时应报告迁移")
	}
	b, err := os.ReadFile(filepath.Join(newDir, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "interval = 1\n" {
		t.Errorf("新目录已有配置被覆盖：%q", b)
	}
	b, err = os.ReadFile(filepath.Join(newDir, "querylist.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "1.1.1.1\n" {
		t.Errorf("新目录已有历史被覆盖：%q", b)
	}
	b, err = os.ReadFile(filepath.Join(newDir, "winmtr-go.log"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "old\n" {
		t.Errorf("旧目录独有文件未补迁：%q", b)
	}
}
