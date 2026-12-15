package desktop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"psxt_cal/internal/cadence"
	"psxt_cal/internal/calculation"
	"psxt_cal/internal/touchstone"
)

const title = "S参数PowerSum串扰计算"
const single, diff = "单端模式", "差分模式"

var roles = [...]string{"Victim", "FEXT", "NEXT"}

type operation int

const (
	idle operation = iota
	loading
	calculating
	replacing
)

func (op operation) waiting() bool {
	return op == loading || op == calculating
}

type checks struct {
	order  []int // 1-based, in the order that the user checked them
	rank   map[int]int
	boxes  []*ui.Signal[bool]
	header *ui.Signal[ui.CheckState]
}

func (p *checks) add(ports []int) {
	for _, port := range ports {
		if p.rank[port] == 0 {
			p.order = append(p.order, port)
			p.rank[port] = len(p.order)
		}
		if box := p.boxes[port-1]; box != nil {
			box.Set(true)
		}
	}
}

func (p *checks) remove(ports []int) {
	first := len(p.order)
	for _, port := range ports {
		if rank := p.rank[port]; rank != 0 {
			first = min(first, rank-1)
			delete(p.rank, port)
			if box := p.boxes[port-1]; box != nil {
				box.Set(false)
			}
		}
	}
	kept := p.order[:first]
	for _, port := range p.order[first:] {
		if p.rank[port] != 0 {
			kept = append(kept, port)
			p.rank[port] = len(kept)
		}
	}
	p.order = kept
}

func (p *checks) box(port int) *ui.Signal[bool] {
	if p.boxes[port-1] == nil {
		p.boxes[port-1] = ui.NewSignal(p.rank[port] != 0)
	}
	return p.boxes[port-1]
}

type logLine struct {
	id   uint64
	text string
}

type cadenceLaunch struct {
	ready    chan struct{}
	fastExit chan struct{}
	session  *cadence.Session // published by closing ready, including after a failed connection
}

type App struct {
	win                               *mygo.Window
	life                              context.Context
	stop, detach                      context.CancelFunc
	generation                        uint64
	confirming, closing               bool
	pendingPicker                     *string
	credit                            string
	icon                              *ui.Bitmap
	exe, entryDir, path, mode, status *ui.Signal[string]
	operation                         *ui.Signal[operation]
	doc                               *ui.Signal[*touchstone.Document]
	session                           *ui.Signal[*cadence.Session]
	pick                              [3]checks
	counts                            *ui.Signal[[3]int]
	split                             *ui.Signal[float32]
	lines                             *ui.Signal[[]logLine]
	logWidth                          *ui.Signal[float64]
	debugCommands                     *ui.TextBuffer
	debugEnabled, cadenceTopmost      *ui.Signal[bool]
	debugWindow                       *mygo.Window
	launch                            *cadenceLaunch
	about                             *ui.Signal[string]
	nextLogID                         uint64
	backend                           *ui.Signal[string]
	readers, workers                  *ui.Signal[float64]
	plot                              *ui.Signal[*calculation.Result]
	fontScale, transparency           *ui.Signal[float64]
	chartFont, curveWidth             *ui.Signal[float64]
	localBusy                         *ui.Signal[bool]
	cancelLocal                       func()
	ohms, mark                        *ui.Signal[string]
	visible                           [3]*ui.Signal[bool]
}

