package main

import (
	"bytes"
	"io"
	"os"
	"sort"
	"sync"
	"time"

	"one2all/core/status"

	pty "github.com/aymanbagabas/go-pty"
)

// ringSize 是每个会话保留的最近输出，重连时回放给客户端。
const ringSize = 256 << 10

// SessionInfo 的定义在 core/status，手机端也用它。
type SessionInfo = status.Session

// sessions 是保持运行的终端会话：客户端断开后 shell 继续跑，
// 下次 attach 同名会话就回到原来的画面。
type sessions struct {
	mu    sync.Mutex
	shell string
	m     map[string]*session
}

type session struct {
	name    string
	command string
	p       pty.Pty
	cmd     *pty.Cmd
	created time.Time
	closeP  sync.Once

	mu         sync.Mutex
	clients    map[*client]struct{}
	ring       []byte
	cols, rows int

	code int
	done chan struct{}
}

type client struct {
	out  chan []byte
	gone chan struct{}
	once sync.Once
}

func (c *client) kill() { c.once.Do(func() { close(c.gone) }) }

func (m *sessions) get(name string, cols, rows int, env []string) (*session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.m[name]; ok {
		return s, nil
	}
	if cols <= 0 || rows <= 0 {
		cols, rows = 80, 24
	}
	p, cmd, err := startPTY(m.shell, interactiveArgs(m.shell), cols, rows, env)
	if err != nil {
		return nil, err
	}
	s := &session{
		name: name, command: m.shell, p: p, cmd: cmd, created: time.Now(),
		clients: map[*client]struct{}{}, cols: cols, rows: rows, done: make(chan struct{}),
	}
	m.m[name] = s
	go s.pump(func() {
		m.mu.Lock()
		if m.m[name] == s {
			delete(m.m, name)
		}
		m.mu.Unlock()
	})
	return s, nil
}

func (m *sessions) list() []SessionInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []SessionInfo{}
	for _, s := range m.m {
		s.mu.Lock()
		info := SessionInfo{Name: s.name, Command: s.command, Clients: len(s.clients), Cols: s.cols, Rows: s.rows, Created: s.created}
		s.mu.Unlock()
		if s.cmd.Process != nil {
			info.PID = s.cmd.Process.Pid
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (m *sessions) kill(name string) bool {
	m.mu.Lock()
	s := m.m[name]
	delete(m.m, name)
	m.mu.Unlock()
	if s == nil {
		return false
	}
	if s.cmd.Process != nil {
		s.cmd.Process.Kill()
	}
	s.closePTY()
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
	}
	return true
}

func startPTY(shell string, args []string, cols, rows int, env []string) (pty.Pty, *pty.Cmd, error) {
	p, err := pty.New()
	if err != nil {
		return nil, nil, err
	}
	if cols <= 0 || rows <= 0 {
		cols, rows = 80, 24
	}
	if err := p.Resize(cols, rows); err != nil {
		p.Close()
		return nil, nil, err
	}
	c := p.Command(shell, args...)
	c.Env = append(os.Environ(), env...)
	if home, err := os.UserHomeDir(); err == nil {
		c.Dir = home
	}
	if err := c.Start(); err != nil {
		p.Close()
		return nil, nil, err
	}
	return p, c, nil
}

func ptyExitCode(err error, c *pty.Cmd) int {
	if c != nil && c.ProcessState != nil {
		return c.ProcessState.ExitCode()
	}
	if err != nil {
		return 1
	}
	return 0
}

func (s *session) closePTY() { s.closeP.Do(func() { s.p.Close() }) }

// pump 把终端输出发给所有连着的客户端，并记进 ring 供重连回放。
func (s *session) pump(onExit func()) {
	waited := make(chan struct{})
	go func() {
		err := s.cmd.Wait()
		s.code = ptyExitCode(err, s.cmd)
		// 留一点时间读完最后的输出；Windows 的 ConPTY 要关掉后读端才会结束。
		time.Sleep(100 * time.Millisecond)
		s.closePTY()
		close(waited)
	}()
	buf := make([]byte, 32<<10)
	for {
		n, err := s.p.Read(buf)
		if n > 0 {
			s.broadcast(buf[:n])
		}
		if err != nil {
			break
		}
	}
	<-waited
	onExit()
	close(s.done)
}

func (s *session) broadcast(p []byte) {
	data := append([]byte(nil), p...)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ring = append(s.ring, data...)
	if len(s.ring) > 2*ringSize {
		s.ring = append([]byte(nil), s.ring[len(s.ring)-ringSize:]...)
	}
	for c := range s.clients {
		select {
		case c.out <- data:
		default: // 客户端太慢，断开它，避免拖住整个会话
			c.kill()
			delete(s.clients, c)
		}
	}
}

// attach 登记一个客户端：先回放最近的输出，再调一下终端尺寸，
// 让 pi 这类全屏 TUI 按客户端的大小重画。
func (s *session) attach(cols, rows int) *client {
	c := &client{out: make(chan []byte, 1024), gone: make(chan struct{})}
	s.mu.Lock()
	if r := s.ring; len(r) > 0 {
		if len(r) > ringSize {
			r = r[len(r)-ringSize:]
			if i := bytes.IndexByte(r, '\n'); i >= 0 { // 从整行开始，避免半截转义序列
				r = r[i+1:]
			}
		}
		c.out <- append([]byte("\x1b[0m\x1b[H\x1b[2J"), r...)
	}
	s.clients[c] = struct{}{}
	s.mu.Unlock()
	s.resize(cols, rows, true)
	return c
}

func (s *session) detach(c *client) {
	s.mu.Lock()
	delete(s.clients, c)
	s.mu.Unlock()
	c.kill()
}

func (s *session) resize(cols, rows int, nudge bool) {
	if cols <= 0 || rows <= 0 {
		return
	}
	s.mu.Lock()
	same := s.cols == cols && s.rows == rows
	s.cols, s.rows = cols, rows
	s.mu.Unlock()
	if nudge && same && rows > 1 {
		s.p.Resize(cols, rows-1)
		time.Sleep(50 * time.Millisecond)
	}
	if !same || nudge {
		s.p.Resize(cols, rows)
	}
}

// serve 把发给这个客户端的输出写到它的 SSH 通道。
func (s *session) serve(c *client, w io.Writer) {
	for {
		select {
		case b := <-c.out:
			if _, err := w.Write(b); err != nil {
				c.kill()
				return
			}
		case <-c.gone:
			return
		case <-s.done:
			for {
				select {
				case b := <-c.out:
					w.Write(b)
				default:
					return
				}
			}
		}
	}
}
