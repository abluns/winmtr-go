//go:build windows

// WinMTR-Go 主程序：MyGo（github.com/egoist/mygo）native UI 纯 Go 自绘界面。
// 渲染与窗口层无浏览器内核、无 CGo；探测引擎在 internal/engine，窗口图标嵌入见
// assets/assets.go，离屏界面快照见 tests/shot_test.go。
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"

	"github.com/abluns/winmtr-go/assets"
	"github.com/abluns/winmtr-go/internal/apply"
	"github.com/abluns/winmtr-go/internal/config"
	"github.com/abluns/winmtr-go/internal/params"
	winui "github.com/abluns/winmtr-go/internal/ui"
	winapi "github.com/abluns/winmtr-go/internal/winapi"
)

func main() {
	// 更新辅助进程：等待主程序退出后覆盖 exe 并重启。必须在界面初始化前处理。
	if len(os.Args) > 1 && os.Args[1] == apply.ApplyFlag {
		os.Exit(apply.RunApplyHelper(os.Args[1:]))
	}

	mygo.App.SetName(params.AppTitle)
	if err := winapi.CheckSupported(); err != nil {
		winapi.MessageBox(params.AppTitle, err.Error(), true)
		return
	}
	// 0.2.9 及之前版本把配置放在 %AppData%\winmtr-go，先并到新目录再读配置。
	migrateNote := config.MigrateLegacy()
	redirectPaths()
	if !mygo.App.RequestSingleInstanceLock() {
		return // 已有实例在运行：本进程退出，由 OnSecondInstance 唤起原窗口
	}
	version := mygo.App.Version()
	logger, closeLog := config.OpenLog(version)
	defer closeLog()
	if migrateNote != "" && logger != nil {
		logger.Printf("%s", migrateNote)
	}

	a := winui.NewApp(logger, version)
	a.Logo = winui.DecodeLogo(assets.IconPNG) // 标题栏 LOGO（解码失败时为 nil，界面自动退化）
	mygo.App.OnSecondInstance(func([]string, string) { a.Focus() })
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     params.AppTitle,
			Width:     params.WinWidth,
			Height:    params.WinHeight,
			MinWidth:  params.WinWidth,
			MinHeight: params.WinHeight,
			// 隐藏原生标题栏文字、保留系统窗口按钮：自绘标题栏画到按钮左侧，
			// 由 c.TitleBar() 让出按钮区。不用 Frameless——它会在 Windows 11
			// 最外圈留一道系统边框色。
			TitleBarStyle:  mygo.TitleBarHidden,
			TitleBarHeight: params.TitleBarHeight,
			// 窗口尺寸固定（min 与默认相等），DisableResize 去掉可缩放边框：
			// 该边框是非客户区、系统画成灰色，客户区背景盖不到，会像透明线
			// 透出后面的颜色。去掉后客户区铺满整个窗口，边缘与内容同色。
			// BackgroundColor 让加载瞬间与系统边框也用同色，mygo 原生能力。
			BackgroundColor: winui.BgColor,
			DisableResize:   true,
			Content:         mygoui.View(a.View),
		})
		// Windows 的 DisableResize 会连最大化一起关掉（两者共用窗口样式），
		// 这里单独把最大化开回来：只放大、不拖拽改尺寸，保住无边框的观感。
		win.SetMaximizable(true)
		// 标题栏 LOGO 与任务栏图标；exe 文件图标由 build.py 生成的临时
		// rsrc_windows_amd64.syso 在链接期写入 PE 资源节，运行时只用嵌入的 icon.png
		if err := win.SetIcon(assets.IconPNG); err != nil {
			fmt.Fprintln(os.Stderr, "设置窗口图标失败:", err)
		}
		a.Attach(win)

		// 便捷参数：winmtr-go.exe 223.5.5.5 启动即自动开始探测。
		// 以 '-' 开头的参数是开关而不是目标主机，避免把未知开关当域名去解析。
		if len(os.Args) > 1 && os.Args[1] != "" && !strings.HasPrefix(os.Args[1], "-") {
			a.StartWith(os.Args[1])
		}
	})
	if err := mygo.App.Run(); err != nil {
		if logger != nil {
			logger.Printf("退出：%v", err)
		}
		winapi.MessageBox(params.AppTitle, "程序运行失败："+err.Error(), true)
	}
}

// redirectPaths 把 MyGo 的日志、数据和缓存目录改到与配置一致的英文目录名下，
// 避免在 Roaming 里按应用名另生成一套目录。
func redirectPaths() {
	if dir, err := config.Dir(); err == nil {
		mygo.App.SetPath(mygo.PathUserData, dir)
		logs := filepath.Join(dir, "logs")
		_ = os.MkdirAll(logs, 0o755)
		mygo.App.SetPath(mygo.PathLogs, logs)
	}
	if dir, err := config.CacheDir(); err == nil {
		mygo.App.SetPath(mygo.PathCache, dir)
	}
}