func Run(credit, licenses string, icon []byte) error {
	life, stop := context.WithCancel(context.Background())
	defer stop()
	a := &App{
		life: life, stop: stop, credit: cmp.Or(credit, "关于"),
		backend: ui.NewSignal(localMode), readers: ui.NewSignal(threadLimit()), workers: ui.NewSignal(threadLimit()),
		ohms: ui.NewSignal(""),
		plot: ui.NewSignal[*calculation.Result](nil), localBusy: ui.NewSignal(false), mark: ui.NewSignal(""),
		fontScale: ui.NewSignal(100.0), transparency: ui.NewSignal(0.0),
		chartFont: ui.NewSignal(defaultChartFont), curveWidth: ui.NewSignal(1.7),
		visible: [3]*ui.Signal[bool]{ui.NewSignal(true), ui.NewSignal(true), ui.NewSignal(true)},
		exe:     ui.NewSignal(""), entryDir: ui.NewSignal(""), path: ui.NewSignal(""),
		mode: ui.NewSignal(single), status: ui.NewSignal("等待加载 S 参数"), operation: ui.NewSignal(idle),
		doc: ui.NewSignal[*touchstone.Document](nil), session: ui.NewSignal[*cadence.Session](nil),
		counts: ui.NewSignal([3]int{}),
		lines:  ui.NewSignalFunc([]logLine(nil), nil), logWidth: ui.NewSignal(0.0), debugCommands: ui.NewTextBuffer(""), debugEnabled: ui.NewSignal(false), cadenceTopmost: ui.NewSignal(true),
		about: ui.NewSignal(title + " · " + mygo.App.Name() + "\n软件版本：v" + mygo.App.Version() + "\n以下是许可证和第三方调用声明\n\n" + licenses),
	}
	a.log("就绪。请选择一个 .sNp 文件。")
	mygo.App.WhenReady(func() {
		a.icon, _ = ui.DecodeBitmap(icon)
		a.win = a.newWindow(mygo.WindowOptions{Title: title, Maximized: true, Width: 1280, Height: 946, MinWidth: 880, MinHeight: 640}, theme, a.view)
		if len(icon) != 0 {
			_ = a.win.SetIcon(icon)
		}
		a.win.OnClose(a.closeWindow)
	})
	return mygo.App.Run()
}

func (a *App) log(text string) {
	stamp := time.Now().Format("15:04:05") + "  "
	lines := slices.Clone(a.lines.Peek())
	width := a.logWidth.Peek()
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = stamp + line
		a.nextLogID++
		lines = append(lines, logLine{a.nextLogID, line})
		w := 26.0
		for _, r := range line {
			if r < 128 {
				w += 9
			} else {
				w += 15
			}
		}
		width = max(w, width)
	}
	if len(lines) > 2400 {
		lines = slices.Clone(lines[len(lines)-2000:])
	}
	a.logWidth.Set(width)
	a.lines.Set(lines)
}

func (a *App) post(gen uint64, fn func()) {
	if a.life.Err() != nil {
		return
	}
	a.win.Update(func() {
		if !a.closing && a.generation == gen {
			fn()
		}
	})
}

func (a *App) reset(doc *touchstone.Document) {
	a.clearPlot()
	n := 0
	if doc != nil {
		n = len(doc.Names)
	}
	for i := range a.pick {
		a.pick[i] = checks{boxes: make([]*ui.Signal[bool], n), rank: map[int]int{}, header: ui.NewSignal(ui.CheckOff)}
	}
	a.counts.Set([3]int{})
	if a.backend.Peek() == localMode {
		a.ohms.Set(fileOhms(doc))
	}
	a.doc.Set(doc)
}

func (a *App) choose() {
	if a.operation.Peek() != idle {
		return
	}
	dir := ""
	if path := a.path.Peek(); path != "" {
		dir = filepath.Dir(path)
	}
	if a.launch == nil {
		a.chooseFile(dir)
		return
	}
	a.stopLaunch(dir, nil)
}

func (a *App) closeWindow(e *mygo.CloseEvent) {
	e.PreventDefault()
	if a.closing || a.confirming {
		return
	}
	a.confirming = true
	prompt := "关闭「" + title + "」？"
	if a.launch != nil {
		prompt = "关闭本软件会同时关闭由本软件启动的 Cadence 窗口。"
	}
	r, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent: a.win, Type: mygo.MessageQuestion, Title: "确认关闭",
		Message: prompt,
		Detail:  "正在执行的任务会中断，未保存的结果可能丢失。确定要关闭吗？",
		Buttons: []string{"关闭", "取消"}, DefaultButton: 1, CancelButton: 1,
	})
	a.confirming = false
	picker := a.pendingPicker
	a.pendingPicker = nil
	if err != nil || r.Button != 0 {
		if picker != nil {
			a.chooseFile(*picker)
		}
		return
	}
	a.closing = true
	if a.launch == nil {
		a.exit()
		return
	}
	a.win.Hide()
	if a.debugWindow != nil {
		a.debugWindow.Hide()
	}
	if a.operation.Peek() != replacing {
		a.stopLaunch("", nil)
	}
	deadline := a.launch.fastExit
	time.AfterFunc(250*time.Millisecond, func() { close(deadline) })
}

