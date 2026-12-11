package cadence

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"psxt_cal_sigrity/internal/calculation"
)

//go:embed worker.py
var bridge []byte

type request struct {
	ID     uint64              `json:"id"`
	Op     string              `json:"op"`
	Path   string              `json:"path,omitempty"`
	Ports  int                 `json:"ports,omitempty"`
	Curves []calculation.Curve `json:"curves,omitempty"`
}

type Session struct {
	w       *wire
	mu      sync.Mutex
	seq     uint64
	ctx     context.Context
	cancel  context.CancelFunc
	events  chan event
	done    chan struct{}
	readErr error // published by closing done
}

func (s *Session) Close()                { s.cancel() }
func (s *Session) Done() <-chan struct{} { return s.done }

func Open(ctx context.Context, o Options, log func(string)) (*Session, error) {
	exe := strings.Trim(strings.TrimSpace(o.Exe), `"`)
	if e := ValidExe(exe); e != nil {
		return nil, e
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	f, e := entry(o.EntryDir)
	if e != nil {
		return nil, fmt.Errorf("准备固定 Python 入口：%w", e)
	}
	defer f.Close()
	l, e := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		return nil, e
	}
	defer l.Close()
	key := make([]byte, 32)
	if _, e = rand.Read(key); e != nil {
		return nil, e
	}
	cmd := exec.Command(exe, "-py", filepath.ToSlash(f.Name()))
	cmd.Env = append(os.Environ(), "PSXT_SESSION_KEY="+hex.EncodeToString(key), "PSXT_SESSION_PORT="+strconv.Itoa(l.Addr().(*net.TCPAddr).Port))
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	pid := cmd.Process.Pid
	log(fmt.Sprintf("已启动 Cadence GUI（PID %d），等待固定入口回连", pid))
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
		log(fmt.Sprintf("Cadence 进程已退出（PID %d，退出码 %d）", pid, cmd.ProcessState.ExitCode()))
	}()
	due := time.Now().Add(120 * time.Second)
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	for time.Now().Before(due) {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		select {
		case <-exited:
			return nil, fmt.Errorf("Cadence 在入口回连前退出（退出码 %d），请核对 -py 和许可证", cmd.ProcessState.ExitCode())
		default:
		}
		l.SetDeadline(time.Now().Add(time.Second))
		c, e := l.Accept()
		if ne, ok := e.(net.Error); ok && ne.Timeout() {
			continue
		}
		if e != nil {
			return nil, e
		}
		c.SetDeadline(time.Now().Add(3 * time.Second))
		auth, e := readN(c, 64)
		if e != nil || !hmac.Equal(auth[32:], mac(key, []byte("client"), auth[:32])) {
			c.Close()
			continue
		}
		w := &wire{c, key, auth[:32]}
		abort := context.AfterFunc(ctx, func() { c.Close() })
		defer abort()
		c.SetDeadline(time.Now().Add(45 * time.Second))
		frame := binary.BigEndian.AppendUint32(nil, uint32(len(bridge)))
		frame = append(frame, bridge...)
		frame = append(frame, mac(key, []byte("worker"), w.nonce, bridge)...)
		if e = writeAll(c, frame); e != nil {
			c.Close()
			return nil, e
		}
		ack, e := w.next()
		if e != nil {
			c.Close()
			return nil, fmt.Errorf("未收到 Cadence 启动脚本回报，请检查脚本控制台和许可证：%w", e)
		}
		if ack.Kind != "ready" || ack.ID != 0 || ack.Step != 0 {
			c.Close()
			return nil, fmt.Errorf("Cadence 会话未就绪：%s", ack.Text)
		}
		c.SetDeadline(time.Time{})
		sctx, cancel := context.WithCancel(ctx)
		s := &Session{w: w, ctx: sctx, cancel: cancel, events: make(chan event), done: make(chan struct{})}
		context.AfterFunc(sctx, func() { c.Close() })
		go s.readLoop()
		log("Cadence 启动脚本已连接，准备直接加载 S 参数")
		return s, nil
	}
	return nil, errors.New("等待 Cadence 回连超时，请核对设置中的 EXE、-py 支持和许可证；不会关闭 Cadence")
}

