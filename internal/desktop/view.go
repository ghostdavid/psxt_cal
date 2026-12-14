package desktop

import (
	"fmt"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"psxt_cal_sigrity/internal/touchstone"
)

var theme = func() *ui.Theme {
	t := *ui.LightTheme()
	t.Font = "Microsoft YaHei UI"
	t.FontSize = 14
	t.Accent = s.Hex("#12677a")
	t.Focus = t.Accent
	t.Background = s.Hex("#f4f7f8")
	t.Text = s.Hex("#19343a")
	t.Border = s.Hex("#bacbd0")
	t.ScrollbarStyle = ui.ScrollbarStyle{TrackWidth: 10, ThumbWidth: 7, Track: s.Hex("#d7e1e4"), Thumb: s.Hex("#789198"), Square: true}
	return &t
}()

var columns = []ui.TableColumn{
	{Title: "序号", Width: 72, MinWidth: 56, Align: s.Center},
	{Title: "端口注释名", MinWidth: 128, Align: s.End},
	{Title: roles[0], Width: 98, MinWidth: 94, Align: s.Center},
	{Title: roles[1], Width: 98, MinWidth: 86, Align: s.Center},
	{Title: roles[2], Width: 98, MinWidth: 86, Align: s.Center},
}

func (a *App) view() {
	c := ui.Current()
	c.SetTheme(theme)
	logHeight := defaultLogHeight(c)
	a.split = ui.NewSignal(logHeight)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(14), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return a.operation.Get() == loading }, func() {
				ui.Button("停止等待").Tooltip("断开本次会话，暂时保留 Cadence；重新加载或退出工具时将关闭它").OnClick(a.stopWaiting)
			}, func() {
				ui.Button("加载 S 参数").Tooltip("重新加载会先关闭本工具打开的旧 Cadence 窗口").Disabled(func() bool { return a.operation.Get() != idle }).OnClick(a.choose)
			})
			ui.TextInput(a.path).Placeholder("尚未选择 .sNp 文件").ReadOnly(true).Style(s.Grow(1), s.MinWidth(0)).Label("S 参数文件路径").Tooltip(a.path)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text("设置计算模式")
			ui.Select(a.mode, []string{single, diff}).Style(s.Width(118)).Label("计算模式").Disabled(func() bool { return a.operation.Get() != idle }).OnChange(a.setMode)
			ui.Show(func() bool { return a.mode.Get() == diff }, func() {
				ui.Text("每列按勾选顺序两两配对：先 +，后 −").Style(s.FontSize(12), s.TextColor(theme.TextMuted), s.SingleLine(true))
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text("端口选择列表").Style(s.FontWeight(s.Bold))
			ui.PrimaryButton("计算").Disabled(func() bool {
				return a.operation.Get() != idle || a.session.Get() == nil || a.validation() != ""
			}).Tooltip(a.validation).OnClick(a.calculate)
			ui.Text(a.selectionInfo).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(theme.TextMuted))
		})
		ui.SplitVertical(a.split, func() { a.portTable() }, func() { a.logView() }).Second().Limits(ui.SplitLimits{FirstMin: 80, SecondMin: 68}).Reset(logHeight).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button(func() string {
				if a.topmost.Get() {
					return "窗口置顶"
				}
				return "未置顶"
			}).Selected(a.topmost).Tooltip("切换窗口置顶").OnClick(a.toggleTopmost)
			transparency := ui.NewSignal(0.0)
			ui.Text("透明度")
			ui.StepSlider(transparency, 0, 80, 1).Style(s.Width(128)).Label("主窗口透明度").Tooltip("0% 为完全不透明")
			ui.Textf("%.0f%%", transparency).Style(s.Width(40), s.SingleLine(true))
			ui.Watch(transparency.Get, func(value, prev float64) {
				if value != prev {
					a.win.SetOpacity(1 - value/100)
				}
			})
			ui.Box().Style(s.Grow(1))
			stopping := func() bool { return a.operation.Get() == replacing }
			ui.Button("设置").Disabled(stopping).OnClick(a.showSettings)
			ui.Button(a.credit).Tooltip("关于").Disabled(stopping).OnClick(func() { a.showAbout(a.win) })
		})
	})
}

func (a *App) selectionInfo() string {
	counts := a.counts.Get()
	doc := a.doc.Get()
	if doc == nil {
		return ""
	}
	text := fmt.Sprintf("共 %d 个端口  ·  Victim %d  /  FEXT %d  /  NEXT %d", len(doc.Names), counts[0], counts[1], counts[2])
	if reason := validateCounts(a.mode.Get(), counts); reason != "" {
		text += "   ·   " + reason
	}
	return text
}

func (a *App) validation() string {
	return validateCounts(a.mode.Get(), a.counts.Get())
}

func (a *App) portLabel(i, port int) string {
	a.counts.Get()
	p := &a.pick[i]
	if a.mode.Get() != diff {
		return ""
	}
	rank := p.rank[port]
	if rank == 0 {
		return ""
	}
	sign := "+"
	if rank%2 == 0 {
		sign = "−"
	}
	return fmt.Sprintf("%d%s", (rank+1)/2, sign)
}

