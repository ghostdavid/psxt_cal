package desktop

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"psxt_cal/internal/calculation"
)

var curveNames = [3]string{"PSFEXT", "PSNEXT", "PSXT"}
var curveColors = [3]s.Color{s.Hex("#c03827"), s.Hex("#008355"), s.Hex("#2458c4")}

type marker struct {
	hz              float64
	active, invalid bool
}

func (m marker) limit() float64 {
	if m.active {
		return m.hz
	}
	return math.Inf(1)
}

func parseMark(text string) marker {
	text = strings.TrimSpace(text)
	if text == "" {
		return marker{}
	}
	value, err := strconv.ParseFloat(text, 64)
	hz := value * 1e9
	if err != nil || hz < 0 || math.IsInf(hz, 0) || math.IsNaN(hz) {
		return marker{invalid: true}
	}
	return marker{active: true, hz: hz}
}

func (a *App) chartSettings(zoom *ui.Signal[plotZoom]) {
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Height(s.Fill), s.Padding(10), s.Gap(10), s.Background(theme.Surface)).Children(func() {
		ui.Text("功能设置").Style(s.FontWeight(s.Bold), s.TextColor(theme.Accent))
		autoHideScrollbars(ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(8), s.PaddingRight(10))).Children(func() {
			divider := func() { ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(theme.Border)) }
			a.impedanceSettings()
			divider()
			ui.Text("Mark (GHz)").Style(s.FontWeight(s.Semibold))
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.TextInput(a.mark).Placeholder("全频段").Style(s.Grow(1), s.MinWidth(0)).Label("Mark 频率 GHz").Tooltip("输入频率后，可用鼠标左键左右拖动图中虚线")
				ui.Button("清除").OnClick(func() { a.mark.Set("") })
			})
			divider()
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text("曲线粗细").Style(s.FontWeight(s.Semibold))
				ui.Textf("%.1f", a.curveWidth).Style(s.Grow(1))
				ui.Button("默认").OnClick(func() { a.curveWidth.Set(1.7) })
			})
			ui.StepSlider(a.curveWidth, 0.5, 5, 0.1).Style(s.Width(s.Fill)).Label("曲线粗细")
			divider()
			ui.Button("恢复自适应").Style(s.Width(s.Fill)).Disabled(func() bool { return a.plot.Get() == nil }).OnClick(func() { zoom.Set(plotZoom{span: 1}) })
			ui.Text("滚轮缩放 · 中键拖动平移").Style(s.FontSize(12), s.TextColor(theme.TextMuted))
		})
	})
}

func (a *App) chart(zoom *ui.Signal[plotZoom]) {
	ui.DynamicOn(a.plot.Get, func(result *calculation.Result) {
		if result == nil {
			ui.Text(func() string {
				if a.localBusy.Get() {
					return "正在计算曲线…"
				}
				if reason := a.validation(); reason != "" {
					return reason
				}
				return a.status.Get()
			}).Style(s.Padding(16), s.TextColor(theme.TextMuted))
			return
		}
		mark := ui.NewMemo(func() marker { return parseMark(a.mark.Get()) })
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(6), s.Padding(10), s.Background(theme.Surface)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				for i, name := range curveNames {
					if result.Available[i] {
						ui.Checkbox(a.visible[i], name).Style(s.TextColor(curveColors[i]), s.FontWeight(s.Semibold))
					} else {
						ui.Text(name + " —").Style(s.TextColor(theme.TextMuted))
					}
				}
			})
			scale := ui.NewMemo(func() plotScale {
				var shown [3]bool
				for i, on := range a.visible {
					shown[i] = result.Available[i] && on.Get()
				}
				return newPlotScale(result.Points, shown, zoom.Get())
			})
			canvas := ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Label("串扰功率和曲线").Draw(func(p *ui.Painter, r ui.Rect) {
				drawPlot(p, r, result, scale.Peek(), mark.Peek(), float32(a.curveWidth.Peek()))
			})
			bindPlotNavigation(canvas, zoom, scale, a.mark)
			ui.Effect(func() {
				scale.Get()
				a.curveWidth.Get()
				mark.Get()
				canvas.Repaint()
			})
			ui.Text(func() string {
				m := mark.Get()
				if m.invalid {
					return "请输入非负的 Mark 频率（GHz）"
				}
				if !m.active {
					return "全频段最大值"
				}
				if _, ok := result.Maxima(m.hz); !ok {
					return "0 至 Mark 范围内没有采样点"
				}
				return fmt.Sprintf("0 至 %.9g GHz 最大值（含 Mark）", m.hz/1e9)
			}).Style(s.FontWeight(s.Semibold))
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				for i, name := range curveNames {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(6), s.Background(theme.Background)).Children(func() {
						ui.Text(name).Style(s.TextColor(curveColors[i]), s.FontWeight(s.Bold))
						ui.Text(func() string {
							m := mark.Get()
							if m.invalid || !result.Available[i] {
								return "—"
							}
							peaks, ok := result.Maxima(m.limit())
							if !ok {
								return "—"
							}
							peak := peaks[i]
							if math.IsInf(peak.DB[i], -1) {
								return "−∞ dB"
							}
							return fmt.Sprintf("%.3f dB\n%.9g GHz", peak.DB[i], peak.Hz/1e9)
						}).Style(s.FontSize(12))
					})
				}
			})
		})
	})
}

