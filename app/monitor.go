package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync/atomic"
	"time"

	"one2all/core/status"

	"github.com/egoist/mygo/ui"
)

// histLen 是保留的采样数：每 2 秒一个，共 5 分钟。
const histLen = 150

// sample 是图表上的一个点。
type sample struct {
	at       time.Time
	cpu, mem float64 // 百分比
	rx, tx   float64 // 字节/秒
}

// monitor 是一台电脑的实时监控：一条 SSH 连接上运行 one2all watch，
// 电脑每 2 秒推一次探针数据。断了就自动重连。
type monitor struct {
	name string
	n    atomic.Pointer[node]

	// 以下 signal 只在主线程写。
	status                 *ui.Signal[*status.Status]
	hist                   *ui.Signal[[]sample]
	online                 *ui.Signal[bool]
	state                  *ui.Signal[string]
	issue                  *ui.Signal[string]
	route                  *ui.Signal[string]
	latency, peak, pathRTT *ui.Signal[string]
	localAddr              *ui.Signal[string]

	prev   *status.Status // 上一次采样，算网速用；只在主线程用
	cancel context.CancelFunc
}

func newMonitor(n node) *monitor {
	m := &monitor{
		name:   n.Name,
		status: ui.NewSignal[*status.Status](nil),
		hist:   ui.NewSignalFunc[[]sample](nil, func(a, b []sample) bool { return false }),
		online: ui.NewSignal(false),
		state:  ui.NewSignal("未连接"),
		issue:  ui.NewSignal(""),
		route:  ui.NewSignal(""), latency: ui.NewSignal(""), peak: ui.NewSignal(""), pathRTT: ui.NewSignal(""), localAddr: ui.NewSignal(""),
	}
	m.n.Store(&n)
	return m
}

func (m *monitor) node() node { return *m.n.Load() }

// monitorFor 找到或建出 n 的监控；App 在运行时顺便开始连接。在主线程调。
func (a *app) monitorFor(n node) *monitor {
	m, ok := a.monitors[n.id()]
	if !ok {
		m = newMonitor(n)
		a.monitors[n.id()] = m
	} else {
		if old := m.node(); old.Hub != n.Hub || old.Host != n.Host || old.Port != n.Port || old.P2P != n.P2P || old.V3 != n.V3 {
			m.stop()
		}
		m.n.Store(&n)
		m.name = n.Name
	}
	if a.live && (!a.offline || n.Host != "" || n.V3) && !a.monitorsPaused && a.ctx != nil && m.cancel == nil {
		ctx, cancel := context.WithCancel(context.Background())
		m.cancel = cancel
		go m.loop(ctx, a.ctx)
	}
	return m
}

func (m *monitor) stop() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
}

// push 收下一次采样。在主线程调。
func (m *monitor) push(st *status.Status) {
	sm := sample{at: st.Time, cpu: st.CPUPercent, rx: math.NaN(), tx: math.NaN()}
	if sm.at.IsZero() {
		sm.at = time.Now()
	}
	h := m.hist.Peek()
	if len(h) > 0 && (!sm.at.After(h[len(h)-1].at) || sm.at.Sub(h[len(h)-1].at) > 6*time.Second) {
		h = nil
		m.prev = nil
	}
	if st.MemTotal > 0 {
		sm.mem = 100 * float64(st.MemUsed) / float64(st.MemTotal)
	}
	if p := m.prev; p != nil {
		if dt := st.Time.Sub(p.Time).Seconds(); dt > 0 && st.NetRx >= p.NetRx && st.NetTx >= p.NetTx {
			sm.rx = float64(st.NetRx-p.NetRx) / dt
			sm.tx = float64(st.NetTx-p.NetTx) / dt
		}
	}
	m.prev = st
	h = append(slices.Clone(h), sm)
	if len(h) > histLen {
		h = h[len(h)-histLen:]
	}
	m.hist.Set(h)
	m.status.Set(st)
	m.online.Set(true)
	m.state.Set("在线")
	m.issue.Set("")
}

func (m *monitor) fail(msg string) {
	m.prev = nil
	m.online.Set(false)
	m.state.Set(msg)
	m.issue.Set("")
	m.route.Set("")
	m.localAddr.Set("")
	m.latency.Set("")
	m.peak.Set("")
	m.pathRTT.Set("")
}

