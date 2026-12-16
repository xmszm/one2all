// Package mesh connects the two endpoints directly. The signaling client can
// exchange only bounded SDP messages. It never returns a transport socket.
package mesh

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/transport/v5"
	"github.com/pion/webrtc/v4"
	"one2all/core/online"
)

const (
	channelName = "one2all-p2p-v2"
	// Both ends select their own STUN configuration. No remote server-supplied URLs.
	PublicSTUN = "stun:stun.cloudflare.com:3478"
	// Both peers collect candidates; a WSS round trip must not consume
	// the time needed for ICE checks and DTLS after the answer arrives.
	gatherTimeout   = 4 * time.Second
	connectTimeout  = 12 * time.Second
	exchangeTimeout = online.SignalLifetime + 8*time.Second
	Timeout         = gatherTimeout + exchangeTimeout + connectTimeout
)

var ErrCandidates = errors.New("无法获取直连地址")
var ErrExchange = errors.New("信令协商失败")
var ErrConnectivity = errors.New("P2P 直连未建立")
var ErrUnavailable = errors.New("P2P 直连失败，请检查网络或切回同一局域网")

type Options struct {
	// Empty uses only host candidates. Set independently on consenting peers.
	STUN         string
	LoopbackOnly bool // restrict both sides to loopback for isolated tests
	IPv4Only     bool
	PreferQUIC   bool          // Only enable on authenticated, signed Signal v3 exchanges.
	LoopbackNet  transport.Net // Optional impairment fixture, only for isolated tests.
}

type peer struct {
	pc      *webrtc.PeerConnection
	ready   chan *stream
	failed  chan struct{}
	claimed atomic.Bool
}

func (o Options) newPeer() (*peer, error) {
	var se webrtc.SettingEngine
	// The first valid candidate pair need not be the fastest one. Pion can
	// renominate a better validated direct pair on the same DTLS connection.
	if err := se.SetICERenomination(webrtc.WithRenominationInterval(10 * time.Second)); err != nil {
		return nil, err
	}
	se.DetachDataChannels()
	se.EnableDataChannelBlockWrite(true)
	se.SetSCTPMaxMessageSize(chunk)
	se.SetSCTPMaxReceiveBufferSize(1 << 20)
	networks := []webrtc.NetworkType{webrtc.NetworkTypeUDP4, webrtc.NetworkTypeUDP6}
	if o.IPv4Only {
		networks = networks[:1]
	}
	if o.LoopbackNet != nil {
		if !o.LoopbackOnly {
			return nil, ErrUnavailable
		}
		se.SetNet(o.LoopbackNet)
	}
	se.SetNetworkTypes(networks)
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	se.SetSTUNGatherTimeout(1500 * time.Millisecond)
	se.SetICETimeouts(5*time.Second, 8*time.Second, 2*time.Second)
	filter := func(ip net.IP) bool { return ip.IsGlobalUnicast() }
	if o.LoopbackOnly {
		if o.STUN != "" {
			return nil, ErrUnavailable
		}
		se.SetIncludeLoopbackCandidate(true)
		filter = func(ip net.IP) bool { return ip.IsLoopback() }
	}
	se.SetIPFilter(filter)
	se.SetRemoteIPFilter(filter)
	cfg := webrtc.Configuration{}
	if o.STUN != "" {
		if !strings.HasPrefix(o.STUN, "stun:") {
			return nil, ErrUnavailable
		}
		cfg.ICEServers = []webrtc.ICEServer{{URLs: []string{o.STUN}}}
	}
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(cfg)
	if err != nil {
		return nil, err
	}
	p := &peer{pc: pc, ready: make(chan *stream, 1), failed: make(chan struct{}, 1)}
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if state == webrtc.PeerConnectionStateFailed || state == webrtc.PeerConnectionStateClosed {
			select {
			case p.failed <- struct{}{}:
			default:
			}
			if state == webrtc.PeerConnectionStateFailed {
				go pc.Close()
			}
		}
	})
	return p, nil
}
func (p *peer) channel(dc *webrtc.DataChannel) {
	if dc.Label() != channelName || !dc.Ordered() || dc.MaxRetransmits() != nil || dc.MaxPacketLifeTime() != nil || !p.claimed.CompareAndSwap(false, true) {
		dc.Close()
		return
	}
	dc.OnOpen(func() {
		d, err := dc.DetachWithDeadline()
		if err != nil {
			go p.pc.Close()
			return
		}
		select {
		case p.ready <- &stream{dc: d, pc: p.pc}:
		default:
			d.Close()
		}
	})
}
func (p *peer) gather(parent context.Context, desc webrtc.SessionDescription) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, gatherTimeout)
	defer cancel()
	done := webrtc.GatheringCompletePromise(p.pc)
	if err := p.pc.SetLocalDescription(desc); err != nil {
		return nil, err
	}
	select {
	case <-done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	local := p.pc.LocalDescription()
	if local == nil || !online.ValidSDP(local.SDP) {
		return nil, ErrUnavailable
	}
	return []byte(local.SDP), nil
}
func (p *peer) wait(parent context.Context) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(parent, connectTimeout)
	defer cancel()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.failed:
		return nil, ErrUnavailable
	case c := <-p.ready:
		pair, err := p.pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair()
		if err != nil || pair == nil || pair.Local.Typ == webrtc.ICECandidateTypeRelay || pair.Remote.Typ == webrtc.ICECandidateTypeRelay {
			return nil, ErrUnavailable
		}
		return c, nil
	}
}