func (a *App) exit() {
	a.stop()
	mygo.App.Exit(0)
}

func (a *App) stopLaunch(dir string, after func()) {
	previous := a.launch
	previous.fastExit = make(chan struct{})
	a.operation.Set(replacing)
	a.status.Set("正在关闭 Cadence")
	// Interrupt startup, but keep an established connection alive for shutdown.
	select {
	case <-previous.ready:
	default:
		if a.detach != nil {
			a.detach()
		}
	}
	go func() {
		select {
		case <-a.life.Done():
			return
		case <-previous.ready:
		}
		old := previous.session
		var err error
		if old != nil {
			a.win.Update(func() { a.log(fmt.Sprintf("正在关闭 Cadence（PID %d）", old.PID())) })
			err = old.StopCadence(a.life, previous.fastExit)
		}
		a.win.Update(func() {
			a.generation++
			a.operation.Set(idle)
			a.session.Set(nil)
			if err != nil {
				if a.closing {
					a.closing = false
					if a.debugWindow != nil {
						a.debugWindow.Show()
					}
					a.win.Show()
				}
				a.status.Set("关闭 Cadence 失败")
				a.log(fmt.Sprintf("PID %d：%v。请手动关闭对应窗口后重试。", old.PID(), err))
				return
			}
			if a.closing {
				a.exit()
				return
			}
			if a.detach != nil {
				a.detach()
				a.detach = nil
			}
			a.launch = nil
			if after != nil {
				after()
				return
			}
			a.reset(nil)
			a.path.Set("")
			a.status.Set("等待加载 S 参数")
			if old != nil {
				a.log(fmt.Sprintf("已确认旧 Cadence 退出（PID %d）。", old.PID()))
			}
			if a.confirming {
				a.pendingPicker = &dir
				return
			}
			a.chooseFile(dir)
		})
	}()
}

func (a *App) chooseFile(dir string) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "加载 S 参数", DefaultPath: dir, Filters: []mygo.FileFilter{{Name: "Touchstone S 参数 (*.sNp)", Extensions: []string{"s*p"}}, {Name: "所有文件", Extensions: []string{"*"}}}})
	if err != nil {
		a.log("文件选择失败：" + err.Error())
		return
	}
	if len(paths) == 1 {
		a.load(paths[0])
	}
}

func (a *App) recordCommands(text string) {
	if a.closing || text == "" {
		return
	}
	end := a.debugCommands.Len()
	if end > 0 {
		text = "\n\n" + text
	}
	a.debugCommands.Replace(end, end, text+"\n")
	if n := a.debugCommands.Len(); n > 1_000_000 {
		start := n - 800_000
		tail := a.debugCommands.Slice(start, n)
		if boundary := strings.Index(tail, "\n\n\n"); boundary >= 0 {
			start += utf8.RuneCountInString(tail[:boundary+3])
			a.debugCommands.Replace(0, start, "")
		} else {
			a.debugCommands.Replace(0, start, "# 命令过长，仅保留末尾内容\n")
		}
	}
}

func (a *App) isTopmost() bool {
	return a.backend.Peek() == cadenceMode && a.cadenceTopmost.Peek()
}

func (a *App) applyTopmost() {
	top := a.isTopmost()
	a.win.SetAlwaysOnTop(top)
	if a.debugWindow != nil {
		a.debugWindow.SetAlwaysOnTop(top)
	}
}

func (a *App) toggleDebug() {
	if a.debugEnabled.Peek() {
		a.showDebug()
	} else if a.debugWindow != nil {
		a.debugWindow.Close()
	}
}

