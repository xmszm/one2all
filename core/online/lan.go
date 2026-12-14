package online

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"time"
)

// LAN is ephemeral: it is derived from a verified device binding, not from
// the short code. Nothing is added to the independent LAN authorized_keys.
const LANPort = 2222
const LANUserPrefix = "one2all-local-"
const querySize = 8 + 16 + sha256.Size
const discoveryWindow = 600 * time.Millisecond

// Separate keys keep discovery packets from being used for SSH admission.
type LAN struct{ discovery, login []byte }

func (b Binding) LAN() (*LAN, error) {
	if !b.Valid() {
		return nil, ErrDenied
	}
	return &LAN{derive([]byte(b.Secret), "lan-v1/discovery"), derive([]byte(b.Secret), "lan-v1/login")}, nil
}
func macLAN(key []byte, domain string, data ...[]byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(domain))
	for _, p := range data {
		h.Write(p)
	}
	return h.Sum(nil)
}
func (l *LAN) query(now time.Time) []byte {
	q := make([]byte, 24, querySize)
	binary.BigEndian.PutUint64(q, uint64(now.Unix()))
	rand.Read(q[8:])
	return append(q, macLAN(l.discovery, "query", q)...)
}
func (l *LAN) validQuery(q []byte, now time.Time) bool {
	if len(q) != querySize {
		return false
	}
	ts := int64(binary.BigEndian.Uint64(q))
	return ts >= now.Unix()-120 && ts <= now.Unix()+120 && hmac.Equal(q[24:], macLAN(l.discovery, "query", q[:24]))
}
func (l *LAN) reply(q []byte, src netip.AddrPort) []byte {
	return macLAN(l.discovery, "answer", q, []byte(src.String()))
}

// Bind the SSH username to the actual TCP endpoints. It is sent only after
// host key verification and never substitutes for the owner's SSH signature.
func (l *LAN) User(phone, desktop netip.AddrPort) string {
	return LANUserPrefix + encoding.EncodeToString(macLAN(l.login, "ssh", []byte(phone.String()+"/"+desktop.String())))
}
func (l *LAN) AcceptUser(user string, phone, desktop netip.AddrPort) bool {
	return private4(phone.Addr()) && private4(desktop.Addr()) && hmac.Equal([]byte(user), []byte(l.User(phone, desktop)))
}
func private4(ip netip.Addr) bool { return ip.Is4() && ip.IsPrivate() }

// Use the OS-selected return route. Only respond to a directly attached
// private IPv4 network, never to arbitrary routed Internet addresses.
func localFor(dst netip.AddrPort) (netip.Addr, bool) {
	if !private4(dst.Addr()) {
		return netip.Addr{}, false
	}
	conn, e := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(dst))
	if e != nil {
		return netip.Addr{}, false
	}
	ip := conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
	conn.Close()
	if !private4(ip) {
		return netip.Addr{}, false
	}
	addrs, e := net.InterfaceAddrs()
	if e != nil {
		return netip.Addr{}, false
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(net.IP(ip.AsSlice())) && n.Contains(net.IP(dst.Addr().AsSlice())) {
			return ip, true
		}
	}
	return netip.Addr{}, false
}

// Serve processes only fixed-sized, authenticated challenges. The response
// is smaller than the request and contains no name, address or stable ID.
func (l *LAN) Serve(ctx context.Context, conn *net.UDPConn) error {
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	port := conn.LocalAddr().(*net.UDPAddr).AddrPort().Port()
	var buf [65535]byte
	seen := map[[16]byte]time.Time{}
	for ctx.Err() == nil {
		n, from, err := conn.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			return err
		}
		now := time.Now()
		q := buf[:n]
		if !private4(from.Addr()) || !l.validQuery(q, now) {
			continue
		}
		nonce := [16]byte(q[8:24])
		if _, ok := seen[nonce]; ok {
			continue
		}
		for k, when := range seen {
			if now.Sub(when) > 5*time.Minute {
				delete(seen, k)
			}
		}
		if len(seen) >= 512 {
			continue
		}
		seen[nonce] = now
		ip, ok := localFor(from)
		if !ok || ctx.Err() != nil {
			continue
		}
		_, _ = conn.WriteToUDPAddrPort(l.reply(q, netip.AddrPortFrom(ip, port)), from)
	}
	return ctx.Err()
}

// Discover never trusts a supplied TCP destination: the signed UDP source
// must match the observed sender and the fixed discovery port. No IP sweep.
func (l *LAN) Discover(ctx context.Context) (netip.AddrPort, error) {
	return l.discover(ctx, netip.AddrPortFrom(netip.MustParseAddr("255.255.255.255"), LANPort))
}
func (l *LAN) discover(parent context.Context, to netip.AddrPort) (netip.AddrPort, error) {
	var zero netip.AddrPort
	if parent.Err() != nil {
		return zero, parent.Err()
	}
	c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero})
	if e != nil {
		return zero, e
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(parent, discoveryWindow)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	var buf [65535]byte
	for range 2 {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		q := l.query(time.Now())
		if _, e = c.WriteToUDPAddrPort(q, to); e != nil {
			return zero, e
		}
		c.SetReadDeadline(time.Now().Add(discoveryWindow / 2))
		for {
			n, src, e := c.ReadFromUDPAddrPort(buf[:])
			if e != nil {
				if ctx.Err() != nil {
					return zero, ctx.Err()
				}
				if ne, ok := e.(net.Error); ok && ne.Timeout() {
					break
				}
				return zero, e
			}
			if src.Port() == to.Port() && private4(src.Addr()) && hmac.Equal(buf[:n], l.reply(q, src)) {
				return src, nil
			}
		}
	}
	return zero, errors.New("局域网没有收到已配对电脑的响应")
}