// loop 一直连着电脑，断了按 1、2、4…15 秒重连。
func (m *monitor) loop(ctx context.Context, c *ui.Context) {
	attempt := 0
	for {
		c.Post(func() {
			if ctx.Err() == nil && !m.online.Peek() && m.issue.Peek() == "" {
				m.state.Set("连接中…")
			}
		})
		got, err := m.watch(ctx, c)
		if ctx.Err() != nil {
			return
		}
		if got {
			attempt = 0
		}
		attempt++
		msg, hint := connectionIssue(err)
		var fe fatalError
		fatal := errors.As(err, &fe)
		c.Post(func() {
			if ctx.Err() == nil {
				m.fail(msg)
				m.issue.Set(hint)
			}
		})
		if fatal {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff(attempt)):
		}
	}
}

// watch 连一次，读到连接断开。got 表示这次收到过数据。
func (m *monitor) watch(ctx context.Context, c *ui.Context) (got bool, err error) {
	signer, err := clientSigner()
	if err != nil {
		return false, errPhoneKey
	}
	cl, _, release, err := connections.acquire(ctx, m.node(), "", signer)
	if err != nil {
		return false, err
	}
	defer release()
	route := connectionRoute(cl)
	local := ""
	if route == directRoute {
		local = cl.RemoteAddr().String()
	}
	c.Post(func() {
		if ctx.Err() == nil {
			m.route.Set(route)
			m.localAddr.Set(local)
			m.latency.Set("")
			m.peak.Set("")
			m.pathRTT.Set("")
		}
	})
	sess, closeSession, err := sessionWithContext(ctx, cl)
	if err != nil {
		return false, err
	}
	defer closeSession()
	out, err := sess.StdoutPipe()
	if err != nil {
		return false, err
	}
	if err := sess.Start("one2all watch 2"); err != nil {
		return false, err
	}
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	probe, cancelProbe := context.WithCancel(ctx)
	defer cancelProbe()
	// A channel request does not wait on SSH's global keepalive request mutex.
	go monitorLatency(probe, func() error { _, e := sess.SendRequest("one2all-rtt", true, nil); return e }, func(median, peak time.Duration) {
		path := time.Duration(0)
		if addr, ok := cl.RemoteAddr().(interface{ PathRTT() time.Duration }); ok {
			path = addr.PathRTT()
		}
		c.Post(func() {
			if probe.Err() == nil {
				m.latency.Set(millis(median))
				m.peak.Set(millis(peak))
				m.pathRTT.Set(millis(path))
			}
		})
	})
	for sc.Scan() {
		st := new(status.Status)
		if json.Unmarshal(sc.Bytes(), st) != nil {
			continue
		}
		got = true
		c.Post(func() {
			if ctx.Err() == nil {
				m.push(st)
			}
		})
	}
	return got, sess.Wait()
}

// 给界面用的读数，都会跟踪 signal。

func (m *monitor) cpuFrac() float64 {
	if st := m.status.Get(); st != nil {
		return st.CPUPercent / 100
	}
	return 0
}

func (m *monitor) memFrac() float64 {
	if st := m.status.Get(); st != nil && st.MemTotal > 0 {
		return float64(st.MemUsed) / float64(st.MemTotal)
	}
	return 0
}

// text 用最新的采样做一段文字，还没有数据时是「—」。
func (m *monitor) text(f func(st *status.Status) string) func() string {
	return func() string {
		if st := m.status.Get(); st != nil {
			return f(st)
		}
		return "—"
	}
}

func millis(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	return fmt.Sprintf("%d ms", max(int64(1), d.Milliseconds()))
}

// One sequential burst per interval. Keep the worst sample visible rather than
// hiding spikes in the median. Closing the watch session unblocks SendRequest.
func monitorLatency(ctx context.Context, ping func() error, report func(time.Duration, time.Duration)) {
	for ctx.Err() == nil {
		var times [3]time.Duration
		for i := range times {
			start := time.Now()
			if ctx.Err() != nil || ping() != nil {
				return
			}
			times[i] = max(time.Nanosecond, time.Since(start))
		}
		slices.Sort(times[:])
		report(times[1], times[2])
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Second):
		}
	}
}
