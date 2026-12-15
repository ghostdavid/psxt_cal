package desktop

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"psxt_cal/internal/calculation"
)

type plotZoom struct{ left, top, span float64 }

const (
	xTitle  = "频率（GHz）"
	yTitle  = "串扰（dB）"
	axisGap = 4
)

type plotMetrics struct {
	size, tickHeight, titleHeight, peakHeight float32
	xWidth, yWidth                            float32
}

func measurePlot(c *ui.Context, size float32, scale plotScale) plotMetrics {
	style := s.FontSize(size)
	title := s.Of(style, s.FontWeight(s.Semibold))
	width := func(lo, hi float64) float32 {
		margin := (hi - lo) * 0.2
		a := c.ShapeText(tickText(math.Floor(lo-margin)), style, 0)
		b := c.ShapeText(tickText(math.Ceil(hi+margin)), style, 0)
		return max(a.Width, b.Width)
	}
	return plotMetrics{
		size: size, tickHeight: c.ShapeText("0", style, 0).Height,
		titleHeight: max(c.ShapeText(xTitle, title, 0).Height, c.ShapeText(yTitle, title, 0).Height),
		peakHeight:  c.ShapeText("-0.000", s.Of(style, s.FontWeight(s.Bold)), 0).Height,
		xWidth:      width(scale.start/1e9, scale.end/1e9), yWidth: width(scale.low, scale.high),
	}
}

func (m plotMetrics) area(r ui.Rect) ui.Rect {
	left, right := max(m.yWidth+m.titleHeight+3*axisGap, m.xWidth/2+axisGap), m.xWidth/2+axisGap
	top, bottom := m.peakHeight+18, m.tickHeight+m.titleHeight+3*axisGap
	w, h := r.W-left-right, r.H-top-bottom
	const aspectW, aspectH = 16, 10
	scale := max(0, min(w/aspectW, h/aspectH))
	pw, ph := aspectW*scale, aspectH*scale
	return ui.Rect{X: r.X + left + (w-pw)/2, Y: r.Y + top + (h-ph)/2, W: pw, H: ph}
}

func tickText(value float64) string {
	if value == 0 {
		return "0"
	}
	return strconv.FormatFloat(value, 'f', 0, 64)
}

func axisTicks(lo, hi float64, pixels, spacing float32) []float64 {
	intervals := max(1, min(10, int(pixels/spacing)))
	step := 5 * max(1, math.Ceil((hi-lo)/(5*float64(intervals))))
	first := math.Ceil(lo/step) * step
	var ticks []float64
	for i := 0; i <= intervals; i++ {
		v := first + float64(i)*step
		if v > hi {
			break
		}
		ticks = append(ticks, v)
	}
	return ticks
}

func (m plotMetrics) drawAxes(p *ui.Painter, area ui.Rect, scale plotScale) {
	left, right, top, bottom := area.X, area.X+area.W, area.Y, area.Y+area.H
	grid, axis := s.Hex("#dae5e8"), theme.Text
	style := s.FontSize(m.size)
	title := s.Of(style, s.FontWeight(s.Semibold))
	xTicks := axisTicks(scale.start/1e9, scale.end/1e9, area.W, max(m.size*4, m.xWidth+12))
	yTicks := axisTicks(scale.low, scale.high, area.H, m.tickHeight*2)
	var xHeight, yWidth float32
	for _, ghz := range xTicks {
		x := scale.x(area, ghz*1e9)
		p.Line(x, top, x, bottom, 1, grid)
		p.Line(x, bottom-4, x, bottom, 1, axis)
		label := p.ShapeText(tickText(ghz), style, 0)
		p.Text(label, x-label.Width/2, bottom+axisGap, axis)
		xHeight = max(xHeight, label.Height+axisGap)
	}
	for _, db := range yTicks {
		y := scale.y(area, db)
		p.Line(left, y, right, y, 1, grid)
		p.Line(left, y, left+4, y, 1, axis)
		label := p.ShapeText(tickText(db), style, 0)
		p.Text(label, left-axisGap-label.Width, y-label.Height/2, axis)
		yWidth = max(yWidth, label.Width+axisGap)
	}
	p.Border(area, axis, 1, 0)
	xLabel := p.ShapeText(xTitle, title, 0)
	p.Text(xLabel, area.Center().X-xLabel.Width/2, bottom+xHeight+axisGap, axis)
	yLabel := p.ShapeText(yTitle, title, 0)
	cx, cy := left-yWidth-axisGap-yLabel.Height/2, area.Center().Y
	p.Transform(ui.Rotation(-90).Around(cx, cy), func() {
		p.Text(yLabel, cx-yLabel.Width/2, cy-yLabel.Height/2, axis)
	})
}

