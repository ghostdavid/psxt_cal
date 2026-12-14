package desktop

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const titleBarHeight = 42

func (a *App) newWindow(opts mygo.WindowOptions, palette *ui.Theme, body func()) *mygo.Window {
	opts.TitleBarStyle = mygo.TitleBarHidden
	opts.TitleBarHeight = titleBarHeight
	opts.Content = ui.View(func() {
		c := ui.Current()
		c.SetTheme(palette)
		a.bindScale(c)
		bar := c.TitleBar()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Row().DragWindow().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9), s.Dynamic(func() s.Attr {
				b := bar.Get()
				return s.Of(s.Height(max(b.Height, 32)), s.Padding(0, b.Right+12, 0, b.Left+14))
			})).Children(func() {
				if a.icon != nil {
					ui.Image(a.icon).Style(s.Width(24), s.Height(24))
				}
				ui.Text(opts.Title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.SingleLine(true), s.MinWidth(0))
			})
			body()
		})
	})
	w := mygo.NewWindow(opts)
	if palette.Dark {
		w.SetWindowButtonsTheme(mygo.ThemeDark)
	} else {
		w.SetWindowButtonsTheme(mygo.ThemeLight)
	}
	return w
}
