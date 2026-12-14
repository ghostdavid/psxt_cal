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

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"psxt_cal_sigrity/internal/cadence"
	"psxt_cal_sigrity/internal/calculation"
	"psxt_cal_sigrity/internal/touchstone"
)

const title = "S参数串扰功率和计算 for Cadence Sigrity"
const single, diff = "单端模式", "差分模式"

var roles = [...]string{"Victim", "FEXT", "NEXT"}

type operation int

const (
	idle operation = iota
	loading
	sending
	replacing
)

type checks struct {
	order []int // 1-based, in the order that the user checked them
	rank  map[int]int
	boxes []*ui.Signal[bool]
}

func (p *checks) set(k int, on bool) {
	rank := p.rank[k]
	if on && rank == 0 {
		p.order = append(p.order, k)
		p.rank[k] = len(p.order)
	} else if !on && rank != 0 {
		p.order = slices.Delete(p.order, rank-1, rank)
		delete(p.rank, k)
		for i := rank - 1; i < len(p.order); i++ {
			p.rank[p.order[i]] = i + 1
		}
	}
	if box := p.boxes[k-1]; box != nil {
		box.Set(on)
	}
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
	ready   chan struct{}
	session *cadence.Session // published by closing ready, including after a failed connection
}

type App struct {
	win                               *mygo.Window
	life                              context.Context
	stop, detach                      context.CancelFunc
	generation                        uint64
	closing                           bool
	credit, licenses                  string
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
	debugEnabled, topmost             *ui.Signal[bool]
	debugWindow                       *mygo.Window
	launch                            *cadenceLaunch
	about                             *ui.Signal[string]
	nextLogID                         uint64
}