func (s *Session) readLoop() {
	defer close(s.done)
	defer s.cancel()
	for {
		e, err := s.w.next()
		if err != nil {
			s.readErr = err
			return
		}
		select {
		case s.events <- e:
		case <-s.ctx.Done():
			s.readErr = s.ctx.Err()
			return
		}
	}
}

func (s *Session) Load(path string, n int, log func(string)) error {
	return s.do(request{Op: "load", Path: path, Ports: n}, log)
}
func (s *Session) Calculate(curves []calculation.Curve, log func(string)) error {
	return s.do(request{Op: "calculate", Curves: curves}, log)
}

func (s *Session) do(r request, log func(string)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ctx.Err(); err != nil {
		return errors.New("Cadence 会话已断开，请重新加载文件")
	}
	r.ID = s.seq + 1
	b, e := json.Marshal(r)
	if e != nil {
		return e
	}
	if len(b) > maxRequest {
		return errors.New("任务超过 16 MiB，未发送")
	}
	s.seq = r.ID
	if e = s.w.send(b); e != nil {
		s.Close()
		return fmt.Errorf("发送中断，任务最终状态未知：%w", e)
	}
	const interval = 30 * time.Second
	timer := time.NewTimer(interval)
	defer timer.Stop()
	received := false
	var currentStep uint64
	waiting, current := "任务接收确认", ""
	outOfOrder := func() error {
		s.Close()
		return errors.New("任务回报顺序不匹配，已断开会话")
	}
	for {
		select {
		case <-s.done:
			return fmt.Errorf("会话已断开，任务最终状态未知，请查看 Cadence 窗口：%w", s.readErr)
		case <-timer.C:
			if current != "" {
				log("仍在等待 " + current + " 返回；可继续等待，或点「停止等待」断开会话。")
				timer.Reset(interval)
				continue
			}
			s.Close()
			return fmt.Errorf("等待%s超时，已断开会话，请查看 Cadence 窗口和脚本控制台", waiting)
		case ev := <-s.events:
			if ev.ID != r.ID || (!received && ev.Kind != "received") {
				return outOfOrder()
			}
			switch ev.Kind {
			case "received":
				if received || ev.Step != 0 {
					return outOfOrder()
				}
				received, waiting = true, "Cadence 执行首条调用"
				log("Cadence 已接收本次任务")
			case "calling":
				if !received || current != "" || ev.Text == "" || ev.Step != currentStep+1 {
					return outOfOrder()
				}
				current, currentStep = ev.Text, ev.Step
				log("调用：" + current)
				if err := s.ctx.Err(); err != nil {
					return err
				}
				if r.Op == "calculate" {
					if err := s.w.acknowledge(r.ID, currentStep); err != nil {
						s.Close()
						return fmt.Errorf("确认 Cadence 调用失败，任务最终状态未知：%w", err)
					}
				}
			case "returned":
				if current == "" || ev.Step != currentStep || !strings.HasPrefix(ev.Text, current+" -> ") {
					return outOfOrder()
				}
				current, waiting = "", "Cadence 后续回报"
				log("调用返回：" + ev.Text)
			case "absent":
				if ev.Step != currentStep || current != "curvedb.delete_curves "+ev.Text {
					return outOfOrder()
				}
				current, waiting = "", "Cadence 后续回报"
				log("无需删除：Cadence 报告未找到同名曲线 " + ev.Text)
			case "error":
				if ev.Step != currentStep {
					return outOfOrder()
				}
				return fmt.Errorf("Cadence 执行错误：%s；已执行的步骤不会回滚", ev.Text)
			case "done":
				if !received || current != "" || ev.Step != currentStep || (r.Op == "load" && currentStep != 5) {
					return outOfOrder()
				}
				log("已收到 Cadence 任务完成回报")
				return nil
			default:
				return outOfOrder()
			}
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(interval)
		}
	}
}
