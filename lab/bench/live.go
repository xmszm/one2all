package bench

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"one2all/core/mesh"
	"one2all/core/online"
)

const desktopName = "one2all-lab-echo-v1"
const liveSamples = 40

type Events struct {
	Invite func(string)
	Status func(string)
	Result func(Result)
}

// The pairing lifetime is limited to one run. Neither side loads production
// keys, modifies node bindings, nor accepts a shell / exec / subsystem channel.
func Phone(parent context.Context, ev Events) error {
	ctx, cancel := context.WithTimeout(parent, 8*time.Minute)
	defer cancel()
	phone, e := key()
	if e != nil {
		return e
	}
	c := online.Client{Key: phone, Hub: online.DefaultHub}
	b, e := c.InviteShort(ctx, online.InviteEvents{
		Ready: func(code online.ShortCode, _ time.Time) { ev.Invite("LAB-" + code.Code) },
		Restoring: func(wait bool) {
			if wait {
				ev.Status("正在恢复临时连接…")
			} else {
				ev.Status("等待电脑加入…")
			}
		},
		Claimed: func() { ev.Invite(""); ev.Status("正在验证电脑…") }, Approved: func() { ev.Status("正在准备直连测试…") },
	})
	if e != nil {
		return e
	}
	if b.Grant.Name != desktopName {
		return online.ErrDenied
	}
	host, e := online.Public(b.Grant.Host)
	if e != nil {
		return e
	}
	d := online.Direct{Client: c, Binding: b}
	var failed error
	for _, engine := range engines {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		ev.Status("正在测试 " + string(engine) + "…")
		p := path{engine: engine, secret: b.Secret}
		r := Result{Engine: engine}
		trial, stop := context.WithTimeout(ctx, time.Minute)
		err := measure(trial, phone, host, func() (net.Conn, error) { return liveDial(trial, d, p) }, liveSamples, &r)
		stop()
		if err != nil {
			failed = errors.Join(failed, err)
		}
		ev.Result(r)
	}
	return failed
}
func liveDial(ctx context.Context, d online.Direct, p path) (net.Conn, error) {
	// As in the app, prepare the signed route while collecting UDP candidates.
	setup, cancel := context.WithTimeout(ctx, mesh.Timeout)
	defer cancel()
	type result struct {
		exchange mesh.Exchange
		e        error
	}
	prepared := make(chan result, 1)
	go func() {
		for i := 0; ; i++ {
			fn, closeRoute, e := d.PrepareOffer(setup, d.Binding.Grant.HostID())
			if e == nil {
				context.AfterFunc(setup, closeRoute)
			}
			if !errors.Is(e, online.ErrOffline) || i == 2 {
				prepared <- result{fn, e}
				return
			}
			select {
			case <-setup.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	}()
	return p.dial(setup, func(wait context.Context, offer string) (string, error) {
		select {
		case <-wait.Done():
			return "", wait.Err()
		case r := <-prepared:
			if r.e != nil {
				return "", r.e
			}
			return r.exchange(wait, offer)
		}
	})
}
func engineFor(offer string) (Engine, error) {
	if !online.ValidSDP(offer) {
		return "", online.ErrInvalid
	}
	for _, e := range []Engine{QUIC, KCP} {
		if strings.Contains(offer, "\r\n"+marker+string(e)+"\r\n") {
			return e, nil
		}
	}
	if !strings.Contains(offer, marker) && strings.Contains(offer, "webrtc-datachannel") {
		return RTC, nil
	}
	return "", online.ErrInvalid
}
func Desktop(parent context.Context, token string, notify func(string)) error {
	text, ok := strings.CutPrefix(strings.ToUpper(strings.TrimSpace(token)), "LAB-")
	if !ok || len(text) != 6 {
		return online.ErrInvalid
	}
	code, e := online.ParseShort(text)
	if e != nil || code.Address != online.DefaultHub {
		return online.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	host, e := key()
	if e != nil {
		return e
	}
	c := online.Client{Key: host, Hub: online.DefaultHub}
	b, e := c.PairShort(ctx, code, desktopName, func(online.Grant) bool { return true }, func(online.Binding) error { return nil })
	if e != nil {
		return e
	}
	phone, e := online.Public(b.Grant.Admin)
	if e != nil {
		return e
	}
	d := online.Direct{Client: c, Binding: b}
	notify("临时连接已验证，只回送测试数据。")
	var seen sync.Map
	completed := make(chan error, len(engines))
	registration := make(chan error, 1)
	go func() {
		registration <- d.Register(ctx, func(setup context.Context, offer string, send func(string) error) error {
			engine, e := engineFor(offer)
			if e != nil {
				return e
			}
			if _, used := seen.LoadOrStore(engine, true); used {
				return online.ErrDenied
			}
			p := path{engine: engine, secret: b.Secret}
			conn, e := p.answer(setup, offer, send)
			if e != nil {
				completed <- e
				return e
			}
			go func() { completed <- serveEcho(ctx, conn, host, phone) }()
			return nil
		})
	}()
	var errs error
	for range engines {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e := <-registration:
			return e
		case e := <-completed:
			errs = errors.Join(errs, e)
		}
	}
	return errs
}
