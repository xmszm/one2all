// Package bench compares real IPv4 UDP paths. It has no terminal, file access,
// persistent identity, route discovery service or relay of its own.
package bench

import (
	"context"
	"net"
	"time"

	"github.com/pion/transport/v5"
	"one2all/core/mesh"
	"one2all/core/mesh/icepath"
	"one2all/core/online"
)

type Engine string

const (
	RTC  Engine = "WebRTC"
	QUIC Engine = "QUIC"
	KCP  Engine = "KCP"
)

var engines = []Engine{RTC, QUIC, KCP}

const marker = "a=one2all-lab:"

type path struct {
	engine  Engine
	local   bool
	network transport.Net
	secret  string
}

func (p path) rtc() mesh.Options {
	opts := mesh.Options{IPv4Only: true, LoopbackOnly: p.local, LoopbackNet: p.network}
	if !p.local {
		opts.STUN = mesh.PublicSTUN
	}
	return opts
}

func (p path) config() icepath.Options {
	opts := p.rtc()
	return icepath.Options{STUN: opts.STUN, LoopbackOnly: opts.LoopbackOnly, LoopbackNet: opts.LoopbackNet, Profile: icepath.Profile{Media: "m=application 9 UDP/" + string(p.engine) + " one2all-lab", Marker: marker + string(p.engine), CertPrefix: "a=lab-cert:", DNSName: "mesh-lab.invalid", ALPN: "one2all-lab/1"}}
}
func (p path) dial(ctx context.Context, exchange mesh.Exchange) (net.Conn, error) {
	if p.engine == RTC {
		return p.rtc().Dial(ctx, exchange)
	}
	return p.connect(ctx, true, "", exchange)
}
func (p path) answer(ctx context.Context, offer string, send func(string) error) (net.Conn, error) {
	if p.engine == RTC {
		return p.rtc().Answer(ctx, offer, send)
	}
	return p.connect(ctx, false, offer, func(_ context.Context, local string) (string, error) { return offer, send(local) })
}
func (p path) connect(ctx context.Context, client bool, offer string, exchange mesh.Exchange) (net.Conn, error) {
	if p.engine != QUIC && p.engine != KCP || len(p.secret) < 24 {
		return nil, online.ErrInvalid
	}

	opts := p.config()
	if !client {
		if e := opts.Validate(offer); e != nil {
			return nil, e
		}
	}
	ep, e := opts.Prepare(ctx)
	if e != nil {
		return nil, e
	}
	keep := false
	defer func() {
		if !keep {
			ep.Close()
		}
	}()
	remote, e := exchange(ctx, ep.SDP)
	if e != nil {
		return nil, e
	}
	setup, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var stream net.Conn
	if p.engine == QUIC {
		stream, e = ep.QUIC(setup, client, remote)
	} else {
		udp, _, err := ep.Connect(setup, client, remote)
		if err != nil {
			return nil, err
		}
		answer := ep.SDP
		if client {
			offer, answer = ep.SDP, remote
		}
		stream, e = p.kcp(udp, offer, answer)
	}
	if e != nil {
		return nil, e
	}
	keep = true
	return stream, nil
}