func newPlotScale(points []calculation.Point, shown [3]bool, z plotZoom) plotScale {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, pt := range points {
		for i, v := range pt.DB {
			if shown[i] && !math.IsInf(v, -1) {
				lo = min(lo, v)
				hi = max(hi, v)
			}
		}
	}
	if math.IsInf(lo, 1) {
		return plotScale{shown: shown}
	}
	low, high := math.Floor((lo-1)/5)*5, math.Ceil((hi+1)/5)*5
	start, end := points[0].Hz, points[len(points)-1].Hz
	if start == end {
		start = 0
		if end == 0 {
			end = 1e9
		}
	}
	if z.span < 1 || z.left != 0 || z.top != 0 {
		start, end = start+z.left*(end-start), start+(z.left+z.span)*(end-start)
		low, high = high-(z.top+z.span)*(high-low), high-z.top*(high-low)
	}
	return plotScale{shown: shown, start: start, end: end, low: low, high: high}
}

func drawPlot(p *ui.Painter, r ui.Rect, result *calculation.Result, scale plotScale, m marker, stroke float32) {
	points := result.Points
	area := plotArea(r)
	if area.Empty() {
		return
	}
	label := func(text string, x, y, align float32) {
		layout := p.ShapeText(text, s.FontSize(12), 0)
		p.Text(layout, x-align*layout.Width, y-layout.Height/2, theme.Text)
	}
	shown := scale.shown
	start, end, low, high := scale.start, scale.end, scale.low, scale.high
	if low >= high {
		msg := "当前曲线功率为零（−∞ dB）"
		if shown == [3]bool{} {
			msg = "请勾选要显示的曲线"
		}
		label(msg, r.X+r.W/2, r.Y+r.H/2, 0.5)
		return
	}
	if start >= end {
		return
	}
	left, right, top, bottom := area.X, area.X+area.W, area.Y, area.Y+area.H
	x := func(hz float64) float32 { return scale.x(area, hz) }
	y := func(db float64) float32 { return bottom - float32((db-low)/(high-low))*(bottom-top) }
	grid, axis := s.Hex("#dae5e8"), theme.Text
	nx, ny := max(1, min(10, int((right-left)/95))), max(1, min(10, int((bottom-top)/42)))
	for k := 0; k <= nx; k++ {
		hz := start + (end-start)*float64(k)/float64(nx)
		color := grid
		if k == 0 || k == nx {
			color = axis
		}
		p.Line(x(hz), top, x(hz), bottom, 1, color)
		p.Line(x(hz), bottom-4, x(hz), bottom, 1, axis)
		label(strconv.FormatFloat(hz/1e9, 'g', 7, 64), x(hz), bottom+12, 0.5)
	}
	digits := min(4, max(1, int(math.Ceil(-math.Log10((high-low)/float64(ny))))+1))
	for k := 0; k <= ny; k++ {
		db := low + (high-low)*float64(k)/float64(ny)
		color := grid
		if k == 0 || k == ny {
			color = axis
		}
		p.Line(left, y(db), right, y(db), 1, color)
		p.Line(left, y(db), left+4, y(db), 1, axis)
		label(strconv.FormatFloat(db, 'f', digits, 64), left-6, y(db), 1)
	}
	label("dB", r.X+1, top-19, 0)
	label("频率 (GHz)", (left+right)/2, bottom+32, 0.5)
	markX, showMark := scale.markX(area, m)
	if showMark {
		for yy := top; yy < bottom; yy += 10 {
			p.Line(markX, yy, markX, min(yy+6, bottom), 1.3, theme.Text)
		}
	}
	var labels [3]peakLabel
	peaks, ok := result.Maxima(m.limit())
	annotate := !m.invalid && ok
	if annotate {
		for i, pt := range peaks {
			db := pt.DB[i]
			if !shown[i] || pt.Hz < start || pt.Hz > end || db < low || db > high {
				continue
			}
			layout := p.ShapeText(fmt.Sprintf("%.3f", db), peakStyle, 0)
			labels[i] = newPeakLabel(ui.Point{X: x(pt.Hz), Y: y(db)}, area, layout.Width+10, layout.Height+8, markX)
		}
	}
	p.Clip(area, 0, func() {
		for i, on := range shown {
			if !on {
				continue
			}
			var path ui.Path
			var run int
			var px, py float32
			finish := func() {
				if run == 1 {
					p.Fill(ui.Rect{X: px - 2, Y: py - 2, W: 4, H: 4}, curveColors[i], 2)
				}
				run = 0
			}
			for j, pt := range points {
				if j > 0 && points[j-1].Hz > end {
					break
				}
				if j+1 < len(points) && points[j+1].Hz < start {
					continue
				}
				if math.IsInf(pt.DB[i], -1) {
					finish()
					continue
				}
				prevX, prevY := px, py
				px, py = x(pt.Hz), y(pt.DB[i])
				if run == 0 {
					prevX, prevY = px, py
				}
				if annotate {
					for j := range labels {
						labels[j].avoid(prevX, prevY, px, py)
					}
				}
				if run == 0 {
					path.MoveTo(px, py)
				} else {
					path.LineTo(px, py)
				}
				run++
			}
			finish()
			p.StrokePath(&path, stroke, curveColors[i])
		}
	})
	if annotate {
		drawPeaks(p, &labels, peaks, area, r)
	}
}
