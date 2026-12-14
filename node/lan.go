package main

import (
	"context"
	"log"
	"net"
	"net/netip"
	"time"

	"golang.org/x/crypto/ssh"
	"one2all/core/online"
)

// Every active LAN session established under a v3 grant belongs to exactly
// the same revocable lifetime as the corresponding WebRTC sessions.
type localOwner struct {
	life             context.Context
	lan              *online.LAN
	admin, challenge string
}

func (srv *server) startLocalOwner(life context.Context, b online.Binding) {
	if !srv.discovery {
		return
	}
	lan, err := b.LAN()
	if err != nil {
		return
	}
	owner := &localOwner{life: life, lan: lan, admin: b.Grant.AdminID(), challenge: b.Grant.Challenge}
	srv.local.Store(owner)
	go func() {
		defer srv.local.CompareAndSwap(owner, nil)
		for life.Err() == nil {
			c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: online.LANPort})
			if e == nil {
				log.Print("已启用配对设备的局域网发现（UDP 2222）")
				e = lan.Serve(life, c)
				c.Close()
			}
			if life.Err() != nil {
				return
			}
			log.Printf("局域网发现不可用（%T），仍可尝试跨网直连", e)
			select {
			case <-life.Done():
				return
			case <-time.After(15 * time.Second):
			}
		}
	}()
}
func localEndpoint(addr net.Addr) netip.AddrPort {
	tcp, ok := addr.(*net.TCPAddr)
	if !ok {
		return netip.AddrPort{}
	}
	ap := tcp.AddrPort()
	return netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
}
func (srv *server) authorizeLocal(meta ssh.ConnMetadata, fp string) (*ssh.Permissions, error) {
	o := srv.local.Load()
	if o == nil || o.life.Err() != nil || o.admin != fp || !o.lan.AcceptUser(meta.User(), localEndpoint(meta.RemoteAddr()), localEndpoint(meta.LocalAddr())) {
		return nil, online.ErrDenied
	}
	return &ssh.Permissions{Extensions: map[string]string{"fp": fp, "local-grant": o.challenge}}, nil
}
