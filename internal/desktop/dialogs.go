package desktop

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"psxt_cal_sigrity/internal/cadence"
)

func message(w *mygo.Window, title, detail string) {
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: w, Type: mygo.MessageInfo, Title: title, Message: title, Detail: detail, Buttons: []string{"确定"}})
}
func (a *App) showSettings() {
	var w *mygo.Window
	w = mygo.NewWindow(mygo.WindowOptions{Title: "设置", Parent: a.win, Modal: true, SkipTaskbar: true, Width: 840, Height: 400, MinWidth: 610, MinHeight: 320, Content: ui.View(func(c *ui.Context) {
		c.SetTheme(theme)
		c.OnWindowShortcut(0, ui.KeyEscape, func() { w.Close() })
		ui.Column(c).Fill().Padding(16).Gap(12).Children(func() {
			ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Gap(12).Children(func() {
				ui.Text(c, "Cadence").Bold()
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Button(c, "选择 Cadence 执行程序").OnClick(func() {
						dir := ""
						if filepath.IsAbs(a.opts.Exe) {
							dir = filepath.Dir(a.opts.Exe)
						}
						p, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: w, Title: "选择 Cadence 执行程序", DefaultPath: dir, Filters: []mygo.FileFilter{{Name: "应用程序", Extensions: []string{"exe"}}}})
						if e != nil {
							message(w, "无法选择执行程序", e.Error())
						} else if len(p) == 1 {
							a.opts.Exe = p[0]
						}
					})
					ui.TextInput(c, &a.opts.Exe).Grow(1).MinWidth(0).Label("Cadence 执行程序路径").Placeholder("选择或粘贴 Cadence EXE 的完整路径")
				})
				ui.Text(c, `启动时自动识别 Cadence；未找到或识别有误时，可在安装盘的 \Cadence\Sigrity+版本号\tools\bin 下手动指定。`).FontSize(12).TextColor(theme.TextMuted)
				dir := a.opts.EntryDir
				if dir == "" {
					dir, _ = cadence.DefaultEntryDir()
				}
				dirLabel := dir
				if dirLabel == "" {
					dirLabel = "未获取到默认目录，请选择"
				}
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "中间 Python 入口文件释放目录").SingleLine()
					ui.Button(c, dirLabel).Grow(1).MinWidth(0).Justify(ui.Start).Tooltip(cadence.EntryPath(dir)).OnClick(func() {
						p, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: w, Title: "选择入口文件释放目录", Directory: true, DefaultPath: dir})
						if e == nil && len(p) == 1 {
							v := filepath.Clean(p[0])
							if e = cadence.CheckEntryDir(v); e == nil {
								a.opts.EntryDir = v
							}
						}
						if e != nil {
							message(w, "无法使用该目录", e.Error())
						}
					})
					ui.Button(c, "恢复默认目录").Disabled(a.opts.EntryDir == "").OnClick(func() { a.opts.EntryDir = "" })
				})
				ui.Text(c, "执行程序和入口目录在下次加载 S 参数时生效。").FontSize(12).TextColor(theme.TextMuted)
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "线程数")
					v := float64(a.threads)
					ui.NumberInput(c, &v, 1, float64(a.maxThreads), 1).Label("本地公式生成线程数").Width(100).OnChange(func() { a.threads = max(1, min(int(v), a.maxThreads)) })
					ui.Text(c, fmt.Sprintf("自动：%d　最大：%d", a.autoThreads, a.maxThreads)).TextColor(theme.TextMuted)
					ui.Button(c, "恢复自动").Disabled(a.threads == a.autoThreads).OnClick(func() { a.threads = a.autoThreads })
				})
				ui.Text(c, "线程数用于本地公式生成；向 Cadence 提交的命令始终串行。").FontSize(12).TextColor(theme.TextMuted)
				ui.Text(c, "所有设置仅在本次启动有效").TextColor(theme.TextMuted)
			})
			ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
				ui.Button(c, "关闭").OnClick(func() { w.Close() })
				ui.Button(c, a.credit).Tooltip("关于").OnClick(func() { a.showAbout(w) })
			})
		})
	})})
}
func (a *App) showAbout(parent *mygo.Window) {
	body := "软件版本：v" + mygo.App.Version() + "\n以下是许可证和第三方调用声明\n\n" + "加载 S 参数、选择矩阵和计算 PSFEXT、PSNEXT、PSXT 曲线时，调用本机安装的 Cadence Sigrity 及其 curvedb 接口。Cadence 不随本工具分发，需要用户自行安装并具备有效许可证。端口注释识别与表达式准备在本地完成。\n\n" + a.licenses
	var w *mygo.Window
	first := true
	closeWin := func() { w.Close() }
	w = mygo.NewWindow(mygo.WindowOptions{Title: "关于", Parent: parent, Modal: true, SkipTaskbar: true, Width: 740, Height: 540, MinWidth: 420, MinHeight: 260, Content: ui.View(func(c *ui.Context) {
		c.SetTheme(theme)
		c.OnWindowShortcut(0, ui.KeyEscape, closeWin)
		ui.Column(c).Fill().Padding(16).Gap(12).Children(func() {
			text := ui.TextArea(c, &body).Label("许可证和第三方调用声明").ReadOnly(true).FillWidth().Grow(1).MinHeight(0).KeepScrollbars(true)
			if first {
				text.SetTextSelection(0, 0)
				first = false
			}
			ui.Button(c, "关闭").AlignSelf(ui.End).AutoFocus().OnClick(closeWin)
		})
	})})
}
