//go:build windows

// 表格卡：MyGo ui.Table 原生承载列宽拖拽、横向滚动与表头钉住；
// 丢包率用原生 Badge 三档语义色，单元格文字用主题前景色。
package ui

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/abluns/winmtr-go/internal/engine"
)

// tableColumns 表格列定义：主机名列 Width 0 由它吸收剩余空间（窗口比表格宽时
// 铺满卡片），其余列定宽；数值列右对齐（表头与数据全部右对齐的口径，
// 主机名/归属地左对齐）。
func tableColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{Title: "序号", Width: 52, Align: s.End},
		{Title: "主机名", MinWidth: 120},
		{Title: "归属地", Width: 80},
		{Title: "丢包率", Width: 84, Align: s.End},
		{Title: "发送", Width: 52, Align: s.End},
		{Title: "接收", Width: 52, Align: s.End},
		{Title: "最佳(ms)", Width: 78, Align: s.End},
		{Title: "平均(ms)", Width: 78, Align: s.End},
		{Title: "最差(ms)", Width: 78, Align: s.End},
		{Title: "最近(ms)", Width: 78, Align: s.End},
	}
}

// tableCard 表格卡：只保留一像素主题描边（不填底色），内部是数据行虚拟化
// 列表；无数据时整块占位。
func (a *App) tableCard() {
	c := ui.Current()
	t := ui.Untrack(func() *ui.Theme { return c.Theme() })
	ui.Box().Style(s.Margin(0, 14, 0, 14), s.Grow(1), s.Radius(t.Radius), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Show(func() bool { return len(a.snap.Get().rows) == 0 },
			func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text("输入目标主机，点击「开始」进行探测").Style(s.TextColor(s.Palette.TextMuted))
				})
			},
			func() {
				ui.Table(func() []engine.Row { return a.snap.Get().rows },
					func(r engine.Row) int { return r.No },
					tableColumns(),
					a.cell,
				).RowHeight(32).Style(s.Grow(1))
			},
		)
	})
}

// cell 单个单元格。列对齐由 TableColumn.Align 处理。
func (a *App) cell(r engine.Row, col int) {
	switch col {
	case 0:
		ui.Text(strconv.Itoa(r.No)).Style(s.Font(mono), s.FontSize(12.2), s.SingleLine(true))
	case 1:
		a.hostCell(r)
	case 2:
		ui.Text(func() string {
			a.geoRev.Get()
			return a.geo.Text(r.IP)
		}).Style(s.SingleLine(true)).Tooltip(func() string {
			a.geoRev.Get()
			return a.geo.Text(r.IP)
		})
	case 3:
		a.lossCell(r.Loss)
	case 4:
		ui.Text(strconv.Itoa(r.Sent)).Style(s.Font(mono), s.FontSize(12.2), s.SingleLine(true))
	case 5:
		ui.Text(strconv.Itoa(r.Recv)).Style(s.Font(mono), s.FontSize(12.2), s.SingleLine(true))
	case 6:
		ui.Text(r.Best).Style(s.Font(mono), s.FontSize(12.2), s.SingleLine(true))
	case 7:
		ui.Text(r.Avg).Style(s.Font(mono), s.FontSize(12.2), s.SingleLine(true))
	case 8:
		ui.Text(r.Worst).Style(s.Font(mono), s.FontSize(12.2), s.SingleLine(true))
	case 9:
		ui.Text(r.Last).Style(s.Font(mono), s.FontSize(12.2), s.SingleLine(true))
	}
}

// hostCell 主机名：域名(粗) + IP(等宽灰) / 仅 IP(粗) / 错误文案(斜体灰)。
// 悬停提示给出全称（MyGo 的 Tooltip 悬停 0.6s 后出现在元素上方）。
func (a *App) hostCell(r engine.Row) {
	full := hostFull(r)
	switch {
	case r.IP == "":
		name := r.Err
		if name == "" {
			name = "主机没有响应"
		}
		ui.Text(name).Style(s.Italic(true), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(full)
	case r.Name == "":
		ui.Text(r.IP).Style(s.FontWeight(600), s.SingleLine(true)).Tooltip(full)
	default:
		// 域名（系统字体 13sp）与 IP（等宽 11.5sp）同行，基线由 RichText 统一
		ui.RichText(func() {
			ui.Text(r.Name).Style(s.FontWeight(600))
			ui.Text(" "+r.IP).Style(s.Font(mono), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		}).Style(s.SingleLine(true)).Tooltip(full)
	}
}

// lossCell 丢包率徽标：MyGo 原生 Badge（默认底色），文字按主题语义色分档
// （成功/警告/危险）。
func (a *App) lossCell(loss float64) {
	txt := strconv.FormatFloat(loss, 'f', 2, 64) + "%"
	fg := s.Palette.Success
	if loss > 25 {
		fg = s.Palette.Danger
	} else if loss > 5 {
		fg = s.Palette.Warning
	}
	ui.Badge(txt).Style(s.TextColor(fg))
}