func (m plotMetrics) drawLegend(p *ui.Painter, area ui.Rect, shown [3]bool, stroke float32) ui.Rect {
	const inset, pad, gap = 8, 6, 6
	style := s.Of(s.FontSize(m.size), s.FontWeight(s.Semibold))
	var width, rowHeight, rows float32
	for i, name := range curveNames {
		if shown[i] {
			label := p.ShapeText(name, style, 0)
			width = max(width, label.Width)
			rowHeight = max(rowHeight, label.Height+2)
			rows++
		}
	}
	line := 2 * m.size
	box := ui.Rect{X: area.X + inset, Y: area.Y + inset, W: 2*pad + line + gap + width, H: 2*pad + rows*rowHeight}
	if rows == 0 || box.W+2*inset > area.W || box.H+2*inset > area.H {
		return ui.Rect{}
	}
	p.Fill(box, theme.Surface.Alpha(0.9), 3)
	p.Border(box, theme.Border, 1, 3)
	x, y := box.X+pad, box.Y+pad+rowHeight/2
	for i, name := range curveNames {
		if !shown[i] {
			continue
		}
		label := p.ShapeText(name, style, 0)
		p.Line(x, y, x+line, y, max(2, stroke), curveColors[i])
		p.Text(label, x+line+gap, y-label.Height/2, curveColors[i])
		y += rowHeight
	}
	return box
}

type plotScale struct {
	shown                 [3]bool
	start, end, low, high float64
}

func (p plotScale) zoomed(z plotZoom) plotScale {
	if z.span < 1 || z.left != 0 || z.top != 0 {
		w, h := p.end-p.start, p.high-p.low
		p.start, p.end = p.start+z.left*w, p.start+(z.left+z.span)*w
		p.low, p.high = p.high-(z.top+z.span)*h, p.high-z.top*h
	}
	return p
}

func (p plotScale) x(r ui.Rect, hz float64) float32 {
	return r.X + float32((hz-p.start)/(p.end-p.start))*r.W
}

func (p plotScale) y(r ui.Rect, db float64) float32 {
	return r.Y + float32((p.high-db)/(p.high-p.low))*r.H
}

func (p plotScale) markX(r ui.Rect, m marker) (float32, bool) {
	if !m.active || r.Empty() || p.start >= p.end || p.low >= p.high {
		return -1, false
	}
	if m.hz < math.Nextafter(p.start, math.Inf(-1)) || m.hz > math.Nextafter(p.end, math.Inf(1)) {
		return -1, false
	}
	return p.x(r, m.hz), true
}

func (p plotScale) markText(r ui.Rect, x float32) string {
	if x <= r.X {
		return strconv.FormatFloat(max(0, p.start)/1e9, 'f', -1, 64)
	}
	if x >= r.X+r.W {
		return strconv.FormatFloat(p.end/1e9, 'f', -1, 64)
	}
	frac := float64(x-r.X) / float64(r.W)
	hz := max(0, p.start+frac*(p.end-p.start))
	digits := max(0, int(math.Ceil(math.Log10(1e9*float64(r.W)/(p.end-p.start))))+1)
	rounded := strconv.FormatFloat(hz/1e9, 'f', digits, 64)
	if v := parseMark(rounded).hz; v < p.start || v > p.end {
		return strconv.FormatFloat(hz/1e9, 'f', -1, 64)
	}
	return rounded
}

