// Package bench compares real IPv4 UDP paths. It has no terminal, file access,
// persistent identity, route discovery service or relay of its own.
package bench

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/stun/v4"
	"github.com/pion/transport/v5"
	"one2all/core/mesh"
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
func (p path) allowed(ip net.IP) bool {
	if ip.To4() == nil {
		return false
	}
	if p.local {
		return ip.IsLoopback()
	}
	return ip.IsGlobalUnicast()
}
func (p path) gather(ctx context.Context, cert []byte) (*ice.Agent, string, error) {
	types := []ice.CandidateType{ice.CandidateTypeHost}
	opts := []ice.AgentOption{ice.WithNetworkTypes([]ice.NetworkType{ice.NetworkTypeUDP4}), ice.WithMulticastDNSMode(ice.MulticastDNSModeDisabled), ice.WithIPFilter(p.allowed), ice.WithRemoteIPFilter(p.allowed), ice.WithSTUNGatherTimeout(1500 * time.Millisecond)}
	if p.local {
		opts = append(opts, ice.WithIncludeLoopback())
		if p.network != nil {
			opts = append(opts, ice.WithNet(p.network))
		}
	} else {
		u, e := stun.ParseURI(mesh.PublicSTUN)
		if e != nil {
			return nil, "", e
		}
		types = append(types, ice.CandidateTypeServerReflexive)
		opts = append(opts, ice.WithUrls([]*stun.URI{u}))
	}
	a, e := ice.NewAgentWithOptions(append(opts, ice.WithCandidateTypes(types))...)
	if e != nil {
		return nil, "", e
	}
	success := false
	defer func() {
		if !success {
			a.Close()
		}
	}()
	done := make(chan struct{})
	e = a.OnCandidate(func(c ice.Candidate) {
		if c == nil {
			close(done)
		}
	})
	if e != nil {
		return nil, "", e
	}
	if e = a.GatherCandidates(); e != nil {
		return nil, "", e
	}
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		return nil, "", mesh.ErrCandidates
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	frag, pwd, e := a.GetLocalUserCredentials()
	if e != nil {
		return nil, "", e
	}
	list, e := a.GetLocalCandidates()
	if e != nil {
		return nil, "", e
	}
	var s strings.Builder
	fmt.Fprintf(&s, "v=0\r\nm=application 9 UDP/%s one2all-lab\r\n%s%s\r\na=ice-ufrag:%s\r\na=ice-pwd:%s\r\na=fingerprint:sha-256 %X\r\na=lab-cert:%s\r\n", p.engine, marker, p.engine, frag, pwd, sha256.Sum256(cert), base64.RawStdEncoding.EncodeToString(cert))
	for _, c := range list {
		fmt.Fprintf(&s, "a=candidate:%s\r\n", c.Marshal())
	}
	if !online.ValidSDP(s.String()) {
		return nil, "", mesh.ErrCandidates
	}
	success = true
	return a, s.String(), nil
}

type description struct {
	frag, pwd  string
	cert       []byte
	candidates []ice.Candidate
}

// Live descriptions only enter here after Signal v3 authentication/decryption.
func (p path) parse(s string) (description, error) {
	var d description
	if !online.ValidSDP(s) || p.engine != QUIC && p.engine != KCP {
		return d, online.ErrInvalid
	}
	lines := strings.Split(strings.TrimSuffix(s, "\r\n"), "\r\n")
	if len(lines) < 8 || lines[0] != "v=0" || lines[1] != "m=application 9 UDP/"+string(p.engine)+" one2all-lab" || lines[2] != marker+string(p.engine) {
		return d, online.ErrInvalid
	}
	var ok bool
	d.frag, ok = strings.CutPrefix(lines[3], "a=ice-ufrag:")
	if !ok || len(d.frag) < 4 || len(d.frag) > 256 {
		return d, online.ErrInvalid
	}
	d.pwd, ok = strings.CutPrefix(lines[4], "a=ice-pwd:")
	if !ok || len(d.pwd) < 22 || len(d.pwd) > 256 {
		return d, online.ErrInvalid
	}
	raw, ok := strings.CutPrefix(lines[6], "a=lab-cert:")
	if !ok || len(raw) > 2048 {
		return d, online.ErrInvalid
	}
	var e error
	d.cert, e = base64.RawStdEncoding.DecodeString(raw)
	if e != nil || len(d.cert) == 0 || lines[5] != fmt.Sprintf("a=fingerprint:sha-256 %X", sha256.Sum256(d.cert)) {
		return d, online.ErrInvalid
	}
	for _, line := range lines[7:] {
		raw, ok := strings.CutPrefix(line, "a=candidate:")
		if !ok {
			return d, online.ErrInvalid
		}
		c, e := ice.UnmarshalCandidate(raw)
		if e != nil || c.NetworkType() != ice.NetworkTypeUDP4 || !p.allowed(net.ParseIP(c.Address())) || c.Component() != 1 || c.Port() < 1 || c.Port() > 65535 || c.Type() != ice.CandidateTypeHost && c.Type() != ice.CandidateTypeServerReflexive {
			return d, online.ErrInvalid
		}
		d.candidates = append(d.candidates, c)
	}
	return d, nil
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
	cert, e := identity()
	if e != nil {
		return nil, e
	}
	var d description
	if !client {
		if d, e = p.parse(offer); e != nil {
			return nil, e
		}
	}
	a, local, e := p.gather(ctx, cert.Certificate[0])
	if e != nil {
		return nil, e
	}
	keep := false
	defer func() {
		if !keep {
			a.Close()
		}
	}()
	remote, e := exchange(ctx, local)
	if e != nil {
		return nil, e
	}
	answer := local
	if client {
		offer, answer = local, remote
		if d, e = p.parse(remote); e != nil {
			return nil, e
		}
	}
	for _, c := range d.candidates {
		if e = a.AddRemoteCandidate(c); e != nil {
			return nil, e
		}
	}
	dial := a.Accept
	if client {
		dial = a.Dial
	}
	setup, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	c, e := dial(setup, d.frag, d.pwd)
	if e != nil {
		return nil, e
	}
	pair, e := a.GetSelectedCandidatePair()
	if e != nil || pair == nil || pair.Local.Type() == ice.CandidateTypeRelay || pair.Remote.Type() == ice.CandidateTypeRelay || c.RemoteAddr() == nil {
		return nil, mesh.ErrConnectivity
	}
	stream, e := p.wrap(setup, client, packet{c, c.RemoteAddr()}, cert, d.cert, offer, answer)
	if e == nil {
		keep = true
	}
	return stream, e
}