func (a *App) stopWaiting() {
	if !a.operation.Peek().waiting() {
		return
	}
	a.generation++
	a.detach()
	a.detach = nil
	a.session.Set(nil)
	a.operation.Set(idle)
	if a.backend.Peek() == localMode {
		a.status.Set("已取消任务")
		a.log("已取消本地任务。")
		return
	}
	a.status.Set("已停止等待")
	a.log("已停止等待。已进入的 Cadence 调用可能继续执行；重新加载后可计算。")
}

func (a *App) load(path string) {
	a.stopLocal()
	a.generation++
	gen := a.generation
	ctx, cancel := context.WithCancel(a.life)
	a.detach = cancel
	a.session.Set(nil)
	a.reset(nil)
	a.path.Set(path)
	a.operation.Set(loading)
	a.status.Set("正在读取端口")
	a.log("加载：" + path)
	if a.backend.Peek() == localMode {
		go a.loadLocal(ctx, cancel, path, gen)
		return
	}
	launch := &cadenceLaunch{ready: make(chan struct{})}
	a.launch = launch
	opts := cadence.Options{Exe: a.exe.Peek(), EntryDir: a.entryDir.Peek()}
	note := func(s string) { a.post(gen, func() { a.log(s) }) }
	go func() {
		d, err := touchstone.ReadPorts(ctx, path)
		var sess *cadence.Session
		if err == nil {
			a.post(gen, func() {
				a.path.Set(d.Path)
				a.reset(d)
				a.log(fmt.Sprintf("%d 端口；%s（只读抬头，未核验全矩阵）", len(d.Names), d.Source))
				a.status.Set("正在连接 Cadence")
			})
			if opts.Exe == "" {
				opts.Exe = cadence.DefaultExe()
			}
			sess, err = cadence.Open(ctx, opts, note, func(commands string) {
				a.post(gen, func() { a.recordCommands(commands) })
			})
		}
		launch.session = sess
		close(launch.ready)
		if err == nil {
			err = d.Unchanged()
			if err == nil {
				a.post(gen, func() { a.status.Set("正在加载到 Cadence") })
				err = sess.Load(d.Path, len(d.Names), note)
			}
			if err == nil {
				err = d.Unchanged()
			}
		}
		if err != nil {
			cancel()
			if errors.Is(err, cadence.ErrCalculationUnavailable) {
				a.post(gen, func() {
					a.session.Set(nil)
					a.operation.Set(idle)
					a.status.Set("S 参数已加载，计算不可用")
					a.log("S 参数已加载到原 Cadence 窗口。" + err.Error())
				})
				return
			}
			a.post(gen, func() { a.operation.Set(idle); a.status.Set("加载未完成"); a.log("未就绪：" + err.Error()) })
			return
		}
		a.post(gen, func() {
			a.session.Set(sess)
			a.operation.Set(idle)
			a.status.Set("已加载，可选择端口")
			a.log("S 参数加载完成，Cadence 窗口保持打开。")
		})
		<-sess.Done()
		if ctx.Err() == nil {
			a.post(gen, func() {
				if a.session.Peek() != sess {
					return
				}
				a.session.Set(nil)
				a.status.Set("Cadence 已断开")
				a.log("Cadence 会话已断开；请重新加载 S 参数。")
			})
		}
		cancel()
	}()
}

func (a *App) updateCounts() {
	var counts [3]int
	for i := range a.pick {
		p := &a.pick[i]
		counts[i] = len(p.order)
		limit := len(p.boxes)
		if i == 0 {
			limit = min(limit, victimCount(a.mode.Peek()))
		}
		state := ui.CheckMixed
		if counts[i] == 0 {
			state = ui.CheckOff
		} else if counts[i] == limit {
			state = ui.CheckOn
		}
		p.header.Set(state)
	}
	a.counts.Set(counts)
	a.scheduleLocal()
}

