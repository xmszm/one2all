// Package icepath prepares single-use IPv4 ICE endpoints. Its wire profile is
// chosen locally, never by the peer. The caller must authenticate the entire
// offer/answer before providing a remote description to this package.
package icepath

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/stun/v4"
	"github.com/pion/transport/v5"
	"one2all/core/online"
)

var ErrCandidates = errors.New("no usable UDP candidates")
var ErrPath = errors.New("ICE path unavailable")

// A Profile defines an exact SDP envelope. Keep test and production formats distinct.
type Profile struct {
	Media, Marker, CertPrefix, ALPN, DNSName string
}
type Options struct {
	Profile
	STUN         string
	LoopbackOnly bool
	LoopbackNet  transport.Net
}
type Endpoint struct {
	opts  Options
	agent *ice.Agent
	cert  tls.Certificate
	SDP   string
}

func (ep *Endpoint) Close() error { return ep.agent.Close() }
func (p Options) Prepare(ctx context.Context) (*Endpoint, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if p.LoopbackOnly && p.STUN != "" || !p.LoopbackOnly && p.LoopbackNet != nil {
		return nil, online.ErrInvalid
	}
	cert, e := identity(p.DNSName)
	if e != nil {
		return nil, e
	}
	a, s, e := p.gather(ctx, cert.Certificate[0])
	if e != nil {
		return nil, e
	}
	return &Endpoint{p, a, cert, s}, nil
}
func (p Options) Validate(s string) error { _, e := p.parse(s); return e }
func (p Options) allowed(ip net.IP) bool {
	if ip.To4() == nil {
		return false
	}
	if p.LoopbackOnly {
		return ip.IsLoopback()
	}
	return ip.IsGlobalUnicast()
}
func (p Options) gather(ctx context.Context, cert []byte) (*ice.Agent, string, error) {
	types := []ice.CandidateType{ice.CandidateTypeHost}
	opts := []ice.AgentOption{ice.WithNetworkTypes([]ice.NetworkType{ice.NetworkTypeUDP4}), ice.WithMulticastDNSMode(ice.MulticastDNSModeDisabled), ice.WithIPFilter(p.allowed), ice.WithRemoteIPFilter(p.allowed), ice.WithSTUNGatherTimeout(1500 * time.Millisecond)}
	if p.LoopbackOnly {
		opts = append(opts, ice.WithIncludeLoopback())
		if p.LoopbackNet != nil {
			opts = append(opts, ice.WithNet(p.LoopbackNet))
		}
	} else if p.STUN != "" {
		if !strings.HasPrefix(p.STUN, "stun:") {
			return nil, "", online.ErrInvalid
		}
		u, e := stun.ParseURI(p.STUN)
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
		return nil, "", ErrCandidates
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
	fmt.Fprintf(&s, "v=0\r\n%s\r\n%s\r\na=ice-ufrag:%s\r\na=ice-pwd:%s\r\na=fingerprint:sha-256 %X\r\n%s%s\r\n", p.Media, p.Marker, frag, pwd, sha256.Sum256(cert), p.CertPrefix, base64.RawStdEncoding.EncodeToString(cert))
	for _, c := range list {
		fmt.Fprintf(&s, "a=candidate:%s\r\n", c.Marshal())
	}
	if !online.ValidSDP(s.String()) {
		return nil, "", ErrCandidates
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
func (p Options) parse(s string) (description, error) {
	var d description
	if !online.ValidSDP(s) {
		return d, online.ErrInvalid
	}
	lines := strings.Split(strings.TrimSuffix(s, "\r\n"), "\r\n")
	if len(lines) < 8 || lines[0] != "v=0" || lines[1] != p.Media || lines[2] != p.Marker {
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
	raw, ok := strings.CutPrefix(lines[6], p.CertPrefix)
	if !ok || len(raw) > 2048 {
		return d, online.ErrInvalid
	}
	var e error
	d.cert, e = base64.RawStdEncoding.DecodeString(raw)
	if e != nil || len(d.cert) == 0 || lines[5] != fmt.Sprintf("a=fingerprint:sha-256 %X", sha256.Sum256(d.cert)) {
		return d, online.ErrInvalid
	}
	if _, e := x509.ParseCertificate(d.cert); e != nil {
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
	if len(d.candidates) == 0 || len(d.candidates) > 128 {
		return d, online.ErrInvalid
	}
	return d, nil
}

// Connect returns a datagram socket limited to the nominated peer. A successful
// caller owns the endpoint until the data connection is closed.
func (ep *Endpoint) Connect(ctx context.Context, client bool, remote string) (Packet, []byte, error) {
	d, e := ep.opts.parse(remote)
	if e != nil {
		return Packet{}, nil, e
	}
	a := ep.agent
	for _, c := range d.candidates {
		if e = a.AddRemoteCandidate(c); e != nil {
			return Packet{}, nil, online.ErrInvalid
		}
	}
	dial := a.Accept
	if client {
		dial = a.Dial
	}
	c, e := dial(ctx, d.frag, d.pwd)
	if e != nil {
		return Packet{}, nil, errors.Join(ErrPath, e)
	}
	pair, e := a.GetSelectedCandidatePair()
	if e != nil || pair == nil || pair.Local.Type() == ice.CandidateTypeRelay || pair.Remote.Type() == ice.CandidateTypeRelay || c.RemoteAddr() == nil {
		return Packet{}, nil, ErrPath
	}
	return Packet{c, c.RemoteAddr()}, d.cert, nil
}