func bindPlotNavigation(canvas ui.Element, zoom *ui.Signal[plotZoom], scale *ui.Memo[plotScale], metrics *ui.Memo[plotMetrics], mark *ui.Signal[string]) {
	area := func() ui.Rect {
		bounds := canvas.Bounds()
		return metrics.Peek().area(ui.Rect{W: bounds.W, H: bounds.H})
	}
	hitMark := func(x, y float32) (float32, bool) {
		r := area()
		line, ok := scale.Peek().markX(r, parseMark(mark.Peek()))
		return x - line, ok && y >= r.Y && y <= r.Y+r.H && math.Abs(float64(x-line)) <= 6
	}
	hot := ui.NewSignal(false)
	canvas.Style(s.When(hot, s.Cursor(s.CursorResizeEW)))
	canvas.OnPointerMove(func(x, y float32) {
		_, hit := hitMark(x, y)
		hot.Set(hit)
	})
	canvas.OnHover(func(in bool) {
		if !in {
			hot.Set(false)
		}
	})
	var draggingMark bool
	var offset float32
	var last ui.Point
	canvas.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			last = ui.Point{X: ev.X, Y: ev.Y}
			if ev.Button == 0 {
				offset, draggingMark = hitMark(ev.X, ev.Y)
				hot.Set(draggingMark)
			}
		case ui.PointerMove:
			r := area()
			if r.Empty() {
				return
			}
			switch ev.Button {
			case 0:
				if draggingMark && ev.X != last.X {
					mark.Set(scale.Peek().markText(r, ev.X-offset))
				}
			case 2:
				z := zoom.Peek()
				z.left = z.bound(z.left - float64((ev.X-last.X)/r.W)*z.span)
				z.top = z.bound(z.top - float64((ev.Y-last.Y)/r.H)*z.span)
				zoom.Set(z)
			}
			last = ui.Point{X: ev.X, Y: ev.Y}
		case ui.PointerRelease, ui.PointerCancel:
			draggingMark = false
			hot.Set(false)
		}
	})
	canvas.OnScroll(func(ev ui.ScrollEvent) bool {
		r := area()
		if draggingMark {
			return true
		}
		if ev.DY == 0 || r.Empty() {
			return false
		}
		zoom.Set(zoom.Peek().scroll(r, ev))
		return true
	})
}

func (z plotZoom) bound(offset float64) float64 {
	margin := 0.2 * z.span
	return max(-margin, min(1-z.span+margin, offset))
}

func (z plotZoom) scroll(r ui.Rect, e ui.ScrollEvent) plotZoom {
	factor := 1.25
	if e.DY < 0 {
		factor = 0.8
	}
	if e.Precise {
		factor = math.Exp(max(-0.25, min(0.25, float64(e.DY)/180)))
	}
	span := min(1.0, max(1.0/128, z.span*factor))
	next := plotZoom{span: span}
	if span == 1 {
		return next
	}
	anchor := func(start float64, t float32) float64 {
		return next.bound(start + (z.span-span)*float64(min(1, max(0, t))))
	}
	next.left = anchor(z.left, (e.X-r.X)/r.W)
	next.top = anchor(z.top, (e.Y-r.Y)/r.H)
	return next
}

type peakLabel struct {
	at         ui.Point
	box        ui.Rect
	candidates []ui.Rect
}

func newPeakLabel(at ui.Point, area ui.Rect, w, h, markX float32) peakLabel {
	label := peakLabel{at: at, box: ui.Rect{W: w, H: h}}
	for _, gap := range []float32{18, 34, 54} {
		for _, dy := range []float32{-gap - h, gap, -h / 2} {
			for _, dx := range []float32{gap, -gap - w, -w / 2} {
				if dx == -w/2 && dy == -h/2 {
					continue
				}
				box := ui.Rect{X: at.X + dx, Y: at.Y + dy, W: w, H: h}
				if box.X < area.X+4 || box.Y < area.Y+4 || box.X+w > area.X+area.W-4 || box.Y+h > area.Y+area.H-4 {
					continue
				}
				if markX >= box.X && markX <= box.X+w {
					continue
				}
				label.candidates = append(label.candidates, box)
			}
		}
	}
	return label
}

// Restrict a segment to the horizontal extent of each label before checking its height.
func (l *peakLabel) avoid(x0, y0, x1, y1 float32) {
	if len(l.candidates) == 0 {
		return
	}
	keep := l.candidates[:0]
	for _, r := range l.candidates {
		if !crossesBox(ui.Point{X: x0, Y: y0}, ui.Point{X: x1, Y: y1}, r) {
			keep = append(keep, r)
		}
	}
	l.candidates = keep
}

