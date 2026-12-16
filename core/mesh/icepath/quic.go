package icepath

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/pion/ice/v4"
	"github.com/quic-go/quic-go"
	"math/big"
	"one2all/core/online"
)

// ICE preserves datagrams. Expose only its selected peer, never arbitrary
// destinations. No extra UDP socket is opened after nomination.
type Packet struct {
	*ice.Conn
	peer net.Addr
}

func (p Packet) ReadFrom(buf []byte) (int, net.Addr, error) { n, e := p.Read(buf); return n, p.peer, e }
func (p Packet) WriteTo(b []byte, addr net.Addr) (int, error) {
	if addr == nil || addr.String() != p.peer.String() {
		return 0, online.ErrDenied
	}
	return p.Write(b)
}

func identity(name string) (tls.Certificate, error) {
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		return tls.Certificate{}, e
	}
	now := time.Now()
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{name}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	der, e := x509.CreateCertificate(rand.Reader, tpl, tpl, pub, key)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, e
}

// QUIC uses mutual TLS 1.3. The trust pool contains exactly the certificate
// in the signed peer description. Do not use system roots or accept 0-RTT.
func (ep *Endpoint) QUIC(ctx context.Context, client bool, desc string) (*Stream, error) {
	udp, remote, e := ep.Connect(ctx, client, desc)
	if e != nil {
		return nil, e
	}
	cert, name := ep.cert, ep.opts.DNSName
	peer, e := x509.ParseCertificate(remote)
	if e != nil {
		return nil, online.ErrInvalid
	}
	roots := x509.NewCertPool()
	roots.AddCert(peer)
	tc := &tls.Config{MinVersion: tls.VersionTLS13, ServerName: name, RootCAs: roots, ClientCAs: roots, Certificates: []tls.Certificate{cert}, NextProtos: []string{ep.opts.ALPN}, VerifyConnection: func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) != 1 || !bytes.Equal(cs.PeerCertificates[0].Raw, remote) {
			return online.ErrDenied
		}
		return nil
	}}
	tr := &quic.Transport{Conn: udp}
	cfg := &quic.Config{HandshakeIdleTimeout: 5 * time.Second, MaxIdleTimeout: 60 * time.Second, MaxIncomingStreams: 1, MaxIncomingUniStreams: -1, DisablePathMTUDiscovery: true, InitialPacketSize: 1200}
	var conn *quic.Conn
	var listener *quic.Listener
	var stream *quic.Stream
	cleanup := sync.OnceFunc(func() {
		if conn != nil {
			conn.CloseWithError(0, "")
		}
		if listener != nil {
			listener.Close()
		}
		udp.Close()
		tr.Close()
	})
	if client {
		conn, e = tr.Dial(ctx, udp.peer, tc, cfg)
		if e == nil {
			stream, e = conn.OpenStreamSync(ctx)
		}
	} else {
		tc.ClientAuth = tls.RequireAndVerifyClientCert
		listener, e = tr.Listen(tc, cfg)
		if e == nil {
			conn, e = listener.Accept(ctx)
		}
		if e == nil {
			stream, e = conn.AcceptStream(ctx)
		}
	}
	if e != nil || stream == nil {
		cleanup()
		var timeout net.Error
		if errors.Is(e, context.DeadlineExceeded) || errors.As(e, &timeout) && timeout.Timeout() {
			return nil, errors.Join(ErrPath, e)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Includes TLS alerts and certificate failures. Never downgrade after these.
		return nil, errors.Join(online.ErrDenied, e)
	}
	return &Stream{stream, udp, cleanup, conn}, nil
}

type Stream struct {
	*quic.Stream
	udp     Packet
	stop    func()
	session *quic.Conn
}

func (c *Stream) LocalAddr() net.Addr  { return c.udp.LocalAddr() }
func (c *Stream) RemoteAddr() net.Addr { return c.udp.peer }
func (c *Stream) Close() error         { c.stop(); return nil }

func (c *Stream) PathRTT() time.Duration { return c.session.ConnectionStats().SmoothedRTT }