func (a *App) portColor(port int) s.Attr {
	return s.Of(
		s.When(a.pick[0].box(port), s.TextColor(s.Hex("#1453bc"))),
		s.When(a.pick[1].box(port), s.TextColor(s.Hex("#bd2525"))),
		s.When(a.pick[2].box(port), s.TextColor(s.Hex("#08723c"))),
	)
}

func (a *App) portTable() {
	c := ui.Current()
	ui.DynamicOn(a.doc.Get, func(doc *touchstone.Document) {
		if doc == nil {
			ui.Text("加载 S 参数后显示端口列表").Style(s.Padding(12), s.TextColor(theme.TextMuted))
			return
		}
		selected := ui.NewSet[int]()
		ports := make([]int, len(doc.Names))
		for i := range ports {
			ports[i] = i + 1
		}
		tableColumns := slices.Clone(columns)
		width := c.ShapeText(columns[1].Title, s.FontWeight(s.Semibold), 0).Width
		for _, name := range doc.Names {
			width = max(width, c.ShapeText(name, s.SingleLine(true), 0).Width)
		}
		tableColumns[1].Width = width + 20
		busy := func() bool { return a.operation.Get() != idle }
		table := ui.Table(ports, func(port int) int { return port }, tableColumns, func(port, col int) {
			switch col {
			case 0:
				ui.Text(strconv.Itoa(port)).Style(s.SingleLine(true), a.portColor(port))
			case 1:
				name := doc.Names[port-1]
				ui.Text(name).Style(s.Width(s.Fill), s.TextAlign(s.End), s.SingleLine(true), a.portColor(port)).Tooltip(name)
			default:
				i := col - 2
				p := &a.pick[i]
				box := p.box(port)
				ui.Checkbox(box, "").Label(fmt.Sprintf("端口 %d %s", port, roles[i])).Disabled(func() bool {
					return a.operation.Get() != idle || i == 0 && !box.Get() && a.counts.Get()[0] >= victimCount(a.mode.Get())
				}).OnChange(func() { a.setPorts(i, []int{port}, box.Peek()) }).Children(func() {
					ui.Show(func() bool { return box.Get() && a.mode.Get() == diff }, func() {
						ui.Text(func() string { return a.portLabel(i, port) }).Style(s.SingleLine(true))
					})
				})
			}
		}).RowHeight(30).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Surface), s.BorderWidth(1), s.BorderColor(theme.Border)).Label("端口选择列表")
		table.SelectMany(selected).CellMenu(func(m *ui.Menu, _, _ int) {
			chosen := selected.PeekKeys()
			slices.Sort(chosen)
			for i, role := range roles {
				n := len(chosen)
				if i == 0 {
					n = len(a.availableVictims(chosen))
				}
				m.Item(fmt.Sprintf("设为 %s（%d 个端口）", role, n)).Disabled(n == 0 || a.operation.Peek() != idle).OnClick(func() {
					if a.doc.Peek() == doc && a.operation.Peek() == idle {
						a.setPorts(i, chosen, true)
					}
				})
			}
		}).HeaderCell(func(_ ui.Element, col int) {
			if col < 2 {
				return
			}
			i := col - 2
			state := a.pick[i].header
			label := "全选或取消全选 " + roles[i]
			ui.CheckboxState(state, "").Label(label).Tooltip(label).Disabled(busy).OnChange(func() {
				a.setPorts(i, ports, state.Peek() == ui.CheckOn)
			})
		})
		table.Rows.SelectionColor(s.Hex("#d3eaf6"))
		autoHideScrollbars(table.Rows.Element)
		table.Rows.Dividers(s.Rule{Width: 1, Color: theme.Border})
	})
}

func defaultLogHeight(c *ui.Context) float32 {
	titleHeight := c.ShapeText("状态和日志", s.Of(s.FontSize(12), s.FontWeight(s.Bold)), 0).Height
	lineHeight := c.ShapeText("状态", s.FontSize(13), 0).Height + 2
	return 16 + titleHeight + 4 + 3*lineHeight + theme.ScrollbarStyle.TrackWidth
}

func (a *App) logView() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Hex("#080c10")), s.Padding(8), s.Gap(4)).Children(func() {
		ui.Text(func() string { return "状态和日志  ·  " + a.status.Get() }).Style(s.FontWeight(s.Bold), s.FontSize(12), s.TextColor(s.Hex("#95c9d1")))
		log := ui.List(a.lines, func(line logLine) uint64 { return line.id }, func(line logLine, _ ui.ListRow) {
			ui.Text(line.text).Style(s.NoWrap(true), s.Padding(1, 3), s.FontSize(13), s.TextColor(s.Hex("#e7eff2")))
		}).FollowEnd().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(0, theme.ScrollbarStyle.TrackWidth, theme.ScrollbarStyle.TrackWidth, 0)).RowWidth(a.logWidth).Label("状态日志")
		autoHideScrollbars(log.Element)
	})
}
