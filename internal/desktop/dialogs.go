package desktop

import (
	"path/filepath"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"psxt_cal_sigrity/internal/cadence"
)

func message(w *mygo.Window, title, detail string) {
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: w, Type: mygo.MessageInfo, Title: title, Message: title, Detail: detail, Buttons: []string{"确定"}})
}

func (a *App) showSettings() {
	var w *mygo.Window
	fallback, _ := cadence.DefaultEntryDir()
	w = mygo.NewWindow(mygo.WindowOptions{Title: "设置", Parent: a.win, Modal: true, SkipTaskbar: true, Width: 840, Height: 400, MinWidth: 610, MinHeight: 320, Content: ui.View(func() {
		c := ui.Current()
		c.SetTheme(theme)
		ui.Shortcut(0, ui.KeyEscape, func() { w.Close() })
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(12)).Children(func() {
				ui.Text("Cadence").Style(s.FontWeight(s.Bold))
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Button("选择 Cadence 执行程序").OnClick(func() {
						exe := a.exe.Peek()
						dir := ""
						if filepath.IsAbs(exe) {
							dir = filepath.Dir(exe)
						}
						p, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: w, Title: "选择 Cadence 执行程序", DefaultPath: dir, Filters: []mygo.FileFilter{{Name: "应用程序", Extensions: []string{"exe"}}}})
						if e != nil {
							message(w, "无法选择执行程序", e.Error())
						} else if len(p) == 1 {
							a.exe.Set(p[0])
						}
					})
					ui.TextInput(a.exe).Placeholder("选择或粘贴 Cadence EXE 的完整路径").Style(s.Grow(1), s.MinWidth(0)).Label("Cadence 执行程序路径")
				})
				ui.Text(`启动时自动识别 Cadence；未找到或识别有误时，可在安装盘的 \Cadence\Sigrity+版本号\tools\bin 下手动指定。`).Style(s.FontSize(12), s.TextColor(theme.TextMuted))
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("中间 Python 入口文件释放目录").Style(s.SingleLine(true))
					ui.Button(func() string {
						dir := a.entryDir.Get()
						if dir == "" {
							dir = fallback
						}
						if dir == "" {
							return "未获取到默认目录，请选择"
						}
						return dir
					}).Style(s.Grow(1), s.MinWidth(0), s.Justify(s.Start)).Tooltip(func() string {
						dir := a.entryDir.Get()
						if dir == "" {
							dir = fallback
						}
						return cadence.EntryPath(dir)
					}).OnClick(func() {
						dir := a.entryDir.Peek()
						if dir == "" {
							dir = fallback
						}
						p, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: w, Title: "选择入口文件释放目录", Directory: true, DefaultPath: dir})
						if e == nil && len(p) == 1 {
							v := filepath.Clean(p[0])
							if e = cadence.CheckEntryDir(v); e == nil {
								a.entryDir.Set(v)
							}
						}
						if e != nil {
							message(w, "无法使用该目录", e.Error())
						}
					})
					ui.Button("恢复默认目录").Disabled(func() bool { return a.entryDir.Get() == "" }).OnClick(func() { a.entryDir.Set("") })
				})
				ui.Text("执行程序和入口目录在下次加载 S 参数时生效。").Style(s.FontSize(12), s.TextColor(theme.TextMuted))
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Text("线程数")
					ui.NumberInput(a.threads, 1, float64(a.maxThreads), 1).Label("本地公式生成线程数").Style(s.Width(100))
					ui.Textf("自动：%d　最大：%d", a.autoThreads, a.maxThreads).Style(s.TextColor(theme.TextMuted))
					ui.Button("恢复自动").Disabled(func() bool { return int(a.threads.Get()) == a.autoThreads }).OnClick(func() { a.threads.Set(float64(a.autoThreads)) })
				})
				ui.Text("线程数用于本地公式生成；向 Cadence 提交的命令始终串行。").Style(s.FontSize(12), s.TextColor(theme.TextMuted))
				ui.Text("所有设置仅在本次启动有效").Style(s.TextColor(theme.TextMuted))
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("关闭").OnClick(func() { w.Close() })
				ui.Button(a.credit).Tooltip("关于").OnClick(func() { a.showAbout(w) })
			})
		})
	})})
}

func (a *App) showAbout(parent *mygo.Window) {
	var w *mygo.Window
	closeWin := func() { w.Close() }
	w = mygo.NewWindow(mygo.WindowOptions{Title: "关于", Parent: parent, Modal: true, SkipTaskbar: true, Width: 740, Height: 540, MinWidth: 420, MinHeight: 260, Content: ui.View(func() {
		c := ui.Current()
		c.SetTheme(theme)
		ui.Shortcut(0, ui.KeyEscape, closeWin)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
			text := ui.TextArea(a.about).ReadOnly(true)
			text.SetTextSelection(0, 0)
			text.Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).KeepScrollbars(true).Label("许可证和第三方调用声明")
			ui.Button("关闭").Style(s.AlignSelf(s.End)).AutoFocus().OnClick(closeWin)
		})
	})})
}
