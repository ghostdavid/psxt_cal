package desktop

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"runtime"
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

type checks struct {
	values []bool
	order  []int // 1-based, in the order that the user checked them
	rank   map[int]int
}

func (p *checks) set(k int, on bool) {
	idx := slices.Index(p.order, k)
	if on && idx < 0 {
		p.order = append(p.order, k)
		p.rank[k] = len(p.order)
	} else if !on && idx >= 0 {
		p.order = slices.Delete(p.order, idx, idx+1)
		delete(p.rank, k)
		for i := idx; i < len(p.order); i++ {
			p.rank[p.order[i]] = i + 1
		}
	}
	p.values[k-1] = on
}

type App struct {
	win                              *mygo.Window
	life                             context.Context
	stop                             context.CancelFunc
	closing, busy                    bool
	opts                             cadence.Options
	threads, autoThreads, maxThreads int
	credit, licenses                 string
	path, mode, status               string
	doc                              *touchstone.Document
	session                          *cadence.Session
	detach                           context.CancelFunc
	generation                       uint64
	pick                             [3]checks
	table, journal                   ui.ListState
	split                            float32
	lines                            []string
	logWidth                         float32
}

func Run(credit, licenses string, icon []byte) error {
	life, stop := context.WithCancel(context.Background())
	defer stop()
	maximum := runtime.NumCPU()
	auto := max(1, min(maximum, runtime.GOMAXPROCS(0)))
	a := &App{life: life, stop: stop, credit: cmp.Or(credit, "关于"), licenses: licenses, threads: auto, autoThreads: auto, maxThreads: maximum, opts: cadence.Options{Exe: cadence.DefaultExe()}, mode: single, split: 75, status: "等待加载 S 参数"}
	a.journal.FollowEnd = true
	a.log("就绪。请选择一个 .sNp 文件。")
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{Title: title, Content: ui.View(a.view), Width: 990, Height: 730, MinWidth: 690, MinHeight: 475})
		if len(icon) != 0 {
			_ = a.win.SetIcon(icon)
		}
		a.win.OnClose(func(e *mygo.CloseEvent) {
			if a.busy {
				r, err := mygo.Dialog.Message(mygo.MessageOptions{Parent: a.win, Type: mygo.MessageQuestion, Title: "停止等待并关闭？", Message: "操作尚未结束，关闭本工具不会关闭 Cadence。", Detail: "已经开始的 Cadence 调用可能继续执行，请在其窗口核对结果。", Buttons: []string{"关闭本工具", "继续等待"}, DefaultButton: 1, CancelButton: 1})
				if err != nil || r.Button != 0 {
					e.PreventDefault()
					return
				}
			}
			a.closing = true
			a.stop()
		})
	})
	return mygo.App.Run()
}

func (a *App) log(text string) {
	stamp := time.Now().Format("15:04:05") + "  "
	for _, s := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		s = stamp + s
		a.lines = append(a.lines, s)
		w := float32(26)
		for _, r := range s {
			if r < 128 {
				w += 9
			} else {
				w += 15
			}
		}
		a.logWidth = max(w, a.logWidth)
	}
	if len(a.lines) > 2400 {
		a.lines = slices.Clone(a.lines[len(a.lines)-2000:])
	}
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
func (a *App) postWait(ctx context.Context, gen uint64, fn func()) bool {
	if a.life.Err() != nil {
		return false
	}
	done := make(chan struct{})
	a.win.Update(func() {
		defer close(done)
		if !a.closing && a.generation == gen {
			fn()
		}
	})
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}
func (a *App) reset(n int) {
	for i := range a.pick {
		a.pick[i] = checks{values: make([]bool, n), rank: map[int]int{}}
	}
	a.table = ui.ListState{RowHeight: 30}
}
func (a *App) choose() {
	if a.busy {
		return
	}
	dir := ""
	if a.path != "" {
		dir = filepath.Dir(a.path)
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "加载 S 参数", DefaultPath: dir, Filters: []mygo.FileFilter{{Name: "Touchstone S 参数 (*.sNp)", Extensions: []string{"s*p"}}, {Name: "所有文件", Extensions: []string{"*"}}}})
	if err != nil {
		a.log("文件选择失败：" + err.Error())
		return
	}
	if len(paths) == 1 {
		a.load(paths[0])
	}
}
func (a *App) stopWaiting() {
	if !a.busy {
		return
	}
	a.generation++
	if a.detach != nil {
		a.detach()
	}
	a.detach = nil
	a.session = nil
	a.busy = false
	a.status = "已停止等待"
	a.log("已停止等待。已进入的 Cadence 调用可能继续执行；重新加载后可计算。")
}

