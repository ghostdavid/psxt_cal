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

	"psxt_cal/internal/calculation"
)

//go:embed worker.py
var bridge []byte

var ErrCalculationTimeout = errors.New("Cadence 计算等待超过 5 分钟，已断开会话。结果未知，请查看 Cadence 窗口并重新加载文件")
var ErrCalculationUnavailable = errors.New("Cadence 计算通道未就绪（需要 sigrity.yield_to_ui）")

type Session struct {
	w           *wire
	mu          sync.Mutex
	seq         uint64
	loaded      bool
	stopping    bool
	ctx         context.Context
	cancel      context.CancelFunc
	events      chan event
	done        chan struct{}
	readErr     error // published by closing done
	process     *os.Process
	processDone <-chan struct{}
	trace       func(string)
	waitErr     error // published by closing processDone
}

func (s *Session) Close()                { s.cancel() }
func (s *Session) Done() <-chan struct{} { return s.done }
func (s *Session) PID() int              { return s.process.Pid }

func (s *Session) StopCadence(ctx context.Context, fastExit <-chan struct{}) error {
	select {
	case <-s.processDone:
		return s.waitErr
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	if s.w != nil && s.ctx.Err() == nil {
		// A previous write can hold the send lock past the application's exit deadline.
		failed := make(chan struct{})
		go func() {
			if s.send(&request{Op: "shutdown"}) != nil {
				close(failed)
			}
		}()
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		select {
		case <-s.processDone:
			return s.waitErr
		case <-ctx.Done():
			return ctx.Err()
		case <-failed:
		case <-fastExit:
		case <-timer.C:
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.Close()
	killErr := s.process.Kill()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-s.processDone:
		return s.waitErr
	case <-ctx.Done():
		return ctx.Err()
	case <-fastExit:
		if errors.Is(killErr, os.ErrProcessDone) {
			return nil
		}
		return killErr
	case <-timer.C:
		if killErr != nil {
			return killErr
		}
		return errors.New("等待旧 Cadence 进程退出超时")
	}
}

func Open(ctx context.Context, o Options, log func(string), trace func(string)) (opened *Session, err error) {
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
	exited := make(chan struct{})
	sctx, cancel := context.WithCancel(ctx)
	s := &Session{process: cmd.Process, processDone: exited, ctx: sctx, cancel: cancel, done: make(chan struct{}), events: make(chan event), trace: trace}
	defer func() {
		if err != nil {
			// Keep ownership of the spawned GUI even when its control channel failed.
			cancel()
			close(s.done)
			opened = s
		}
	}()
	pid := s.PID()
	log(fmt.Sprintf("已启动 Cadence GUI（PID %d），等待固定入口回连", pid))
	go func() {
		waitErr := cmd.Wait()
		if cmd.ProcessState == nil {
			s.waitErr = fmt.Errorf("无法确认 Cadence 进程退出：%w", waitErr)
		}
		close(exited)
		if s.waitErr != nil {
			log(s.waitErr.Error())
			return
		}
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
			if s.waitErr != nil {
				return nil, s.waitErr
			}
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
		abort := context.AfterFunc(ctx, func() { c.Close() })
		c.SetDeadline(time.Now().Add(3 * time.Second))
		auth, e := readN(c, 64)
		if e != nil || !hmac.Equal(auth[32:], mac(key, []byte("client"), auth[:32])) {
			abort()
			c.Close()
			continue
		}
		w := &wire{c, key, auth[:32]}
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
		s.w = w
		context.AfterFunc(sctx, func() { c.Close() })
		go s.readLoop()
		log("Cadence 启动脚本已连接，准备直接加载 S 参数")
		return s, nil
	}
	return nil, errors.New("等待 Cadence 回连超时，请核对设置中的 EXE、-py 支持和许可证。重新加载或关闭主窗口时将关闭本次启动的 Cadence")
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

func (s *Session) send(r *request) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return errors.New("Cadence 会话已断开，请重新加载文件")
	}
	if s.stopping {
		return errors.New("Cadence 正在关闭")
	}
	if r.Op == "shutdown" {
		s.stopping = true
	}
	if r.Op == "load" && s.seq != 0 {
		return errors.New("当前会话已经发送过加载任务")
	}
	if r.Op == "calculate" && !s.loaded {
		return errors.New("请先加载 S 参数")
	}
	r.ID = s.seq + 1
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if len(b) > maxRequest {
		return errors.New("任务超过 16 MiB，未发送")
	}
	if err := s.w.send(b); err != nil {
		s.Close()
		return fmt.Errorf("发送中断，Cadence 是否收到完整命令未知：%w", err)
	}
	s.seq = r.ID
	if s.trace != nil {
		s.trace(r.commands())
	}
	return nil
}

func (s *Session) Calculate(curves []calculation.Curve) error {
	r, err := calculationRequest(curves)
	if err != nil {
		return err
	}
	if err := s.send(r); err != nil {
		return err
	}
	timer := time.NewTimer(5 * time.Minute)
	defer timer.Stop()
	select {
	case <-timer.C:
		s.Close()
		return ErrCalculationTimeout
	case <-s.done:
		return fmt.Errorf("会话已断开，计算结果未知，请查看 Cadence 窗口：%w", s.readErr)
	case ev := <-s.events:
		if ev.ID != r.ID || ev.Step != 0 || (ev.Kind != "done" && ev.Kind != "error" && ev.Kind != "network_changed") {
			s.Close()
			return errors.New("计算回报与当前任务不匹配，已断开会话")
		}
		if ev.Kind == "network_changed" {
			s.Close()
			return fmt.Errorf("无法确认 Cadence 中仅有原网络，已停止计算，请重新加载文件：%s", ev.Text)
		}
		if ev.Kind == "error" {
			return fmt.Errorf("Cadence 计算错误：%s；已执行的步骤不会回滚", ev.Text)
		}
		return nil
	}
}

func (s *Session) Load(path string, n int, log func(string)) error {
	r := &request{Op: "load", Path: path, Ports: n}
	if err := s.send(r); err != nil {
		return err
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
			case "returned":
				if current == "" || ev.Step != currentStep || !strings.HasPrefix(ev.Text, current+" -> ") {
					return outOfOrder()
				}
				current, waiting = "", "Cadence 后续回报"
				log("调用返回：" + ev.Text)
			case "error":
				if ev.Step != currentStep {
					return outOfOrder()
				}
				return fmt.Errorf("Cadence 执行错误：%s；已执行的步骤不会回滚", ev.Text)
			case "done", "loaded_only":
				if !received || current != "" || ev.Step != currentStep || currentStep != 5 {
					return outOfOrder()
				}
				if ev.Kind == "loaded_only" {
					return fmt.Errorf("%w: %s", ErrCalculationUnavailable, ev.Text)
				}
				log("已收到 Cadence 任务完成回报")
				s.mu.Lock()
				s.loaded = true
				s.mu.Unlock()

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
