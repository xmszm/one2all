package mesh

import (
	"io"
	"net"
	"sync"
	"time"

	"github.com/pion/datachannel"
	"github.com/pion/webrtc/v4"
)

const chunk = 16 << 10
const Network = "one2all-p2p"

type address string

func (address) Network() string  { return Network }
func (a address) String() string { return string(a) }

// One reliable, ordered channel per SSH connection. Reads preserve the rest
// of a message and writes cap the message size even for large SSH packets.
type stream struct {
	dc              datachannel.ReadWriteCloserDeadliner
	pc              *webrtc.PeerConnection
	readMu, writeMu sync.Mutex
	pending         []byte
	buf             [chunk]byte
	closeOnce       sync.Once
	err             error
}

var _ net.Conn = (*stream)(nil)

func (s *stream) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	s.readMu.Lock()
	defer s.readMu.Unlock()
	for len(s.pending) == 0 {
		n, err := s.dc.Read(s.buf[:])
		if err != nil {
			return 0, err
		}
		s.pending = s.buf[:n]
	}
	n := copy(b, s.pending)
	s.pending = s.pending[n:]
	return n, nil
}
func (s *stream) Write(b []byte) (int, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	total := 0
	for len(b) > 0 {
		size := min(chunk, len(b))
		n, err := s.dc.Write(b[:size])
		total += n
		if err != nil {
			return total, err
		}
		if n != size {
			return total, io.ErrShortWrite
		}
		b = b[n:]
	}
	return total, nil
}
func (s *stream) Close() error {
	s.closeOnce.Do(func() { s.SetDeadline(time.Now()); s.err = s.pc.Close() })
	return s.err
}
func (s *stream) SetDeadline(t time.Time) error {
	if err := s.SetReadDeadline(t); err != nil {
		return err
	}
	return s.SetWriteDeadline(t)
}
func (s *stream) SetReadDeadline(t time.Time) error  { return s.dc.SetReadDeadline(t) }
func (s *stream) SetWriteDeadline(t time.Time) error { return s.dc.SetWriteDeadline(t) }
func (s *stream) LocalAddr() net.Addr                { return address("local") }
func (s *stream) RemoteAddr() net.Addr {
	return peerAddress{address("peer"), s.pc.SCTP().Transport().ICETransport()}
}

// Only expose timing for the current path, never candidate addresses or SDP.
type peerAddress struct {
	address
	ice *webrtc.ICETransport
}

func (a peerAddress) PathRTT() time.Duration {
	stats, ok := a.ice.GetSelectedCandidatePairStats()
	if !ok || stats.CurrentRoundTripTime < 0 || stats.ResponsesReceived == 0 {
		return 0
	}
	return max(time.Nanosecond, time.Duration(stats.CurrentRoundTripTime*float64(time.Second)))
}
