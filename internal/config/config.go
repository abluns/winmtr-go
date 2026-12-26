// 配置持久化：%AppData%\winmtr-go\config.toml（TOML）。
// 键名只在 config 包内维护，界面与更新辅助进程都通过 LoadSettings /
// SaveSettings / UpdateSettings 读写；未知键原样保留，配置文件解析失败时不覆盖。
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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

const (
	// DirName 是 AppData 下的配置目录名，用反向域名避免歧义与冲突。
	DirName = "com.aimole.winmtr-go"
	// legacyDirName 是 0.2.9 及之前版本使用的目录名；首次启动把其中的
	// 配置迁移到 DirName，迁完不再回头。
	legacyDirName = "winmtr-go"
)

// Dir 返回用户数据目录：%AppData%\com.aimole.winmtr-go。
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, DirName), nil
}

// CacheDir 返回缓存目录：%LocalAppData%\com.aimole.winmtr-go。
func CacheDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, DirName), nil
}

// MigrateLegacy 把旧目录 %AppData%\winmtr-go 的配置并到新目录：
// 旧目录还在而新目录不存在时整目录改名；两者都在时只补迁新目录缺少的
// 文件，绝不覆盖已有配置。返回做了迁移的说明，未迁移返回空串；失败只
// 上报，不阻止启动（老配置仍在原处，程序按默认值运行）。
func MigrateLegacy() string {
	base, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	old := filepath.Join(base, legacyDirName)
	if _, err := os.Stat(old); err != nil {
		return "" // 旧目录不存在：新装用户，无事可做
	}
	dir, err := Dir()
	if err != nil {
		return ""
	}
	if _, err := os.Stat(dir); err != nil {
		if err := os.Rename(old, dir); err == nil {
			return "已把配置从 " + old + " 迁移到 " + dir
		}
		// 整目录改名失败（如被占用）退回逐文件补迁
	}
	_ = os.MkdirAll(dir, 0o755)
	moved := []string{}
	for _, name := range []string{"config.toml", "querylist.txt", "winmtr-go.log"} {
		src := filepath.Join(old, name)
		dst := filepath.Join(dir, name)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if _, err := os.Stat(dst); err == nil {
			continue // 新目录已有同名文件，保留新的
		}
		if err := os.Rename(src, dst); err == nil {
			moved = append(moved, name)
		}
	}
	if len(moved) == 0 {
		return ""
	}
	return "已从旧目录补迁配置：" + strings.Join(moved, "、")
}

// Path 配置文件路径：%AppData%\winmtr-go\config.toml
// （os.UserConfigDir 在 Windows 下返回 %AppData%，即 Roaming）。
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

// Settings 是 WinMTR-Go 的用户配置。字段统一保存文本表示，界面读取时校验并
// 回退默认值；未知键放进 extra，保存时原样写回。
type Settings struct {
	Interval           string
	Size               string
	MaxRows            string
	Resolve            string
	GeoKey             string
	UpdateSource       string
	UpdateMirror       string
	InstalledRelease   string
	InstalledReleaseAt string
	extra              map[string]any
}

var knownSettingKeys = map[string]bool{
	"interval":             true,
	"size":                 true,
	"max_rows":             true,
	"resolve":              true,
	"geo_key":              true,
	"update_source":        true,
	"update_mirror":        true,
	"installed_release":    true,
	"installed_release_at": true,
}

var settingsMu sync.Mutex

// LoadSettings 读取 TOML 配置。文件不存在返回零值与 nil；文件存在但解析失败
// 返回错误，调用方不应静默用默认值覆盖用户配置。
func LoadSettings(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Settings{}, nil
		}
		return Settings{}, err
	}
	var raw map[string]any
	if _, err := toml.Decode(string(data), &raw); err != nil {
		return Settings{}, fmt.Errorf("解析配置文件失败：%w", err)
	}
	settings := Settings{
		Interval:           settingString(raw, "interval"),
		Size:               settingString(raw, "size"),
		MaxRows:            settingString(raw, "max_rows"),
		Resolve:            settingString(raw, "resolve"),
		GeoKey:             settingString(raw, "geo_key"),
		UpdateSource:       settingString(raw, "update_source"),
		UpdateMirror:       settingString(raw, "update_mirror"),
		InstalledRelease:   settingString(raw, "installed_release"),
		InstalledReleaseAt: settingString(raw, "installed_release_at"),
	}
	for key, value := range raw {
		if knownSettingKeys[key] {
			continue
		}
		if settings.extra == nil {
			settings.extra = make(map[string]any)
		}
		settings.extra[key] = value
	}
	return settings, nil
}

// SaveSettings 把配置全量落盘为 TOML；未知键一并保留，重复生成字节稳定。
func SaveSettings(path string, settings Settings) error {
	doc := make(map[string]any, len(settings.extra)+9)
	for key, value := range settings.extra {
		doc[key] = value
	}
	doc["interval"] = value("interval", settings.Interval)
	doc["size"] = value("size", settings.Size)
	doc["max_rows"] = value("max_rows", settings.MaxRows)
	doc["resolve"] = value("resolve", settings.Resolve)
	doc["geo_key"] = settings.GeoKey
	doc["update_source"] = settings.UpdateSource
	doc["update_mirror"] = settings.UpdateMirror
	doc["installed_release"] = settings.InstalledRelease
	doc["installed_release_at"] = settings.InstalledReleaseAt

	var b strings.Builder
	b.WriteString("# WinMTR-Go 配置文件（TOML，程序自动生成，可手工编辑；缺失或非法的项回退默认值）\n")
	if err := toml.NewEncoder(&b).Encode(doc); err != nil {
		return err
	}
	return writeFile(path, b.String())
}

// UpdateSettings 读取最新配置、交给 fn 修改后原子写回；解析失败时直接返回错误，
// 不覆盖损坏或手工编辑有误的文件。
func UpdateSettings(path string, fn func(*Settings)) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	settings, err := LoadSettings(path)
	if err != nil {
		return err
	}
	fn(&settings)
	return SaveSettings(path, settings)
}

// UpdateInstalledRelease 记录最近一次成功安装的发行版 tag 与发布时间，保留
// 配置里的其他键与未知键。
func UpdateInstalledRelease(path, tag, releasedAt string) error {
	return UpdateSettings(path, func(settings *Settings) {
		settings.InstalledRelease = tag
		settings.InstalledReleaseAt = releasedAt
	})
}

func settingString(raw map[string]any, key string) string {
	value, ok := raw[key]
	if !ok {
		return ""
	}
	return text(value)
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

// value 把程序内部的文本值转成 TOML 原生类型；已知的数值键写成数值，其余写成
// 字符串，解析不了的值保留原样，避免手工编辑的坏值被静默改成别的配置。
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
