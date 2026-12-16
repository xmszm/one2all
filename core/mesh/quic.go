package mesh

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"one2all/core/mesh/icepath"
	"one2all/core/online"
)

// A single encrypted, signed v3 offer remains valid WebRTC SDP. Older nodes
// ignore the optional attribute. A new node signs exactly one answer, selecting
// either its independent IPv4 ICE/QUIC endpoint or the original DataChannel.
const quicAttribute = "a=x-one2all-quic-v1:"
const quicMedia = "m=application 9 UDP/QUIC one2all-ssh-v1"
const quicMarker = "a=one2all-transport:quic-v1"

var ErrQUICPath = errors.New("QUIC 直连路径不可用")

func (o Options) quicOptions() icepath.Options {
	return icepath.Options{STUN: o.STUN, LoopbackOnly: o.LoopbackOnly, LoopbackNet: o.LoopbackNet,
		Profile: icepath.Profile{Media: quicMedia, Marker: quicMarker, CertPrefix: "a=one2all-cert:", ALPN: "one2all-ssh/1", DNSName: "one2all-peer.invalid"},
	}
}

// Gather concurrently, not serially. Always take ownership of the result even
// on cancellation, so an unused port or agent cannot outlive this attempt.
func (o Options) gatherOffer(ctx context.Context, desc func() ([]byte, error)) (string, *icepath.Endpoint, error) {
	if !o.PreferQUIC {
		rtc, e := desc()
		return string(rtc), nil, e
	}
	wait, cancel := context.WithCancel(ctx)
	defer cancel()
	ready := make(chan *icepath.Endpoint, 1)
	go func() { ep, _ := o.quicOptions().Prepare(wait); ready <- ep }()
	rtc, e := desc()
	if e != nil {
		cancel()
	}
	ep := <-ready
	if ep == nil {
		return string(rtc), nil, e
	}
	if e != nil {
		ep.Close()
		return "", nil, e
	}
	offer := string(rtc) + quicAttribute + base64.RawStdEncoding.EncodeToString([]byte(ep.SDP)) + "\r\n"
	if !online.ValidSDP(offer) {
		ep.Close()
		return string(rtc), nil, nil
	}
	return offer, ep, nil
}

func (o Options) splitOffer(offer string) (string, string, error) {
	if !o.PreferQUIC || !strings.Contains(offer, quicAttribute) {
		return offer, "", nil
	}
	rtc, encoded, ok := strings.Cut(offer, quicAttribute)
	if !ok || !strings.HasSuffix(rtc, "\r\n") || !online.ValidSDP(rtc) || !strings.HasSuffix(encoded, "\r\n") {
		return "", "", online.ErrInvalid
	}
	encoded = strings.TrimSuffix(encoded, "\r\n")
	raw, e := base64.RawStdEncoding.Strict().DecodeString(encoded)
	if e != nil || base64.RawStdEncoding.EncodeToString(raw) != encoded || o.quicOptions().Validate(string(raw)) != nil {
		return "", "", online.ErrInvalid
	}
	return rtc, string(raw), nil
}

// The public address stays opaque. Keep mesh.Network so SSH pooled routes and
// the desktop's revocation logic treat both transports as direct P2P.
type quicAddress struct {
	address
	stream *icepath.Stream
}

func (a quicAddress) PathRTT() time.Duration { return a.stream.PathRTT() }
func IsQUIC(addr net.Addr) bool              { _, ok := addr.(quicAddress); return ok }

type quicConn struct{ *icepath.Stream }

func (c *quicConn) LocalAddr() net.Addr  { return address("local") }
func (c *quicConn) RemoteAddr() net.Addr { return quicAddress{address("peer"), c.Stream} }

func establishQUIC(parent context.Context, ep *icepath.Endpoint, client bool, remote string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(parent, connectTimeout)
	defer cancel()
	stream, e := ep.QUIC(ctx, client, remote)
	if e != nil {
		ep.Close()
		if parent.Err() != nil {
			return nil, parent.Err()
		}
		if errors.Is(e, icepath.ErrPath) {
			return nil, fmt.Errorf("%w: %w: %w", ErrConnectivity, ErrQUICPath, e)
		}
		return nil, e
	}
	// OpenStreamSync is lazy: transmit a fixed preface so the server may accept
	// the stream before either side starts SSH. This is not a second handshake.
	if client {
		_, e = stream.Write([]byte{1})
	} else {
		var b [1]byte
		deadline, _ := ctx.Deadline()
		stream.SetReadDeadline(deadline)
		_, e = io.ReadFull(stream, b[:])
		stream.SetReadDeadline(time.Time{})
		if e == nil && b[0] != 1 {
			e = online.ErrInvalid
		}
	}
	if e != nil || ctx.Err() != nil {
		stream.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, e
	}
	return &quicConn{stream}, nil
}
