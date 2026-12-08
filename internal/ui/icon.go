//go:build windows

// 图标解码：标题栏 LOGO 位图，主程序与离屏快照测试共用这一份，避免两处
// 各写一套。窗口图标直接使用 PNG 字节，无需解码。
package ui

import (
	"log"

	"github.com/egoist/mygo/ui"
)

// DecodeLogo 把 PNG 图标解码为标题栏 LOGO 位图；失败时返回 nil，界面自动
// 退化为纯文字。
func DecodeLogo(png []byte) *ui.Bitmap {
	logo, err := ui.DecodeBitmap(png)
	if err != nil {
		log.Printf("解码标题栏 LOGO 失败: %v", err)
		return nil
	}
	return logo
}
