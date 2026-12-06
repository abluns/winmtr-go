//go:build windows

package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abluns/winmtr-go/internal/config"
)

func TestConfigRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	in := map[string]string{
		"interval": "0.15",
		"size":     "128",
		"max_rows": "20",
		"resolve":  "1",
		"geo_key":  "sk_geo_test",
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
