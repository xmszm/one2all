package online

import (
	"context"
	"crypto/hmac"
	"errors"
	"time"

	"github.com/coder/websocket/wsjson"
)

// Invite leaves approval with the administrator. The secret never goes to the Hub.
func (c Client) Invite(ctx context.Context, ready func(string), approve func(context.Context, Grant) bool) (Grant, error) {
	i, err := NewInvitation(c.Hub, c.Key.PublicKey())
	if err != nil {
		return Grant{}, err
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(i.Expires, 0))
	defer cancel()
	ws, err := c.open(ctx, Hello{Role: "invite", Ticket: i.ticket(), Expires: i.Expires})
	if err != nil {
		return Grant{}, err
	}
	defer ws.CloseNow()
	ready(i.Command())
	var p Packet
	if err = wsjson.Read(ctx, ws, &p); err != nil {
		return Grant{}, err
	}
	g := p.Grant
	if g.Admin != i.Admin || g.Hub != i.Hub || !safeName(g.Name) || g.HostID() == "" || !nonceOK(g.Challenge) || !hmac.Equal([]byte(p.Proof), []byte(i.proof(g))) {
		return Grant{}, ErrInvalid
	}
	allowed := approve(ctx, g)
	if ctx.Err() != nil {
		return Grant{}, ctx.Err()
	}
	if !allowed || !i.valid() {
		return Grant{}, ErrDenied
	}
	g.Signature, err = sign(c.Key, g.message())
	if err != nil {
		return Grant{}, err
	}
	if err = wsjson.Write(ctx, ws, Packet{Status: "approved", Grant: g}); err != nil {
		return Grant{}, err
	}
	var ack Packet
	if wsjson.Read(ctx, ws, &ack) != nil || ack.Status != "accepted" {
		return Grant{}, errors.New("电脑没有确认加入，请重新邀请")
	}
	return g, nil
}

func (c Client) Join(ctx context.Context, i Invitation, name string) (Grant, error) {
	if !i.valid() || c.Hub != i.Hub || !safeName(name) {
		return Grant{}, ErrInvalid
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(i.Expires, 0))
	defer cancel()
	g := Grant{Hub: i.Hub, Admin: i.Admin, Host: public(c.Key.PublicKey()), Name: name, Challenge: Nonce()}
	ws, err := c.open(ctx, Hello{Role: "join", Ticket: i.ticket(), Expires: i.Expires, Target: i.AdminID()})
	if err != nil {
		return Grant{}, err
	}
	defer ws.CloseNow()
	if err := wsjson.Write(ctx, ws, Packet{Grant: g, Proof: i.proof(g)}); err != nil {
		return Grant{}, err
	}
	var p Packet
	if wsjson.Read(ctx, ws, &p) != nil || p.Status != "approved" {
		return Grant{}, ErrDenied
	}
	g.Signature = p.Grant.Signature
	if g != p.Grant || !g.Valid() || !i.valid() {
		return Grant{}, ErrDenied
	}
	if err := wsjson.Write(ctx, ws, Packet{Status: "accepted"}); err != nil {
		return Grant{}, err
	}
	return g, nil
}

func (c Client) List(ctx context.Context) ([]Grant, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ws, err := c.open(ctx, Hello{Role: "list"})
	if err != nil {
		return nil, err
	}
	defer ws.CloseNow()
	var p Packet
	if err = wsjson.Read(ctx, ws, &p); err != nil {
		return nil, err
	}
	for _, g := range p.Devices {
		if !g.Valid() || g.Admin != public(c.Key.PublicKey()) || g.Hub != c.Hub {
			return nil, ErrDenied
		}
	}
	return p.Devices, nil
}
