package desktop

import (
	"context"
	"fmt"
	"runtime"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"psxt_cal/internal/cadence"
	"psxt_cal/internal/calculation"
	"psxt_cal/internal/touchstone"
)

const localMode, cadenceMode = "软件自计算绘制", "调用 Cadence 软件"

func threadLimit() float64 { return float64(runtime.NumCPU()) }

func (a *App) clearPlot() {
	a.plot.Set(nil)
}

func (a *App) stopLocal() {
	if a.cancelLocal != nil {
		a.cancelLocal()
		a.cancelLocal = nil
		a.generation++
		a.localBusy.Set(false)
	}
}

func (a *App) scheduleLocal() {
	if a.backend.Peek() != localMode || a.doc.Peek() == nil {
		return
	}
	a.stopLocal()
	a.clearPlot()
	if _, reason := targetOhms(a.ohms.Peek(), a.doc.Peek()); reason != "" {
		a.status.Set(reason)
		return
	}
	if reason := validateCounts(a.mode.Peek(), a.counts.Peek()); reason != "" {
		a.status.Set(reason)
		return
	}
	a.status.Set("等待刷新曲线")
	a.cancelLocal = ui.Current().After(180*time.Millisecond, func() {
		a.cancelLocal = nil
		if !a.closing {
			a.calculate()
		}
	})
}

func (a *App) changeBackend(mode string) {
	if a.operation.Peek() != idle || mode == a.backend.Peek() || a.closing {
		return
	}
	if a.launch != nil {
		a.stopLaunch("", func() { a.changeBackend(localMode) })
		return
	}
	a.stopLocal()
	a.generation++
	a.backend.Set(mode)
	a.applyTopmost()
	if mode == localMode {
		a.ohms.Set(fileOhms(a.doc.Peek()))
		if a.debugWindow != nil {
			a.debugWindow.Close()
		}
	} else {
		a.reset(nil)
		a.path.Set("")
	}
	a.log("已切换至" + mode)
	if a.doc.Peek() != nil {
		a.status.Set("已加载，可选择端口")
		if mode == localMode && validateCounts(a.mode.Peek(), a.counts.Peek()) == "" {
			a.calculate()
		}
	} else {
		a.status.Set("等待加载 S 参数")
	}
}

func (a *App) detectCadence() {
	if a.exe.Peek() != "" {
		return
	}
	go func() {
		exe := cadence.DefaultExe()
		a.win.Update(func() {
			if !a.closing && a.exe.Peek() == "" {
				a.exe.Set(exe)
			}
		})
	}()
}

func (a *App) loadLocal(ctx context.Context, cancel context.CancelFunc, path string, gen uint64) {
	defer cancel()
	d, err := touchstone.Read(ctx, path)
	a.post(gen, func() {
		a.detach = nil
		a.operation.Set(idle)
		if err != nil {
			a.status.Set("加载未完成")
			a.log(err.Error())
			return
		}
		a.path.Set(d.Path)
		a.reset(d)
		a.status.Set("已加载，可选择端口")
		a.log(fmt.Sprintf("%d 端口；%s。选好端口后自动计算。", len(d.Names), d.Source))
	})
}

func (a *App) calculateLocal(doc *touchstone.Document, sel calculation.Selection, target float64) {
	a.generation++
	gen := a.generation
	ctx, cancel := context.WithCancel(a.life)
	a.cancelLocal = cancel
	a.localBusy.Set(true)
	readers, workers := int(a.readers.Peek()), int(a.workers.Peek())
	if target != 0 {
		a.log(fmt.Sprintf("正在将全部单端端口重归一化至 %g Ω", target))
	} else if z := doc.CommonOhms(); z != 0 {
		a.log(fmt.Sprintf("使用文件参考阻抗：%g Ω", z))
	} else {
		a.log("按文件逐端口参考阻抗计算。")
	}
	a.status.Set("正在读取矩阵并计算串扰功率和")
	a.log(fmt.Sprintf("本地计算：读取 %d 线程，计算 %d 线程。", readers, workers))
	go func() {
		defer cancel()
		result, err := calculation.Local(ctx, doc, sel, readers, workers, target)
		a.post(gen, func() {
			a.cancelLocal = nil
			a.localBusy.Set(false)
			if err != nil {
				a.clearPlot()
				a.status.Set("计算未完成")
				a.log(err.Error())
				return
			}
			a.plot.Set(result)
			a.status.Set("本地计算完成")
			a.log(fmt.Sprintf("%d 个频点，%.9g – %.9g GHz。", len(result.Points), result.Points[0].Hz/1e9, result.Points[len(result.Points)-1].Hz/1e9))
		})
	}()
}

func (a *App) threadSettings() {
	for _, item := range []struct {
		label string
		value *ui.Signal[float64]
	}{{"矩阵读取线程数", a.readers}, {"功率计算线程数", a.workers}} {
		ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(item.label)
			ui.NumberInput(item.value, 1, threadLimit(), 1).Label(item.label)
		})
	}
	ui.Button(fmt.Sprintf("恢复默认（%.0f 线程）", threadLimit())).OnClick(func() { a.readers.Set(threadLimit()); a.workers.Set(threadLimit()) })
	ui.Text("选择有效端口后自动读取矩阵并按频点计算。线程设置在下次计算时生效。")
}
