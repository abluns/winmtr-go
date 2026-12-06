//go:build windows

// 图标解码：ICO 容器解析与位图解码，主程序（窗口图标、标题栏 LOGO）与
// 离屏快照测试共用这一份，避免两处各写一套。
package ui

import (
	"errors"
	"log"

	"github.com/egoist/mygo/ui"
)

// IconAssets 从 ICO 字节解出窗口图标 PNG 与标题栏 LOGO 位图。
// PNG 供 Window.SetIcon（只收 PNG），位图供标题栏 ui.Image；解码失败时
// Logo 为 nil，界面自动退化成纯文字。
func IconAssets(ico []byte) (png []byte, logo *ui.Bitmap) {
	png, err := icoLargestPNG(ico)
	if err != nil {
		log.Printf("解析应用图标失败: %v", err)
		return nil, nil
	}
	logo, err = ui.DecodeBitmap(png)
	if err != nil {
		log.Printf("解码标题栏 LOGO 失败: %v", err)
		return png, nil
	}
	return png, logo
}

// icoLargestPNG 解析 ICO 容器，返回尺寸最大条目的原始字节。条目按现代图标的
// 主流形态存 PNG；不是 PNG（老式 BMP 条目）则跳过。
func icoLargestPNG(b []byte) ([]byte, error) {
	if len(b) < 22 || b[2] != 1 || b[3] != 0 {
		return nil, errors.New("非法 ICO 头")
	}
	n := int(b[4]) | int(b[5])<<8
	best, bestW := -1, -1
	for i := 0; i < n; i++ {
		off := 6 + i*16
		if off+16 > len(b) {
			break
		}
		w := int(b[off])
		if w == 0 {
			w = 256 // 0 表示 256
		}
		if w > bestW {
			best, bestW = i, w
		}
	}
	if best < 0 {
		return nil, errors.New("ICO 无可用条目")
	}
	off := 6 + best*16
	size := int(b[off+8]) | int(b[off+9])<<8 | int(b[off+10])<<16 | int(b[off+11])<<24
	start := int(b[off+12]) | int(b[off+13])<<8 | int(b[off+14])<<16 | int(b[off+15])<<24
	if start < 0 || size <= 0 || start+size > len(b) {
		return nil, errors.New("ICO 条目越界")
	}
	entry := b[start : start+size]
	// PNG 签名 \x89PNG\r\n\x1a\n；BMP 条目直接跳过
	if len(entry) < 8 || entry[0] != 0x89 || entry[1] != 'P' || entry[2] != 'N' || entry[3] != 'G' {
		return nil, errors.New("ICO 最大条目不是 PNG")
	}
	return entry, nil
}
