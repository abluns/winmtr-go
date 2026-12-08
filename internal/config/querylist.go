// 查询历史持久化：与 config.toml 同目录的 querylist.txt，每行一条、最新
// 在前。历史随每次查询高频变动，独立成纯文本文件，避免混入由选项对话框
// 全量重写的 config.toml（如 .bash_history 之于 shell 配置）。

package config

import (
	"os"
	"path/filepath"
	"strings"
)

// QueryListPath 查询历史文件路径：%AppData%\winmtr-go\querylist.txt
// （与 config.toml 同目录）。
func QueryListPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "winmtr-go", "querylist.txt"), nil
}

// ReadQueryList 读取查询历史，保持文件顺序（最新在前）；跳过空行并去掉
// 首尾空白，最多返回 limit 条。文件不存在或读不出时返回 nil，按无历史处理。
func ReadQueryList(path string, limit int) []string {
	if path == "" || limit <= 0 {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var items []string
	for _, line := range strings.Split(string(b), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		items = append(items, line)
		if len(items) >= limit {
			break
		}
	}
	return items
}

// WriteQueryList 每条一行写出（最新在前由调用方保证顺序），复用配置的
// 临时文件加 rename 原子写盘。空路径（目录解析失败或离屏环境）跳过。
func WriteQueryList(path string, items []string) error {
	if path == "" {
		return nil
	}
	var b strings.Builder
	for _, s := range items {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		b.WriteString(s)
		b.WriteString("\n")
	}
	return writeFile(path, b.String())
}
