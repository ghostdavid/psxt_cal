package desktop

import (
	"path/filepath"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"psxt_cal/internal/cadence"
)

func message(w *mygo.Window, title, detail string) {
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{Parent: w, Type: mygo.MessageInfo, Title: title, Message: title, Detail: detail, Buttons: []string{"确定"}})
}

func (a *App) waitingDialog() {
	ui.Show(func() bool { return a.operation.Get().waiting() }, func() {
		open := ui.NewSignal(true)
		ui.Watch(open.Get, func(on, _ bool) {
			if !on && a.operation.Peek().waiting() {
				open.Set(true)
			}
		})
		ui.Dialog(open, func(panel ui.Element) {
			panel.Label(a.status).Style(s.Width(380))
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Spinner().Label(a.status).Style(s.TextColor(theme.Accent))
				ui.Text(a.status).Style(s.FontWeight(s.Bold)).Focusable().AutoFocus()
			})
			if a.backend.Peek() == localMode {
				ui.Button("取消任务").Style(s.AlignSelf(s.End)).OnClick(a.stopWaiting)
				return
			}
			ui.Text("正在等待 Cadence 软件响应，请耐心等待。")
			ui.Button("停止等待").Style(s.AlignSelf(s.End)).Tooltip("断开本次会话，暂时保留 Cadence；重新加载或退出工具时将关闭它").OnClick(a.stopWaiting)
		})
	})
}

func (a *App) showDebug() {
	if a.debugWindow != nil {
		a.debugWindow.Focus()
		return
	}
	var w *mygo.Window
	dark := *ui.DarkTheme()
	dark.Background = s.Hex("#080c10")
	w = a.newWindow(mygo.WindowOptions{Title: "调试模式 · Cadence 命令", Parent: a.win, SkipTaskbar: true, AlwaysOnTop: a.isTopmost(), BackgroundColor: "#080c10", Width: 900, Height: 460, MinWidth: 400, MinHeight: 220}, &dark, func() {
		ui.Shortcut(0, ui.KeyEscape, func() { w.Close() })
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(8), s.Gap(6), s.Background(s.Hex("#080c10"))).Children(func() {
			text := ui.TextAreaBuffer(a.debugCommands).ReadOnly(true)
			autoHideScrollbars(text.Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Font("Consolas"), s.FontSize(14), s.NoWrap(true), s.Background(s.Hex("#080c10")), s.TextColor(s.Hex("#e7eff2")))).Label("已发送的 Cadence 命令")
			follow := func() {
				end := a.debugCommands.Len()
				text.SetTextSelection(end, end)
			}
			follow()
			ui.Watch(a.debugCommands.Edits, func(_, _ uint64) {
				if start, end := text.TextSelection(); start == end {
					follow()
				}
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("清空").OnClick(func() { a.debugCommands.Set("") })
				ui.Button("关闭").OnClick(func() { w.Close() })
			})
		})
	})
	a.debugWindow = w
	w.OnClosed(func() {
		a.debugWindow = nil
		a.debugEnabled.Set(false)
	})
}

func (a *App) bindScale(c *ui.Context) {
	ui.Effect(func() { c.SetZoom(float32(a.fontScale.Get() / 100)) })
}

func (a *App) appearanceSettings() {
	row := func(label string, v *ui.Signal[float64], lo, hi, step, def float64, format string) {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(s.Width(112))
			ui.StepSlider(v, lo, hi, step).Style(s.Grow(1), s.MinWidth(60)).Label(label)
			ui.Textf(format, v).Style(s.Width(56))
			ui.Button("默认").OnClick(func() { v.Set(def) })
		})
	}
	row("全局字体缩放", a.fontScale, 80, 130, 5, 100, "%.0f%%")
	row("主窗口透明度", a.transparency, 0, 80, 1, 0, "%.0f%%")
}

func (a *App) showSettings() {
	var w *mygo.Window
	const localOption = localMode + "（推荐）"
	initial := a.backend.Peek()
	if initial == localMode {
		initial = localOption
	}
	selection := ui.NewSignal(initial)
	w = a.newWindow(mygo.WindowOptions{Title: "全局设置", Parent: a.win, Modal: true, SkipTaskbar: true, Width: 840, Height: 620, MinWidth: 610, MinHeight: 320}, theme, func() {
		ui.Shortcut(0, ui.KeyEscape, func() { w.Close() })
		mode := ui.NewMemo(func() string {
			if selection.Get() == localOption {
				return localMode
			}
			return cadenceMode
		})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(16), s.Gap(12)).Children(func() {
			autoHideScrollbars(ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(12))).Children(func() {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Text("工作模式").Style(s.FontWeight(s.Bold))
					ui.Select(selection, []string{localOption, cadenceMode}).Style(s.Width(210)).Label("工作模式").OnChange(func() {
						if mode.Peek() == cadenceMode {
							a.detectCadence()
						}
					})
				})
				a.appearanceSettings()
				ui.Show(func() bool { return mode.Get() == localMode }, a.threadSettings)
				ui.Show(func() bool { return mode.Get() == cadenceMode }, func() {
					fallback, _ := cadence.DefaultEntryDir()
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
					ui.Text(`选择此模式时自动识别 Cadence；未找到或识别有误时，可在安装盘的 \Cadence\Sigrity+版本号\tools\bin 下手动指定。`).Style(s.FontSize(12), s.TextColor(theme.TextMuted))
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
					ui.Row().Style(s.Gap(16), s.Align(s.Center)).Children(func() {
						inactive := func() bool { return a.backend.Get() != cadenceMode }
						ui.Switch(a.cadenceTopmost, "窗口置顶").Disabled(inactive).Tooltip("切换主窗口和调试窗口置顶").OnChange(a.applyTopmost)
						ui.Switch(a.debugEnabled, "调试模式").Disabled(inactive).OnChange(a.toggleDebug)
					})
					ui.Text("打开独立命令窗，显示实际传给 Cadence 的业务 API 调用。").Style(s.FontSize(12), s.TextColor(theme.TextMuted))
				})
				ui.Text("所有设置仅在本次启动有效").Style(s.TextColor(theme.TextMuted))
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return mode.Get() != a.backend.Get() }, func() {
					ui.Text(func() string {
						if mode.Get() == localMode {
							return "切换会关闭本工具启动的 Cadence，请先保存结果。"
						}
						return "切换后请重新加载 S 参数。"
					}).Style(s.Grow(1), s.MinWidth(0))
					ui.PrimaryButton("切换模式").OnClick(func() { a.changeBackend(mode.Peek()); w.Close() })
				})
				ui.Button("关闭").OnClick(func() { w.Close() })
			})
		})
	})
}

func (a *App) showAbout(parent *mygo.Window) {
	var w *mygo.Window
	closeWin := func() { w.Close() }
	w = a.newWindow(mygo.WindowOptions{Title: "关于", Parent: parent, Modal: true, SkipTaskbar: true, Width: 740, Height: 540, MinWidth: 420, MinHeight: 260}, theme, func() {
		ui.Shortcut(0, ui.KeyEscape, closeWin)
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(16), s.Gap(12)).Children(func() {
			text := ui.TextArea(a.about).ReadOnly(true)
			text.SetTextSelection(0, 0)
			autoHideScrollbars(text.Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))).Label("许可证和第三方调用声明")
			ui.Button("关闭").Style(s.AlignSelf(s.End)).AutoFocus().OnClick(closeWin)
		})
	})
}
