package online

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"
)

// The short ticket selects a temporary encrypted mailbox. The long-term
// signaling key comes from fresh X25519 keys, not from clipboard history.
type Ticket struct{ Address, Secret string }

func (t Ticket) Command() string { return "one2all pair " + t.Address + "/" + t.Secret }
func ParseTicket(s string) (Ticket, error) {
	address, secret, ok := strings.Cut(s, "/")
	a, e := BrokerAddress(address)
	b, err := encoding.DecodeString(secret)
	if !ok || e != nil || a != address || err != nil || len(b) != 16 || encoding.EncodeToString(b) != secret {
		return Ticket{}, ErrInvalid
	}
	return Ticket{a, secret}, nil
}

// Binding is stored as a secret, separately from the public device list.
type Binding struct {
	Grant  Grant
	Secret string
}

func (b Binding) Valid(addr string) bool {
	g := b.Grant
	return g.Hub == "mqtts://"+addr && nonceOK(g.Challenge) && safeName(g.Name) && g.HostID() != "" && nonceOK(b.Secret) && verify(g.Admin, g.Signature, g.message())
}

type pairingPacket struct {
	Step, Ephemeral, Nonce, Proof string
	Expires                       int64
	Grant                         Grant
}

func pairContext(t Ticket, req, identity pairingPacket) []byte {
	return frame("mqtt-pair", t.Address, t.Secret, req.Nonce, req.Ephemeral, req.Grant.Host, req.Grant.Name, identity.Nonce, identity.Ephemeral, identity.Grant.Admin, fmt.Sprint(identity.Expires))
}
func makeBinding(t Ticket, key *ecdh.PrivateKey, req, id pairingPacket, remote string) (Binding, error) {
	b, e := encoding.DecodeString(remote)
	if e != nil {
		return Binding{}, ErrInvalid
	}
	pub, e := ecdh.X25519().NewPublicKey(b)
	if e != nil {
		return Binding{}, ErrInvalid
	}
	shared, e := key.ECDH(pub)
	if e != nil {
		return Binding{}, ErrInvalid
	}
	h := sha256.Sum256(pairContext(t, req, id))
	challenge := encoding.EncodeToString(h[:24])
	secret := encoding.EncodeToString(derive(shared, "paired/"+challenge)[:24])
	g := Grant{Hub: "mqtts://" + t.Address, Name: req.Grant.Name, Host: req.Grant.Host, Admin: id.Grant.Admin, Challenge: challenge}
	return Binding{g, secret}, nil
}
func setupKey() (pairingPacket, *ecdh.PrivateKey, error) {
	k, e := ecdh.X25519().GenerateKey(rand.Reader)
	if e != nil {
		return pairingPacket{}, nil, e
	}
	return pairingPacket{Nonce: Nonce(), Ephemeral: encoding.EncodeToString(k.PublicKey().Bytes())}, k, nil
}
func (c MQTT) Invite(parent context.Context, ready func(string), approve func(context.Context, Grant) bool) (Binding, error) {
	var zero Binding
	var random [16]byte
	rand.Read(random[:])
	t := Ticket{c.Broker.Address, encoding.EncodeToString(random[:])}
	m := newMailbox([]byte(t.Secret), "pair", true)
	ctx, cancel := context.WithTimeout(parent, Lifetime)
	defer cancel()
	if err := c.Broker.connect(ctx, m); err != nil {
		return zero, err
	}
	defer m.close()
	id, k, err := setupKey()
	if err != nil {
		return zero, err
	}
	id.Grant.Admin = public(c.Key.PublicKey())
	id.Step = "identity"
	expiry, _ := ctx.Deadline()
	id.Expires = expiry.Unix()
	ready(t.Command())
	var req pairingPacket
	if err = m.next(ctx, &req); err != nil {
		return zero, err
	}
	if req.Step != "request" || req.Grant.HostID() == "" || !safeName(req.Grant.Name) || !nonceOK(req.Nonce) {
		return zero, ErrInvalid
	}
	b, err := makeBinding(t, k, req, id, req.Ephemeral)
	if err != nil {
		return zero, err
	}
	id.Proof, err = sign(c.Key, pairContext(t, req, id))
	if err != nil {
		return zero, err
	}
	if err = m.send(ctx, id); err != nil {
		return zero, err
	}
	var confirm pairingPacket
	if err = m.next(ctx, &confirm); err != nil {
		return zero, err
	}
	if confirm.Step != "confirm" || !verify(b.Grant.Host, confirm.Proof, b.Grant.message()) {
		return zero, ErrDenied
	}
	if !approve(ctx, b.Grant) || ctx.Err() != nil || time.Now().Unix() >= id.Expires {
		_ = m.send(ctx, pairingPacket{Step: "denied"})
		return zero, ErrDenied
	}
	b.Grant.Signature, err = sign(c.Key, b.Grant.message())
	if err != nil {
		return zero, err
	}
	if err = m.send(ctx, pairingPacket{Step: "grant", Grant: b.Grant}); err != nil {
		return zero, err
	}
	var ack pairingPacket
	if err = m.next(ctx, &ack); err != nil {
		return zero, err
	}
	if ack.Step != "accepted" || !verify(b.Grant.Host, ack.Proof, frame("mqtt-accepted", b.Grant.Signature)) {
		return zero, ErrDenied
	}
	return b, nil
}
func (c MQTT) Pair(parent context.Context, t Ticket, name string, confirm func(Grant) bool, save func(Binding) error) (Binding, error) {
	var zero Binding
	if _, err := ParseTicket(t.Address + "/" + t.Secret); err != nil || c.Broker.Address != t.Address || !safeName(name) {
		return zero, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, Lifetime)
	defer cancel()
	m := newMailbox([]byte(t.Secret), "pair", false)
	if err := c.Broker.connect(ctx, m); err != nil {
		return zero, err
	}
	defer m.close()
	req, k, err := setupKey()
	if err != nil {
		return zero, err
	}
	req.Step = "request"
	req.Grant.Host = public(c.Key.PublicKey())
	req.Grant.Name = name
	setup, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	if err = m.send(setup, req); err != nil {
		return zero, err
	}
	var id pairingPacket
	if err = m.next(setup, &id); err != nil {
		return zero, err
	}
	if id.Step != "identity" || !nonceOK(id.Nonce) || id.Expires <= time.Now().Unix() || id.Expires > time.Now().Add(Lifetime+30*time.Second).Unix() || !verify(id.Grant.Admin, id.Proof, pairContext(t, req, id)) {
		return zero, ErrInvalid
	}
	b, err := makeBinding(t, k, req, id, id.Ephemeral)
	if err != nil {
		return zero, err
	}
	ctx, expire := context.WithDeadline(ctx, time.Unix(id.Expires, 0))
	defer expire()
	if !confirm(b.Grant) || ctx.Err() != nil {
		_ = m.send(ctx, pairingPacket{Step: "denied"})
		return zero, ErrDenied
	}
	proof, err := sign(c.Key, b.Grant.message())
	if err != nil {
		return zero, err
	}
	if err = m.send(ctx, pairingPacket{Step: "confirm", Proof: proof}); err != nil {
		return zero, err
	}
	var grant pairingPacket
	if err = m.next(ctx, &grant); err != nil {
		return zero, err
	}
	b.Grant.Signature = grant.Grant.Signature
	if grant.Step != "grant" || grant.Grant != b.Grant || !b.Valid(t.Address) || ctx.Err() != nil {
		return zero, ErrDenied
	}
	proof, err = sign(c.Key, frame("mqtt-accepted", b.Grant.Signature))
	if err != nil {
		return zero, err
	}
	if err = save(b); err != nil {
		_ = m.send(ctx, pairingPacket{Step: "failed"})
		return zero, err
	}
	return b, m.send(ctx, pairingPacket{Step: "accepted", Proof: proof})
}
