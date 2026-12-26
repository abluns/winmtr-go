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
	in := map[string]string{
		"interval":      "0.15",
		"size":          "128",
		"max_rows":      "20",
		"resolve":       "1",
		"geo_key":       "sk_geo_test",
		"update_source": "gitcode",
	}
	if err := config.Write(path, in); err != nil {
		t.Fatalf("Write: %v", err)
	}
	out := config.Read(path)
	for k, want := range in {
		if got := out[k]; got != want {
			t.Errorf("key %q = %q, want %q", k, got, want)
		}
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
	if err := config.Write(path, in); err != nil {
		t.Fatalf("Write again: %v", err)
	}
	b2, _ := os.ReadFile(path)
	if string(b) != string(b2) {
		t.Error("repeated Write produced different bytes")
	}
}

func TestConfigNativeTOMLTypes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	content := "interval = 0.2\nresolve = true\ngeo_key = \"sk_x\"\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	kv := config.Read(path)
	if kv["interval"] != "0.2" || kv["resolve"] != "1" || kv["geo_key"] != "sk_x" {
		t.Errorf("unexpected kv: %v", kv)
	}
}

func TestConfigMissingFile(t *testing.T) {
	kv := config.Read(filepath.Join(t.TempDir(), "missing.toml"))
	if len(kv) != 0 {
		t.Errorf("missing file should return empty map, got %v", kv)
	}
}

func TestUpdateInstalledReleaseKeepsOtherKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := config.Write(path, map[string]string{
		"interval":      "1",
		"update_source": "github",
	}); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := config.UpdateInstalledRelease(path, "v0.3.0", "2026-12-26T10:00:00Z"); err != nil {
		t.Fatalf("UpdateInstalledRelease: %v", err)
	}
	kv := config.Read(path)
	want := map[string]string{
		"interval":             "1",
		"update_source":        "github",
		"installed_release":    "v0.3.0",
		"installed_release_at": "2026-12-26T10:00:00Z",
	}
	for k, v := range want {
		if kv[k] != v {
			t.Errorf("key %q = %q, want %q", k, kv[k], v)
		}
	}
}

// TestConfigWriteLeavesNoTempFile 写入走临时文件原子替换，成功后目录里只剩配置本身。
func TestConfigWriteLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := config.Write(path, map[string]string{"interval": "1", "size": "64"}); err != nil {
		t.Fatalf("Write: %v", err)
	}
	// 覆盖已有的配置也必须原子替换，不能写一半
	if err := config.Write(path, map[string]string{"interval": "2", "size": "128"}); err != nil {
		t.Fatalf("Write again: %v", err)
	}
	if got := config.Read(path)["interval"]; got != "2" {
		t.Errorf("interval = %q, want 2", got)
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
	if err := config.Write(path, map[string]string{"interval": "1"}); err != nil {
		t.Fatalf("Write: %v", err)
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

	if err := config.Write(path, map[string]string{"interval": "3"}); err != nil {
		t.Fatalf("瞬时拒绝后应重试成功，实际：%v", err)
	}
	if got := config.Read(path)["interval"]; got != "3" {
		t.Errorf("interval = %q, want 3", got)
	}
}

// TestConfigWriteFailureKeepsOldContent 替换失败时旧配置必须原样保留。
// 只读目标让 Windows 拒绝 rename（同一路径下 Unix 也会被目录权限拦下），
// 覆盖的是「写到一半损坏」这类真实风险。
func TestConfigWriteFailureKeepsOldContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	old := map[string]string{"interval": "1.5", "geo_key": "sk_old"}
	if err := config.Write(path, old); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	// 复位只读，保证 TempDir 清理与后续读取都不受影响
	defer os.Chmod(path, 0o644)

	if err := config.Write(path, map[string]string{"interval": "9"}); err == nil {
		t.Fatal("写入只读目标应返回错误")
	}
	out := config.Read(path)
	if out["interval"] != old["interval"] || out["geo_key"] != old["geo_key"] {
		t.Errorf("失败后旧配置被破坏：%v", out)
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
