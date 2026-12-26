package config

import (
	"log"
	"os"
	"path/filepath"
)

// OpenLog 以追加方式打开 winmtr-go.log，打不开时返回空日志器。
func OpenLog(version string) (*log.Logger, func()) {
	dir, err := Dir()
	if err != nil {
		return nil, func() {}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, func() {}
	}
	file, err := os.OpenFile(filepath.Join(dir, "winmtr-go.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, func() {}
	}
	logger := log.New(file, "", log.LstdFlags)
	logger.Printf("WinMTR-Go 启动，版本 %s", version)
	return logger, func() { _ = file.Close() }
}
