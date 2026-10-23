//go:build windows

// 配置持久化：%AppData%\winmtr-go\config.ini（INI 扁平键值对，纯 stdlib 手写读写）。
// 点选项对话框「好」时全量落盘，启动时加载；缺键、非法值或文件不存在一律静默
// 回退默认值。本程序的配置只有 5 个扁平键，用不上 TOML 的层级语法，不值得为它
// 引第三方解析库。
package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// configPath 配置文件路径：%AppData%\winmtr-go\config.ini
// （os.UserConfigDir 在 Windows 下返回 %AppData%，即 Roaming）。
func configPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "winmtr-go", "config.ini"), nil
}

// readConfig 读取 INI 为键值对：每行 key = value；空行、'#'/';' 注释与 [section]
// 头跳过（扁平配置不分段，容忍 section 头是为了手工编辑不炸）。文件不存在或
// 半行残缺按缺键处理，返回空 map 也合法。
func readConfig(path string) map[string]string {
	kv := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return kv
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") ||
			strings.HasPrefix(line, ";") || strings.HasPrefix(line, "[") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return kv
}

// writeConfig 写 INI（键按字典序输出保证文件稳定；本程序各值均为数字 / 布尔 /
// API Key，不含等号与换行，无需转义）。
func writeConfig(path string, kv map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# WinMTR-Go 配置文件（程序自动生成，可手工编辑；缺失或非法的项回退默认值）\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s = %s\n", k, kv[k])
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// loadConfig 启动时从配置文件回填：探测参数写进引擎（之后打开选项对话框会由
// openOptions 按引擎当前值回填输入框），KEY 记入内存。取值范围与 applyOptions
// 相同，非法值直接忽略维持默认。
func (u *ui) loadConfig() {
	if u.cfgPath == "" {
		return
	}
	kv := readConfig(u.cfgPath)
	c := u.engine.GetConfig()
	if iv, err := strconv.ParseFloat(kv["interval"], 64); err == nil && iv >= minIntervalSec && iv <= maxIntervalSec {
		c.IntervalMS = int(math.Round(iv * 1000))
	}
	if v, err := strconv.Atoi(kv["size"]); err == nil && v >= minSize && v <= maxSize {
		c.Size = v
	}
	if v, err := strconv.Atoi(kv["max_rows"]); err == nil && v >= 1 && v <= maxHops {
		c.MaxRows = v
	}
	if v := kv["resolve"]; v == "0" || v == "1" {
		c.Resolve = v == "1"
	}
	u.engine.SetConfig(c)
	u.geoKey = strings.TrimSpace(kv["geo_key"])
}

// saveConfig 保存选项时全量落盘。cfgPath 为空（解析失败或离屏测试环境）时跳过。
func (u *ui) saveConfig(c Config) error {
	if u.cfgPath == "" {
		return nil
	}
	resolve := "0"
	if c.Resolve {
		resolve = "1"
	}
	return writeConfig(u.cfgPath, map[string]string{
		// 'f', -1 取最短往返表示：固定 1 位小数会把 0.15s 有损截断成 0.1，
		// 重启后用户设置被静默改写
		"interval": strconv.FormatFloat(float64(c.IntervalMS)/1000, 'f', -1, 64),
		"size":     strconv.Itoa(c.Size),
		"max_rows": strconv.Itoa(c.MaxRows),
		"resolve":  resolve,
		"geo_key":  u.geoKey,
	})
}
