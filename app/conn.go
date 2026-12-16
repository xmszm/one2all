package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"app/term"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
)

// fatalError 是重试也没用的错误（电脑不认这台手机、主机指纹变了），不自动重连。
type fatalError struct{ error }

func (e fatalError) Unwrap() error { return e.error }

const (
	retryMin       = time.Second
	retryMax       = 15 * time.Second
	keepaliveEvery = 15 * time.Second
	keepaliveWait  = 10 * time.Second
)

// backoff 是第 n 次失败后等多久再连：1、2、4、8 秒，最多 15 秒。
func backoff(n int) time.Duration {
	d := retryMin
	for i := 1; i < n && d < retryMax; i++ {
		d *= 2
	}
	return min(d, retryMax)
}

// keepalive 定时探一下连接：探不通（换了网络、电脑睡眠）就关掉它，
// 会话随之结束，页面就去重连。不探的话，死掉的连接要很久才发现。
func keepalive(c *ssh.Client, stop, probe <-chan struct{}) {
	t := time.NewTicker(keepaliveEvery)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		case <-probe:
		}
		res := make(chan error, 1)
		go func() {
			_, _, err := c.SendRequest("keepalive@openssh.com", true, nil)
			res <- err
		}()
		select {
		case err := <-res:
			if err != nil {
				c.Close()
				return
			}
		case <-time.After(keepaliveWait):
			c.Close()
			return
		case <-stop:
			return
		}
	}
}

const (
	directRoute = "局域网直连"
	peerRoute   = "P2P · WebRTC"
	quicRoute   = "P2P · QUIC"
)

// Signal v3 is hosted by the LAN process. A legacy join owns a separate PTY pool.
func sessionTarget(n node, route string) node {
	if n.V3 {
		return n
	}
	switch route {
	case directRoute:
		n.Hub = ""
	case peerRoute, quicRoute:
		n.Host = ""
		n.Port = 0
	}
	return n
}

// room 属于应用而不是某次页面挂载。切换视图不会关闭流、回放历史或重建模拟器。
type room struct {
	route                       *ui.Signal[string]
	app                         *app
	device                      node
	name                        string
	term                        *term.Terminal
	message                     *ui.Signal[string]
	busy                        *ui.Signal[bool]
	cancel                      context.CancelFunc
	timer                       *time.Timer
	attempt                     int
	closed, connected, canRetry bool
}

func (r *room) title() string {
	for _, n := range r.app.nodes.Get() {
		if n.id() == r.device.id() {
			return n.Name
		}
	}
	return r.device.Name
}

func (r *room) close() {
	r.closed = true
	if r.cancel != nil {
		r.cancel()
	}
	if r.timer != nil {
		r.timer.Stop()
	}
	r.term.Close()
}

func (r *room) retryChanged(on bool) {
	if r.closed || !r.canRetry || r.busy.Peek() {
		return
	}
	if on {
		r.connect("")
		return
	}
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	r.message.Set("连接已断开")
}

func (r *room) failed(err error, ended bool) {
	r.busy.Set(false)
	r.canRetry = false
	var fatal fatalError
	switch {
	case ended:
		r.message.Set("会话已结束，可重新连接")
	case errors.As(err, &fatal):
		_, hint := connectionIssue(err)
		r.message.Set(hint)
	default:
		r.canRetry = true
		msg, _ := connectionIssue(err)
		if !r.app.autoRetry.Peek() {
			r.message.Set(msg + "，请重试")
			return
		}
		r.attempt++
		delay := backoff(r.attempt)
		r.message.Set(fmt.Sprintf("%s，%d 秒后重试", msg, int(delay/time.Second)))
		r.timer = time.AfterFunc(delay, func() {
			r.app.ctx.Post(func() {
				if !r.closed && r.canRetry && r.app.autoRetry.Peek() {
					r.connect("")
				}
			})
		})
	}
}

func (r *room) connect(code string) {
	if r.closed || r.busy.Peek() || !r.app.live {
		return
	}
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	if r.app.offline && !r.device.V3 && r.device.Host == "" && code == "" {
		r.canRetry = true
		r.message.Set("等待网络恢复…")
		return
	}
	if r.cancel != nil {
		r.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	r.canRetry = false
	r.busy.Set(true)
	r.message.Set("正在连接…")
	quick := false
	if m := r.app.monitors[r.device.id()]; m != nil && m.online.Peek() {
		if st := m.status.Peek(); st != nil {
			quick = st.QuickAttach
		}
	}
	target, reset := sessionTarget(r.device, r.route.Peek()), r.connected
	post := func(fn func()) {
		r.app.ctx.Post(func() {
			if ctx.Err() == nil && !r.closed {
				fn()
			}
		})
	}
	go func() {
		signer, err := clientSigner()
		if err != nil {
			post(func() { r.failed(fatalError{err}, false) })
			return
		}
		cl, fp, release, err := connections.acquire(ctx, target, code, signer)
		if err != nil {
			post(func() { r.failed(err, false) })
			return
		}
		defer release()
		if ctx.Err() != nil {
			return
		}
		if reset {
			r.term.Feed([]byte("\x1bc"))
		}
		exited, err := startShell(ctx, cl, r.term, r.name, quick)
		if err != nil {
			post(func() { r.failed(err, false) })
			return
		}

		post(func() {
			r.busy.Set(false)
			r.message.Set("")
			r.attempt = 0
			r.route.Set(connectionRoute(cl))
			if !r.connected {
				r.connected = true
				r.device.HostKey = fp
				if r.app.monitors[target.id()] == nil || code != "" {
					r.app.remember(r.device)
				}
				r.app.used(r.device)
			}
		})
		ended := <-exited
		post(func() { r.failed(nil, ended) })
	}()
}

// Foreground and network changes probe shared connections without tearing
// down healthy sessions. Explicit exits, rejected keys and detached rooms stay put.
func (a *app) resumeConnections() {
	a.network.resume()
	if !a.live {
		return
	}
	connections.probeAll()
	if a.autoRetry.Peek() {
		for _, r := range a.rooms.Peek() {
			r.retryChanged(true)
		}
	}
}
func (a *app) networkChanged(online bool) {
	a.offline = !online
	for _, n := range a.nodes.Peek() {
		if !online && !n.V3 && n.Host == "" {
			if m := a.monitors[n.id()]; m != nil && !m.online.Peek() {
				m.stop()
				m.fail("等待网络恢复…")
			}
			continue
		}
		if online {
			if m := a.monitors[n.id()]; m != nil && !m.online.Peek() {
				m.stop()
			}
			a.monitorFor(n)
		}
	}
	if online {
		a.resumeConnections()
	}
}
