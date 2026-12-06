// 配置持久化：%AppData%\winmtr-go\config.toml（TOML）。
// 选项对话框保存时全量落盘，启动时加载；缺键、非法值或文件不存在一律静默回退
// 默认值。
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// Path 配置文件路径：%AppData%\winmtr-go\config.toml
// （os.UserConfigDir 在 Windows 下返回 %AppData%，即 Roaming）。
func Path() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "winmtr-go", "config.toml"), nil
}

// Read 读取 TOML 为字符串键值对；数值和布尔归一到程序内部使用的文本表示。
// 文件不存在或解析失败按缺键处理，返回空 map 也合法。
func Read(path string) map[string]string {
	kv := map[string]string{}
	var raw map[string]any
	if _, err := toml.DecodeFile(path, &raw); err != nil {
		return kv
	}
	for k, v := range raw {
		kv[k] = text(v)
	}
	return kv
}

// Write 写 TOML（BurntSushi/toml 对 map 按键排序，重复生成文件字节稳定）。
// 已知的数值键写成 TOML 数值，其余写成字符串；解析不了的值保留原样，避免
// 手工编辑的坏值被静默改成别的配置。
func Write(path string, kv map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	doc := make(map[string]any, len(kv))
	for k, v := range kv {
		doc[k] = value(k, v)
	}
	var b strings.Builder
	b.WriteString("# WinMTR-Go 配置文件（TOML，程序自动生成，可手工编辑；缺失或非法的项回退默认值）\n")
	if err := toml.NewEncoder(&b).Encode(doc); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// value 把程序内部的文本值转成 TOML 原生类型；不认识或非法的值原样保留。
func value(key, s string) any {
	switch key {
	case "interval":
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f
		}
	case "size", "max_rows", "resolve":
		if n, err := strconv.Atoi(s); err == nil {
			return int64(n)
		}
	}
	return s
}

// text 把 TOML 原生值还原成程序内部使用的文本；布尔对应原有 "1"/"0"。
func text(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "1"
		}
		return "0"
	default:
		return fmt.Sprint(v)
	}
}
