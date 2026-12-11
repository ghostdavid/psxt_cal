package desktop

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo/ui"
)

var theme = func() *ui.Theme {
	t := *ui.LightTheme()
	t.Font = "Microsoft YaHei UI"
	t.FontSize = 14
	t.Accent = ui.Hex("#12677a")
	t.Focus = t.Accent
	t.Background = ui.Hex("#f4f7f8")
	t.Text = ui.Hex("#19343a")
	t.Border = ui.Hex("#bacbd0")
	t.ScrollbarStyle = ui.ScrollbarStyle{TrackWidth: 10, ThumbWidth: 7, Track: ui.Hex("#d7e1e4"), Thumb: ui.Hex("#789198"), Square: true}
	return &t
}()
var columns = []ui.TableColumn{{Title: "序号", Width: 72, MinWidth: 56, Align: ui.Center}, {Title: "端口注释名", MinWidth: 128}, {Title: "Victim", Width: 98, MinWidth: 76, Align: ui.Center}, {Title: "FEXT", Width: 98, MinWidth: 74, Align: ui.Center}, {Title: "NEXT", Width: 98, MinWidth: 74, Align: ui.Center}}

func (a *App) view(c *ui.Context) {
	c.SetTheme(theme)
	ui.Column(c).Fill().Padding(14).Gap(8).Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			if a.busy {
				ui.Button(c, "停止等待").Tooltip("断开本次会话，保留 Cadence 窗口；已开始的调用可能继续执行").OnClick(a.stopWaiting)
			} else {
				ui.Button(c, "加载 S 参数").OnClick(a.choose)
			}
			ui.TextInput(c, &a.path).Grow(1).MinWidth(0).ReadOnly(true).Label("S 参数文件路径").Placeholder("尚未选择 .sNp 文件").Tooltip(a.path)
		})
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "设置计算模式")
			ui.Select(c, &a.mode, []string{single, diff}).Width(118).Label("计算模式").Disabled(a.busy).OnChange(a.setMode)
			if a.mode == diff {
				ui.Text(c, "每列按勾选顺序两两配对：先 +，后 −").FontSize(12).TextColor(theme.TextMuted).SingleLine()
			}
		})
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "端口选择列表").Bold()
			reason := a.validateCounts()
			ui.PrimaryButton(c, "计算").Disabled(a.busy || a.session == nil || reason != "").Tooltip(reason).OnClick(a.calculate)
			if a.doc != nil {
				info := fmt.Sprintf("共 %d 个端口  ·  Victim %d  /  FEXT %d  /  NEXT %d", len(a.doc.Names), len(a.pick[0].order), len(a.pick[1].order), len(a.pick[2].order))
				if reason != "" {
					info += "   ·   " + reason
				}
				ui.Text(c, info).FontSize(12).SingleLine().TextColor(theme.TextMuted)
			}
		})
		ui.SplitVerticalPercent(c, &a.split, func() { a.portTable(c) }, func() { a.logView(c) }).FillWidth().Grow(1).MinHeight(0).SplitLimits(ui.SplitLimits{FirstMin: 80, SecondMin: 68}).SplitReset(75)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1)
			ui.Button(c, "设置").OnClick(a.showSettings)
			ui.Button(c, a.credit).Tooltip("关于").OnClick(func() { a.showAbout(a.win) })
		})
	})
}
func (a *App) portTable(c *ui.Context) {
	n := 0
	if a.doc != nil {
		n = len(a.doc.Names)
	}
	ui.Table(c.Key(a.generation), &a.table, columns, n, func(row, col int) {
		k := row + 1
		switch col {
		case 0:
			ui.Text(c, strconv.Itoa(k)).SingleLine()
		case 1:
			name := a.doc.Names[row]
			ui.Text(c, name).SingleLine().Tooltip(name)
		default:
			i := col - 2
			p := &a.pick[i]
			label := ""
			count := 1
			if a.mode == diff {
				count = 2
				if rank := p.rank[k]; rank != 0 {
					sign := "+"
					if rank%2 == 0 {
						sign = "−"
					}
					label = fmt.Sprintf("%d%s", (rank+1)/2, sign)
				}
			}
			locked := a.busy || i == 0 && p.rank[k] == 0 && len(p.order) >= count
			ui.Checkbox(c, &p.values[row], label).Label(fmt.Sprintf("端口 %d %s", k, roles[i])).Disabled(locked).OnChange(func() {
				if i == 0 && p.values[row] && p.rank[k] == 0 && len(p.order) >= count {
					p.values[row] = false
					return
				}
				p.set(k, p.values[row])
			})
		}
	}).Fill().KeepScrollbars(true).Background(theme.Surface).Border(1, theme.Border).Label("端口选择列表")
}
func (a *App) logView(c *ui.Context) {
	ui.Column(c).Fill().Background(ui.Hex("#080c10")).Padding(8).Gap(4).Children(func() {
		ui.Text(c, "状态和日志  ·  "+a.status).Bold().FontSize(12).TextColor(ui.Hex("#95c9d1"))
		ui.List(c, &a.journal, len(a.lines), func(row int) {
			ui.Text(c, a.lines[row]).NoWrap().Padding(1, 3).FontSize(13).TextColor(ui.Hex("#e7eff2"))
		}).Grow(1).MinHeight(0).FillWidth().RowWidth(a.logWidth).KeepScrollbars(true).PaddingBottom(theme.ScrollbarStyle.TrackWidth).PaddingRight(theme.ScrollbarStyle.TrackWidth).Label("状态日志")
	})
}
