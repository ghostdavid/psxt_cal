package desktop

import (
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"psxt_cal/internal/touchstone"
)

func fileOhms(d *touchstone.Document) string {
	if d == nil || d.ReferenceError != nil {
		return ""
	}
	if z := d.CommonOhms(); z != 0 {
		return strconv.FormatFloat(z, 'f', -1, 64)
	}
	return "逐端口"
}

func targetOhms(text string, doc *touchstone.Document) (float64, string) {
	text = strings.TrimSpace(text)
	if doc == nil {
		return 0, ""
	}
	if doc.ReferenceError != nil {
		return 0, doc.ReferenceError.Error()
	}
	if text == "逐端口" && doc.CommonOhms() == 0 {
		return 0, ""
	}
	z, err := strconv.ParseFloat(text, 64)
	if err != nil || !(z > 0) || math.IsInf(z, 0) {
		return 0, "请输入大于 0 的阻抗（Ω）"
	}
	if z == doc.CommonOhms() {
		return 0, ""
	}
	return z, ""
}

func (a *App) impedanceSettings() {
	ui.Text("端口归一化 (Ω)").Style(s.FontWeight(s.Semibold))
	ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.TextInput(a.ohms).OnChange(a.scheduleLocal).Style(s.Grow(1), s.MinWidth(0)).Label("端口归一化阻抗").Tooltip("所有单端端口的目标参考阻抗")
		ui.Button("恢复原值").OnClick(func() {
			a.ohms.Set(fileOhms(a.doc.Peek()))
			a.scheduleLocal()
		})
	})
	info := func() string {
		d := a.doc.Get()
		if d == nil {
			return "加载后识别"
		}
		if _, reason := targetOhms(a.ohms.Get(), d); reason != "" {
			return reason
		}
		if d.CommonOhms() == 0 {
			return "逐端口 · 悬停端口名查看"
		}
		return d.ReferenceSource + "：" + fileOhms(d) + " Ω"
	}
	ui.Text(info).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(theme.TextMuted)).Tooltip(info)
}
