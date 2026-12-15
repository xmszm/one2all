package bench

import (
	"math/rand/v2"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
)

// Impair loopback UDP below ICE so the same rules cover handshakes, transport
// ACKs, and retransmissions for every engine. Never modify the OS network.
type Profile struct {
	RTT  time.Duration
	Loss float64
	Seed uint64
}
type counters struct{ sent, dropped, bytes atomic.Int64 }
type link struct {
	transport.Net
	Profile
	*counters
}

func (l link) ListenUDP(network string, addr *net.UDPAddr) (transport.UDPConn, error) {
	c, e := l.Net.ListenUDP(network, addr)
	if e != nil {
		return nil, e
	}
	u := &linkSocket{UDPConn: c, link: l, queue: make(chan datagram, 1024), stop: make(chan struct{}), rng: rand.New(rand.NewPCG(l.Seed, 17))}
	if l.RTT > 0 {
		go u.deliver()
	}
	return u, nil
}

type datagram struct {
	at      time.Time
	payload []byte
	to      net.Addr
}
type linkSocket struct {
	transport.UDPConn
	link  link
	mu    sync.Mutex
	queue chan datagram
	stop  chan struct{}
	once  sync.Once
	rng   *rand.Rand
}

func (u *linkSocket) WriteTo(b []byte, to net.Addr) (int, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	l := u.link
	l.sent.Add(1)
	l.bytes.Add(int64(len(b)))
	if l.Loss > 0 && u.rng.Float64() < l.Loss {
		l.dropped.Add(1)
		return len(b), nil
	}
	if l.RTT == 0 {
		return u.UDPConn.WriteTo(b, to)
	}
	select {
	case <-u.stop:
		return 0, net.ErrClosed
	case u.queue <- datagram{time.Now().Add(l.RTT / 2), append([]byte(nil), b...), to}:
	default:
		l.dropped.Add(1)
	}
	return len(b), nil
}
func (u *linkSocket) deliver() {
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		select {
		case <-u.stop:
			return
		case p := <-u.queue:
			if left := time.Until(p.at); left > 0 {
				timer.Reset(left)
				select {
				case <-u.stop:
					return
				case <-timer.C:
				}
			}
			if _, e := u.UDPConn.WriteTo(p.payload, p.to); e != nil {
				return
			}
		}
	}
}
func (u *linkSocket) Close() error { u.once.Do(func() { close(u.stop) }); return u.UDPConn.Close() }
func fixture(profile Profile, counts *counters) (transport.Net, error) {
	n, e := stdnet.NewNet()
	if e != nil {
		return nil, e
	}
	return link{n, profile, counts}, nil
}
