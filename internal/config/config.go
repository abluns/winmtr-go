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
	"time"

	"github.com/BurntSushi/toml"
)

// 写盘被瞬时拒绝时的尝试次数与退避基数。杀毒软件实时扫描、其他进程短暂持有
// 句柄都会让 open/rename 报 Access is denied，几十毫秒后即恢复；选项保存跑在
// UI 主线程，总等待约 150ms 可以接受。
const (
	writeAttempts = 3
	writeBackoff  = 50 * time.Millisecond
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
	doc := make(map[string]any, len(kv))
	for k, v := range kv {
		doc[k] = value(k, v)
	}
	var b strings.Builder
	b.WriteString("# WinMTR-Go 配置文件（TOML，程序自动生成，可手工编辑；缺失或非法的项回退默认值）\n")
	if err := toml.NewEncoder(&b).Encode(doc); err != nil {
		return err
	}
	return writeFile(path, b.String())
}

// UpdateInstalledRelease 记录最近一次成功安装的发行版 tag 与发布时间，保留
// 配置里的其他键。键名与读写方式只在 config 包内维护。
func UpdateInstalledRelease(path, tag, releasedAt string) error {
	kv := Read(path)
	kv["installed_release"] = tag
	kv["installed_release_at"] = releasedAt
	return Write(path, kv)
}

// writeFile 把配置落到 path：先写同目录临时文件再原子替换，写到一半被中断也
// 不会留下截断的配置；目标被短暂占用时按退避重试。
func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var err error
	for i := 0; i < writeAttempts; i++ {
		if i > 0 {
			time.Sleep(time.Duration(i) * writeBackoff)
		}
		if err = writeAtomic(path, []byte(content)); err == nil {
			return nil
		}
	}
	return err
}

// writeAtomic 用同目录临时文件 + rename 原子替换目标。临时文件必须与目标同卷
// 才能 rename，因此建在目标目录内。临时文件权限是 0600 而非 0644：配置里有
// 明文 API Key，Unix 下收紧更合适（Windows 由目录 ACL 决定，无差别）。
func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".config-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	// rename 成功后目标已接管该文件，这里的删除是空操作；失败时清掉临时文件。
	// 临时文件被占用删不掉时最多残留一个不被读取的隐藏文件，不影响配置。
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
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