// Exchange is the complete signaling interface; no byte stream can be returned.
type Exchange func(context.Context, string) (string, error)

func (o Options) Dial(parent context.Context, exchange Exchange) (net.Conn, error) {
	if parent.Err() != nil {
		return nil, parent.Err()
	}
	ctx, cancel := context.WithTimeout(parent, Timeout)
	defer cancel()
	p, err := o.newPeer()
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			p.pc.Close()
		}
	}()
	dc, err := p.pc.CreateDataChannel(channelName, nil)
	if err != nil {
		return nil, err
	}
	p.channel(dc)
	desc, err := p.pc.CreateOffer(nil)
	if err != nil {
		return nil, err
	}
	offer, ep, err := o.gatherOffer(ctx, func() ([]byte, error) { return p.gather(ctx, desc) })
	defer func() {
		if ep != nil {
			ep.Close()
		}
	}()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCandidates, err)
	}
	signalCtx, end := context.WithTimeout(ctx, exchangeTimeout)
	answer, err := exchange(signalCtx, offer)
	end()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrExchange, err)
	}
	if !online.ValidSDP(answer) {
		return nil, online.ErrInvalid
	}
	if strings.Contains(answer, quicMedia) || strings.Contains(answer, quicMarker) {
		if ep == nil {
			return nil, online.ErrInvalid
		}
		q := ep
		ep = nil
		return establishQUIC(ctx, q, true, answer)
	}
	if ep != nil {
		ep.Close()
		ep = nil
	}
	if err = p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}); err != nil {
		return nil, err
	}
	c, err := p.wait(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConnectivity, err)
	}
	keep = true
	return c, nil
}

// Answer is called only after the desktop verified the phone's signed offer.
func (o Options) Answer(parent context.Context, offer string, send func(string) error) (net.Conn, error) {
	if !online.ValidSDP(offer) {
		return nil, online.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, Timeout)
	defer cancel()
	offer, remote, err := o.splitOffer(offer)
	if err != nil {
		return nil, err
	}
	if remote != "" {
		ep, e := o.quicOptions().Prepare(ctx)
		if e == nil {
			if e = send(ep.SDP); e != nil {
				ep.Close()
				return nil, e
			}
			return establishQUIC(ctx, ep, false, remote)
		}
		// If we cannot gather local QUIC candidates, answer the original offer.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	p, err := o.newPeer()
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			p.pc.Close()
		}
	}()
	p.pc.OnDataChannel(p.channel)
	if err = p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err != nil {
		return nil, err
	}
	desc, err := p.pc.CreateAnswer(nil)
	if err != nil {
		return nil, err
	}
	answer, err := p.gather(ctx, desc)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCandidates, err)
	}
	if err = send(string(answer)); err != nil {
		return nil, err
	}
	c, err := p.wait(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConnectivity, err)
	}
	keep = true
	return c, nil
}
