package bench

import (
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"net"

	kcp "github.com/xtaci/kcp-go/v5"
	"one2all/core/mesh/icepath"
)

func (p path) kcp(udp icepath.Packet, offer, answer string) (net.Conn, error) {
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
	c, e := kcp.NewConn4(binary.BigEndian.Uint32(material[32:]), udp.RemoteAddr(), block, 0, 0, true, udp)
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
