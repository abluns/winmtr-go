//go:build windows

// 离屏渲染界面快照（评审/自查用）：WinMTR-Go.exe --shot <输出目录>
// 走 Gio 的 headless GPU 渲染，得到与窗口内完全一致的像素，绕开 PrintWindow 对
// D3D 窗口抓不全的老问题。
package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
)

// runShots 依次渲染：空状态 / 运行中 / 选项对话框 / toast 提示
func runShots(dir string) error {
	u := &ui{
		th:      newTheme(),
		engine:  NewEngine(),
		focused: true,
		list:    widget.List{Axis: layout.Vertical},
		lic:     licenseDlg{list: widget.List{List: layout.List{Axis: layout.Vertical}}},
		toastCh: make(chan string, 1),
		snapCh:  make(chan snapshot, 1),
	}
	u.logoSrc = loadAppIcon(iconICO) // 原始位图；显示用的位图由 logoView 按 DPI 重采样
	u.initEditors()
	u.pullSnapshot() // 取默认配置，否则页脚的间隔/包大小会显示为 0

	if err := renderPNG(u, filepath.Join(dir, "gio-empty.png")); err != nil {
		return err
	}

	u.host.SetText("1.1.1.1")
	if err := u.engine.Start("1.1.1.1"); err != nil {
		return err
	}
	time.Sleep(7 * time.Second) // 采集几轮探测数据
	u.pullSnapshot()
	if err := renderPNG(u, filepath.Join(dir, "gio-run.png")); err != nil {
		return err
	}

	u.openOptions()
	if err := renderPNG(u, filepath.Join(dir, "gio-options.png")); err != nil {
		return err
	}

	u.opts.open = false
	u.toast, u.toastTill = "已复制到剪贴板", time.Now().Add(time.Hour)
	if err := renderPNG(u, filepath.Join(dir, "gio-toast.png")); err != nil {
		return err
	}
	u.engine.Stop()
	return nil
}

// pullSnapshot 取一次引擎状态到快照（等价于窗口版 pump 的定时拉取，含触发
// 归属地查询：保留地址立即本地标注；公网 IP 为异步查询，出图时未回仍显示「未知」）
func (u *ui) pullSnapshot() {
	target, dest, probes := u.engine.Status()
	s := snapshot{
		running: u.engine.Running(),
		target:  target,
		dest:    dest,
		probes:  probes,
		rows:    u.engine.Snapshot(),
		cfg:     u.engine.GetConfig(),
	}
	u.snap = s
	u.geoRefresh(s.rows)
}

// renderPNG 离屏渲染一帧并写出 PNG
func renderPNG(u *ui, path string) error {
	hw, err := headless.NewWindow(winW, winH)
	if err != nil {
		return err
	}
	defer hw.Release()

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Now(),
		Source:      router.Source(),
		Constraints: layout.Exact(image.Pt(winW, winH)), // 同 app.NewContext
	}
	u.layout(gtx)
	router.Frame(&ops)
	if err := hw.Frame(&ops); err != nil {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, winW, winH))
	if err := hw.Screenshot(img); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
