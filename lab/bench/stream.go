package bench

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"math/big"
	"net"
	"sync"
	"time"

	"github.com/pion/ice/v4"
	"github.com/quic-go/quic-go"
	kcp "github.com/xtaci/kcp-go/v5"
	"one2all/core/online"
)

// ICE preserves datagrams. Expose only its selected peer, never arbitrary
// destinations. No extra UDP socket is opened after nomination.
type packet struct {
	*ice.Conn
	peer net.Addr
}

func (p packet) ReadFrom(buf []byte) (int, net.Addr, error) { n, e := p.Read(buf); return n, p.peer, e }
func (p packet) WriteTo(b []byte, addr net.Addr) (int, error) {
	if addr == nil || addr.String() != p.peer.String() {
		return 0, online.ErrDenied
	}
	return p.Write(b)
}

const name = "mesh-lab.invalid"

func identity() (tls.Certificate, error) {
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		return tls.Certificate{}, e
	}
	now := time.Now()
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{name}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	der, e := x509.CreateCertificate(rand.Reader, tpl, tpl, pub, key)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, e
}
func (p path) wrap(ctx context.Context, client bool, udp packet, cert tls.Certificate, remote []byte, offer, answer string) (net.Conn, error) {
	if p.engine == KCP {
		// The ephemeral binding never leaves the two participants. Never use an
		// unauthenticated KCP stream or reuse a conversation key across dials.
		salt := sha256.Sum256([]byte(offer + "\x00" + answer))
		material, e := hkdf.Key(sha256.New, []byte(p.secret), salt[:], "one2all-lab/kcp/v1", 36)
		if e != nil {
			return nil, e
		}
		block, e := kcp.NewAESGCMCrypt(material[:32])
		if e != nil {
			return nil, e
		}
		c, e := kcp.NewConn4(binary.BigEndian.Uint32(material[32:]), udp.peer, block, 0, 0, true, udp)
		if e != nil {
			return nil, e
		}
		c.SetStreamMode(true)
		c.SetWindowSize(128, 128)
		c.SetMtu(1200)
		c.SetNoDelay(1, 10, 2, 0)
		c.SetACKNoDelay(true)
		return c, nil
	}
	peer, e := x509.ParseCertificate(remote)
	if e != nil {
		return nil, online.ErrInvalid
	}
	roots := x509.NewCertPool()
	roots.AddCert(peer)
	tc := &tls.Config{MinVersion: tls.VersionTLS13, ServerName: name, RootCAs: roots, ClientCAs: roots, Certificates: []tls.Certificate{cert}, NextProtos: []string{"one2all-lab/1"}, VerifyConnection: func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) != 1 || !bytes.Equal(cs.PeerCertificates[0].Raw, remote) {
			return online.ErrDenied
		}
		return nil
	}}
	tr := &quic.Transport{Conn: udp}
	cfg := &quic.Config{HandshakeIdleTimeout: 5 * time.Second, MaxIdleTimeout: 30 * time.Second, MaxIncomingStreams: 1, MaxIncomingUniStreams: -1, DisablePathMTUDiscovery: true, InitialPacketSize: 1200}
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
		return nil, errors.Join(errors.New("QUIC setup"), e)
	}
	return &quicStream{stream, udp, cleanup}, nil
}

type quicStream struct {
	*quic.Stream
	udp  packet
	stop func()
}

func (c *quicStream) LocalAddr() net.Addr  { return c.udp.LocalAddr() }
func (c *quicStream) RemoteAddr() net.Addr { return c.udp.peer }
func (c *quicStream) Close() error         { c.stop(); return nil }