func (a *App) setMode() {
	if a.doc.Peek() == nil {
		return
	}
	if a.mode.Peek() == single && len(a.pick[0].order) > 1 {
		a.pick[0].remove(a.pick[0].order[1:])
		a.log("切换单端模式：保留先勾选的 Victim 端口。")
	}
	a.updateCounts()
}

func victimCount(mode string) int {
	if mode == diff {
		return 2
	}
	return 1
}

func (a *App) availableVictims(ports []int) []int {
	p := &a.pick[0]
	remaining := victimCount(a.mode.Peek()) - len(p.order)
	var add []int
	for _, port := range ports {
		if len(add) >= remaining {
			break
		}
		if p.rank[port] == 0 {
			add = append(add, port)
		}
	}
	return add
}

func (a *App) setPorts(i int, ports []int, on bool) {
	if on {
		if i == 0 {
			ports = a.availableVictims(ports)
		}
		for other := range a.pick {
			if other != i {
				a.pick[other].remove(ports)
			}
		}
		a.pick[i].add(ports)
	} else {
		a.pick[i].remove(ports)
	}
	a.updateCounts()
}

func validateCounts(mode string, counts [3]int) string {
	want := victimCount(mode)
	if counts[0] != want {
		return fmt.Sprintf("Victim 需选 %d 个", want)
	}
	if mode == diff {
		for i := 1; i <= 2; i++ {
			if counts[i]%2 != 0 {
				return roles[i] + " 需选偶数个"
			}
		}
	}
	if counts[1]+counts[2] == 0 {
		return "FEXT 和 NEXT 至少选择一列端口"
	}
	return ""
}

func pairList(p []int, differential bool) string {
	if len(p) == 0 {
		return "未选"
	}
	var b strings.Builder
	for i, k := range p {
		if i > 0 {
			if differential && i%2 == 1 {
				b.WriteByte('/')
			} else {
				b.WriteString(", ")
			}
		}
		b.WriteString(strconv.Itoa(k))
	}
	return b.String()
}

func (a *App) calculate() {
	sess, doc, mode := a.session.Peek(), a.doc.Peek(), a.mode.Peek()
	if a.operation.Peek() != idle || (a.backend.Peek() == cadenceMode && sess == nil) || doc == nil {
		return
	}
	var target float64
	if a.backend.Peek() == localMode {
		var reason string
		target, reason = targetOhms(a.ohms.Peek(), doc)
		if reason != "" {
			a.log(reason)
			return
		}
	}
	if reason := validateCounts(mode, a.counts.Peek()); reason != "" {
		a.log(reason)
		return
	}
	sel := calculation.Selection{Victim: slices.Clone(a.pick[0].order), FEXT: slices.Clone(a.pick[1].order), NEXT: slices.Clone(a.pick[2].order)}
	differential := mode == diff
	if differential {
		sel.Mode = calculation.Differential
	}
	a.log(fmt.Sprintf("%s  Victim: %s　FEXT: %s　NEXT: %s", mode, pairList(sel.Victim, differential), pairList(sel.FEXT, differential), pairList(sel.NEXT, differential)))
	if a.backend.Peek() == localMode {
		a.stopLocal()
		a.calculateLocal(doc, sel, target)
		return
	}
	a.operation.Set(calculating)
	a.status.Set("正在计算串扰功率和")
	gen, n := a.generation, len(doc.Names)
	go func() {
		curves, err := calculation.Build(sel, n)
		if err == nil {
			err = sess.Calculate(curves)
		}
		a.post(gen, func() {
			a.operation.Set(idle)
			if err != nil {
				a.status.Set("计算未完成")
				a.log(err.Error())
			} else {
				names := make([]string, len(curves))
				for i, curve := range curves {
					names[i] = curve.Name
				}
				a.status.Set("计算完成")
				a.log(strings.Join(names, "、") + " 计算完成，请在原 Cadence 窗口查看曲线。")
			}
			if errors.Is(err, cadence.ErrCalculationTimeout) {
				a.session.Set(nil)
				a.status.Set("计算超时，请重新加载")
			} else if a.session.Peek() == nil {
				a.status.Set("Cadence 已断开")
			}
		})
	}()
}
