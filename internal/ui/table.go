//go:build windows

// 表格卡：MyGo ui.Table 原生承载列宽拖拽、横向滚动与表头钉住；
// 丢包率用原生 Badge 三档语义色，单元格文字用主题前景色。
package ui

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/abluns/winmtr-go/internal/engine"
)

// tableColumns 表格列定义：主机名列 Width 0 由它吸收剩余空间（窗口比表格宽时
// 铺满卡片），其余列定宽；数值列右对齐（表头与数据全部右对齐的口径，
// 主机名/归属地左对齐）。
func tableColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{Title: "序号", Width: 52, Align: ui.End},
		{Title: "主机名", MinWidth: 120},
		{Title: "归属地", Width: 80},
		{Title: "丢包率", Width: 84, Align: ui.End},
		{Title: "发送", Width: 52, Align: ui.End},
		{Title: "接收", Width: 52, Align: ui.End},
		{Title: "最佳(ms)", Width: 78, Align: ui.End},
		{Title: "平均(ms)", Width: 78, Align: ui.End},
		{Title: "最差(ms)", Width: 78, Align: ui.End},
		{Title: "最近(ms)", Width: 78, Align: ui.End},
	}
}

// tableCard 表格卡：数据行虚拟化列表；无数据时整块占位
func (a *App) tableCard(c *ui.Context) {
	ui.Box(c).Margin(10, 14, 0, 14).Grow(1).Radius(12).Background(c.Theme().Surface).Children(func() {
		if len(a.snap.rows) == 0 {
			ui.Box(c).Fill().Center().Children(func() {
				ui.Text(c, "输入目标主机，点击「开始」进行探测").TextColor(c.Theme().TextMuted)
			})
			return
		}
		a.rows.RowHeight = 32
		ui.Table(c, &a.rows, tableColumns(), len(a.snap.rows), func(row, col int) { a.cell(c, row, col) }).Grow(1)
	})
}

// cell 单个单元格。列对齐由 TableColumn.Align 处理。
func (a *App) cell(c *ui.Context, row, col int) {
	r := a.snap.rows[row]
	switch col {
	case 0:
		ui.Text(c, strconv.Itoa(r.No)).Font(mono).FontSize(12.2).SingleLine()
	case 1:
		a.hostCell(c, r)
	case 2:
		txt := a.geo.Text(r.IP)
		ui.Text(c, txt).SingleLine().Tooltip(txt)
	case 3:
		a.lossCell(c, r.Loss)
	case 4:
		ui.Text(c, strconv.Itoa(r.Sent)).Font(mono).FontSize(12.2).SingleLine()
	case 5:
		ui.Text(c, strconv.Itoa(r.Recv)).Font(mono).FontSize(12.2).SingleLine()
	case 6:
		ui.Text(c, r.Best).Font(mono).FontSize(12.2).SingleLine()
	case 7:
		ui.Text(c, r.Avg).Font(mono).FontSize(12.2).SingleLine()
	case 8:
		ui.Text(c, r.Worst).Font(mono).FontSize(12.2).SingleLine()
	case 9:
		ui.Text(c, r.Last).Font(mono).FontSize(12.2).SingleLine()
	}
}

// hostCell 主机名：域名(粗) + IP(等宽灰) / 仅 IP(粗) / 错误文案(斜体灰)。
// 悬停提示给出全称（MyGo 的 Tooltip 悬停 0.6s 后出现在元素上方）。
func (a *App) hostCell(c *ui.Context, r engine.Row) {
	full := hostFull(r)
	switch {
	case r.IP == "":
		name := r.Err
		if name == "" {
			name = "主机没有响应"
		}
		ui.Text(c, name).Italic().TextColor(c.Theme().TextMuted).SingleLine().Tooltip(full)
	case r.Name == "":
		ui.Text(c, r.IP).FontWeight(600).SingleLine().Tooltip(full)
	default:
		// 域名（系统字体 13sp）与 IP（等宽 11.5sp）同行，基线由 RichText 统一
		ui.RichText(c,
			ui.Span{Text: r.Name, Weight: 600},
			ui.Span{Text: " " + r.IP, Font: mono, Size: 11.5, Color: c.Theme().TextMuted},
		).SingleLine().Tooltip(full)
	}
}

// lossCell 丢包率徽标：MyGo 原生 Badge，三档主题语义色（成功/警告/危险）。
func (a *App) lossCell(c *ui.Context, loss float64) {
	txt := strconv.FormatFloat(loss, 'f', 2, 64) + "%"
	fg, bg := colOk, colOk.Alpha(0.12)
	if loss > 25 {
		fg, bg = colBad, colBad.Alpha(0.12)
	} else if loss > 5 {
		fg, bg = colWarn, colWarn.Alpha(0.12)
	}
	ui.Badge(c, txt).Background(bg).TextColor(fg)
}