func Run(credit, licenses string, icon []byte) error {
	life, stop := context.WithCancel(context.Background())
	defer stop()
	a := &App{
		life: life, stop: stop, credit: cmp.Or(credit, "关于"), licenses: licenses,
		exe: ui.NewSignal(cadence.DefaultExe()), entryDir: ui.NewSignal(""), path: ui.NewSignal(""),
		mode: ui.NewSignal(single), status: ui.NewSignal("等待加载 S 参数"), operation: ui.NewSignal(idle),
		doc: ui.NewSignal[*touchstone.Document](nil), session: ui.NewSignal[*cadence.Session](nil),
		counts: ui.NewSignal([3]int{}),
		lines:  ui.NewSignalFunc([]logLine(nil), nil), logWidth: ui.NewSignal(0.0), debugCommands: ui.NewTextBuffer(""), debugEnabled: ui.NewSignal(false), topmost: ui.NewSignal(true),
		about: ui.NewSignal("软件版本：v" + mygo.App.Version() + "\n以下是许可证和第三方调用声明\n\n" + "加载 S 参数、选择矩阵和计算 PSFEXT、PSNEXT、PSXT 曲线时，调用本机安装的 Cadence Sigrity 及其 curvedb 接口。Cadence 不随本工具分发，需要用户自行安装并具备有效许可证。端口注释识别与表达式准备在本地完成。\n\n" + licenses),
	}
	a.log("就绪。请选择一个 .sNp 文件。")
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{Title: title, Content: ui.View(a.view), Width: 990, Height: 946, MinWidth: 690, MinHeight: 540, AlwaysOnTop: true})
		if len(icon) != 0 {
			_ = a.win.SetIcon(icon)
		}
		a.win.OnClose(func(e *mygo.CloseEvent) {
			if a.operation.Peek() != idle {
				r, err := mygo.Dialog.Message(mygo.MessageOptions{Parent: a.win, Type: mygo.MessageQuestion, Title: "停止等待并关闭？", Message: "操作尚未结束，关闭本工具不会关闭 Cadence。", Detail: "已经开始的 Cadence 调用可能继续执行，请在其窗口核对结果。", Buttons: []string{"关闭本工具", "继续等待"}, DefaultButton: 1, CancelButton: 1})
				if err != nil || r.Button != 0 {
					e.PreventDefault()
					return
				}
			}
			a.closing = true
			a.stop()
			mygo.App.Exit(0)
		})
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
	n := 0
	if doc != nil {
		n = len(doc.Names)
	}
	for i := range a.pick {
		a.pick[i] = checks{boxes: make([]*ui.Signal[bool], n), rank: map[int]int{}}
	}
	a.counts.Set([3]int{})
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
	previous := a.launch
	if previous == nil {
		a.chooseFile(dir)
		return
	}
	gen := a.generation
	a.operation.Set(replacing)
	a.status.Set("正在关闭旧 Cadence")
	go func() {
		select {
		case <-a.life.Done():
			return
		case <-previous.ready:
		}
		old := previous.session
		if old == nil {
			a.post(gen, func() {
				a.operation.Set(idle)
				a.launch = nil
				a.status.Set("等待加载 S 参数")
				a.chooseFile(dir)
			})
			return
		}
		var err error
		if old != nil {
			a.post(gen, func() { a.log(fmt.Sprintf("正在关闭旧 Cadence（PID %d）", old.PID())) })
			err = old.StopCadence(a.life)
		}
		a.post(gen, func() {
			a.operation.Set(idle)
			if err != nil {
				a.status.Set("关闭旧 Cadence 失败")
				if old != nil {
					a.log(fmt.Sprintf("PID %d：%v。请关闭旧窗口后重试加载。", old.PID(), err))
				} else {
					a.log("旧 Cadence 进程尚未建立连接，无法完成关闭。请重试加载。")
				}
				return
			}
			a.generation++
			if a.detach != nil {
				a.detach()
				a.detach = nil
			}
			a.launch = nil
			a.session.Set(nil)
			a.reset(nil)
			a.path.Set("")
			a.status.Set("等待加载 S 参数")
			if old != nil {
				a.log(fmt.Sprintf("已确认旧 Cadence 退出（PID %d）。", old.PID()))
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
	if a.debugCommands.Len() > 1_000_000 {
		cut := a.debugCommands.Slice(0, a.debugCommands.Len()-800_000)
		if boundary := strings.Index(cut, "\n\n"); boundary >= 0 {
			a.debugCommands.Replace(0, boundary+2, "")
		}
	}
}

func (a *App) toggleTopmost() {
	top := !a.topmost.Peek()
	a.topmost.Set(top)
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
	if a.operation.Peek() != loading {
		return
	}
	a.generation++
	a.detach()
	a.detach = nil
	a.session.Set(nil)
	a.operation.Set(idle)
	a.status.Set("已停止等待")
	a.log("已停止等待。已进入的 Cadence 调用可能继续执行；重新加载后可计算。")
}

func (a *App) load(path string) {
	a.generation++
	gen := a.generation
	launch := &cadenceLaunch{ready: make(chan struct{})}
	a.launch = launch
	ctx, cancel := context.WithCancel(a.life)
	a.detach = cancel
	a.session.Set(nil)
	a.reset(nil)
	a.path.Set(path)
	a.operation.Set(loading)
	a.status.Set("正在读取端口")
	a.log("加载：" + path)
	opts := cadence.Options{Exe: a.exe.Peek(), EntryDir: a.entryDir.Peek()}
	note := func(s string) { a.post(gen, func() { a.log(s) }) }
	go func() {
		d, err := touchstone.Read(ctx, path)
		var sess *cadence.Session
		if err == nil {
			a.post(gen, func() {
				a.path.Set(d.Path)
				a.reset(d)
				a.status.Set("正在连接 Cadence")
				a.log(fmt.Sprintf("%d 端口；%s（只读抬头，未核验全矩阵）", len(d.Names), d.Source))
			})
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
				a.session.Set(nil)
				a.status.Set("Cadence 已断开")
				a.log("Cadence 会话已断开；请重新加载 S 参数。")
			})
		}
		cancel()
	}()
}

func (a *App) updateCounts() {
	a.counts.Set([3]int{len(a.pick[0].order), len(a.pick[1].order), len(a.pick[2].order)})
}

func (a *App) setMode() {
	if a.mode.Peek() == single && len(a.pick[0].order) > 1 {
		a.pick[0].set(a.pick[0].order[1], false)
		a.updateCounts()
		a.log("切换单端模式：保留先勾选的 Victim 端口。")
	}
}

func victimCount(mode string) int {
	if mode == diff {
		return 2
	}
	return 1
}

func (a *App) setPort(i, port int, on bool) {
	p := &a.pick[i]
	if i == 0 && on && p.rank[port] == 0 && len(p.order) >= victimCount(a.mode.Peek()) {
		p.set(port, false)
		return
	}
	if on {
		for other := range a.pick {
			if other != i && a.pick[other].rank[port] != 0 {
				a.pick[other].set(port, false)
			}
		}
	}
	p.set(port, on)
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
	if a.operation.Peek() != idle || sess == nil || doc == nil {
		return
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
	a.operation.Set(sending)
	a.status.Set("正在准备并发送计算命令")
	gen, n := a.generation, len(doc.Names)
	go func() {
		curves, err := calculation.Build(sel, n)
		if err == nil {
			err = sess.Calculate(curves)
		}
		a.post(gen, func() {
			a.operation.Set(idle)
			if err != nil {
				a.status.Set("计算命令未成功发送")
				a.log(err.Error())
			} else {
				names := make([]string, len(curves))
				for i, curve := range curves {
					names[i] = curve.Name
				}
				a.status.Set("计算命令已发送")
				a.log(strings.Join(names, "、") + " 命令已发送，执行状态未确认。请在原 Cadence 窗口查看曲线。")
			}
			if a.session.Peek() == nil {
				a.status.Set("Cadence 已断开")
			}
		})
	}()
}