func (a *App) load(path string) {
	a.generation++
	gen := a.generation
	if a.detach != nil {
		a.detach()
		if a.session != nil {
			a.log("已断开旧会话；不关闭原 Cadence 窗口。")
		}
	}
	ctx, cancel := context.WithCancel(a.life)
	a.detach = cancel
	a.session = nil
	a.doc = nil
	a.reset(0)
	a.path = path
	a.busy = true
	a.status = "正在读取端口"
	a.log("加载：" + path)
	opts := a.opts
	note := func(s string) { a.post(gen, func() { a.log(s) }) }
	go func() {
		d, err := touchstone.Read(ctx, path)
		var sess *cadence.Session
		if err == nil {
			a.post(gen, func() {
				a.doc = d
				a.path = d.Path
				a.reset(len(d.Names))
				a.status = "正在连接 Cadence"
				a.log(fmt.Sprintf("%d 端口；%s（只读抬头，未核验全矩阵）", len(d.Names), d.Source))
			})
			sess, err = cadence.Open(ctx, opts, note)
		}
		if err == nil {
			err = d.Unchanged()
			if err == nil {
				a.post(gen, func() { a.status = "正在加载到 Cadence" })
				err = sess.Load(d.Path, len(d.Names), note)
			}
			if err == nil {
				err = d.Unchanged()
			}
		}
		if err != nil {
			cancel()
			a.post(gen, func() { a.busy = false; a.status = "加载未完成"; a.log("未就绪：" + err.Error()) })
			return
		}
		a.post(gen, func() {
			a.session = sess
			a.busy = false
			a.status = "已加载，可选择端口"
			a.log("S 参数加载完成，Cadence 窗口保持打开。")
		})
		<-sess.Done()
		if ctx.Err() == nil {
			a.post(gen, func() {
				a.session = nil
				a.status = "Cadence 已断开"
				a.log("Cadence 会话已断开；请重新加载 S 参数。")
			})
		}
		cancel()
	}()
}

func (a *App) setMode() {
	if a.mode == single && len(a.pick[0].order) > 1 {
		k := a.pick[0].order[1]
		a.pick[0].set(k, false)
		a.log("切换单端模式：保留先勾选的 Victim 端口。")
	}
}
func (a *App) validateCounts() string {
	count := 1
	if a.mode == diff {
		count = 2
	}
	if len(a.pick[0].order) != count {
		return fmt.Sprintf("Victim 需选 %d 个", count)
	}
	if count == 2 {
		for i := 1; i <= 2; i++ {
			if len(a.pick[i].order)%2 != 0 {
				return roles[i] + " 需选偶数个"
			}
		}
	}
	return ""
}
func pairList(p []int, differential bool) string {
	if len(p) == 0 {
		return "无（零曲线）"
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
	if a.busy || a.session == nil || a.doc == nil {
		return
	}
	if err := a.validateCounts(); err != "" {
		a.log(err)
		return
	}
	s := calculation.Selection{Victim: slices.Clone(a.pick[0].order), FEXT: slices.Clone(a.pick[1].order), NEXT: slices.Clone(a.pick[2].order)}
	differential := a.mode == diff
	if differential {
		s.Mode = calculation.Differential
	}
	a.log(fmt.Sprintf("%s  Victim: %s　FEXT: %s　NEXT: %s", a.mode, pairList(s.Victim, differential), pairList(s.FEXT, differential), pairList(s.NEXT, differential)))
	a.busy = true
	a.status = "正在计算"
	gen, sess, n, threads := a.generation, a.session, len(a.doc.Names), a.threads
	go func() {
		curves, err := calculation.Build(s, n, threads)
		if err == nil {
			err = sess.Calculate(curves, func(line string) { a.postWait(a.life, gen, func() { a.log(line) }) })
		}
		a.post(gen, func() {
			a.busy = false
			if err != nil {
				a.status = "计算未完成"
				a.log(err.Error())
			} else {
				a.status = "计算完成"
				a.log("PSFEXT、PSNEXT、PSXT 已完成本次调用，请在 Cadence 中查看曲线。")
			}
			if a.session == nil {
				a.status = "Cadence 已断开"
			}
		})
	}()
}