func placePeaks(labels *[3]peakLabel, area, canvas, legend ui.Rect) {
	var visible []int
	for i, l := range labels {
		if !l.box.Empty() {
			visible = append(visible, i)
		}
	}
	slices.SortStableFunc(visible, func(i, j int) int { return cmp.Compare(labels[i].at.X, labels[j].at.X) })
	var fallback []int
	for k, i := range visible {
		l := &labels[i]
		placed := false
		for _, b := range l.candidates {
			if !legend.Empty() && (!legend.Intersect(b).Empty() || crossesBox(l.at, b.Center(), legend)) {
				continue
			}
			free := true
			for _, j := range visible[:k] {
				prev := labels[j]
				if !prev.box.Intersect(b).Empty() || crossesBox(prev.at, prev.box.Center(), b) || crossesBox(l.at, b.Center(), prev.box) {
					free = false
					break
				}
			}
			if free {
				l.box, placed = b, true
				break
			}
		}
		if !placed {
			fallback = append(fallback, i)
			l.box.Y = area.Y - l.box.H - 10
			l.box.X = area.X
		}
	}
	if len(fallback) == 0 {
		return
	}
	var width float32
	for _, i := range fallback {
		width += labels[i].box.W + 4
	}
	start := canvas.X
	end := canvas.X + canvas.W
	for _, i := range fallback {
		l := &labels[i]
		l.box.X = max(start, min(l.at.X-l.box.W/2, end-width))
		start = l.box.X + l.box.W + 4
		width -= l.box.W + 4
	}
}

func crossesBox(a, b ui.Point, box ui.Rect) bool {
	if a.X > b.X {
		a, b = b, a
	}
	if b.X < box.X || a.X > box.X+box.W {
		return false
	}
	y0, y1 := a.Y, b.Y
	if b.X > a.X {
		slope := (b.Y - a.Y) / (b.X - a.X)
		y0 += max(0, box.X-a.X) * slope
		y1 -= max(0, b.X-box.X-box.W) * slope
	}
	return min(y0, y1) <= box.Y+box.H && max(y0, y1) >= box.Y
}

func drawLeader(p *ui.Painter, l peakLabel, color s.Color) {
	c, pt := l.box.Center(), l.at
	dx, dy := c.X-pt.X, c.Y-pt.Y
	distance := float32(math.Hypot(float64(dx), float64(dy)))
	if distance < 1 {
		return
	}
	ux, uy := dx/distance, dy/distance
	edge := 0.5 / max(float32(math.Abs(float64(ux)))/l.box.W, float32(math.Abs(float64(uy)))/l.box.H)
	var shaft, head ui.Path
	shaft.MoveTo(c.X-ux*edge, c.Y-uy*edge)
	shaft.LineTo(pt.X+ux*8, pt.Y+uy*8)
	p.StrokePath(&shaft, 1.4, color)
	head.MoveTo(pt.X+ux*3, pt.Y+uy*3)
	head.LineTo(pt.X+ux*10-uy*3, pt.Y+uy*10+ux*3)
	head.LineTo(pt.X+ux*10+uy*3, pt.Y+uy*10-ux*3)
	head.Close()
	p.FillPath(&head, color)
}

func drawPeaks(p *ui.Painter, labels *[3]peakLabel, peaks [3]calculation.Point, peakStyle s.Attr) {
	for i, l := range labels {
		if !l.box.Empty() {
			drawLeader(p, l, curveColors[i])
		}
	}
	for i, l := range labels {
		if l.box.Empty() {
			continue
		}
		pt, b, color := l.at, l.box, curveColors[i]
		p.Fill(ui.Rect{X: pt.X - 3, Y: pt.Y - 3, W: 6, H: 6}, color, 3)
		p.Fill(b, color, 2)
		p.Fill(ui.Rect{X: b.X + 1, Y: b.Y + 1, W: b.W - 2, H: b.H - 2}, theme.Surface, 1)
		layout := p.ShapeText(fmt.Sprintf("%.3f", peaks[i].DB[i]), peakStyle, 0)
		center := b.Center()
		p.Text(layout, center.X-layout.Width/2, center.Y-layout.Height/2, color)
	}
}
