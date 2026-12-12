package online

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// The short ticket selects a temporary encrypted mailbox. The long-term
// signaling key comes from fresh X25519 keys, not from clipboard history.
type Ticket struct{ Address, Secret string }

const ticketPrefix = "o2p3:"

func (t Ticket) token() string {
	suffix := ""
	if t.Address != DefaultHub {
		suffix = "." + encoding.EncodeToString([]byte(t.Address))
	}
	return ticketPrefix + t.Secret + suffix
}
func (t Ticket) Command() string { return "one2all pair " + t.token() }
func ParseTicket(s string) (Ticket, error) {
	if !strings.HasPrefix(s, ticketPrefix) || len(s) > 480 {
		return Ticket{}, ErrInvalid
	}
	secret, extra, custom := strings.Cut(strings.TrimPrefix(s, ticketPrefix), ".")
	addr := DefaultHub
	if custom {
		raw, e := encoding.DecodeString(extra)
		if e != nil {
			return Ticket{}, ErrInvalid
		}
		addr = string(raw)
	}
	a, e := URL(addr)
	b, err := encoding.DecodeString(secret)
	t := Ticket{addr, secret}
	if e != nil || a != addr || err != nil || len(b) != 16 || encoding.EncodeToString(b) != secret || t.token() != s {
		return Ticket{}, ErrInvalid
	}
	return t, nil
}

// Binding is stored as a secret, separately from the public device list.
type Binding struct {
	Grant  Grant
	Secret string
}

func (b Binding) Valid() bool {
	g := b.Grant
	return g.Hub == "" && g.Admin != g.Host && nonceOK(g.Challenge) && safeName(g.Name) && g.HostID() != "" && nonceOK(b.Secret) && verify(g.Admin, g.Signature, g.message())
}

type pairingPacket struct {
	Step, Ephemeral, Nonce, Proof string
	Expires                       int64
	Grant                         Grant
}

// The ticket commits to a fresh phone nonce, identity and expiration. A
// leaked historical command alone cannot recreate the original invitation.
func ticketSecret(identity pairingPacket) string {
	sum := sha256.Sum256(frame("v3-ticket", identity.Grant.Admin, identity.Nonce, identity.Ephemeral, fmt.Sprint(identity.Expires)))
	return encoding.EncodeToString(sum[:16])
}
func pairContext(t Ticket, req, identity pairingPacket) []byte {
	return frame("signal-v3-pair", t.Address, t.Secret, req.Nonce, req.Ephemeral, req.Grant.Host, req.Grant.Name, identity.Nonce, identity.Ephemeral, identity.Grant.Admin, fmt.Sprint(identity.Expires))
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
	g := Grant{Name: req.Grant.Name, Host: req.Grant.Host, Admin: id.Grant.Admin, Challenge: challenge}
	return Binding{g, secret}, nil
}
func setupKey() (pairingPacket, *ecdh.PrivateKey, error) {
	k, e := ecdh.X25519().GenerateKey(rand.Reader)
	if e != nil {
		return pairingPacket{}, nil, e
	}
	return pairingPacket{Nonce: Nonce(), Ephemeral: encoding.EncodeToString(k.PublicKey().Bytes())}, k, nil
}
func (c Client) InviteV3(parent context.Context, ready func(string), approve func(context.Context, Grant) bool) (Binding, error) {
	var zero Binding
	if c.Key == nil || c.Key.PublicKey().Type() != ssh.KeyAlgoED25519 {
		return zero, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, Lifetime)
	defer cancel()
	expiry, _ := ctx.Deadline()
	id, k, err := setupKey()
	if err != nil {
		return zero, err
	}
	id.Grant.Admin = public(c.Key.PublicKey())
	id.Step = "identity"
	id.Expires = expiry.Unix()
	t := Ticket{c.Hub, ticketSecret(id)}
	m := newMailbox([]byte(t.Secret), "pair", true)
	m.route.Expires = id.Expires
	if _, err := c.openV3(ctx, m, "invite"); err != nil {
		return zero, err
	}
	defer m.close()
	ready(t.Command())
	var req pairingPacket
	if err = m.next(ctx, &req); err != nil {
		if time.Now().Unix() >= id.Expires {
			return zero, ErrExpired
		}
		return zero, err
	}
	if req.Step != "request" || req.Grant.HostID() == "" || req.Grant.Host == id.Grant.Admin || !safeName(req.Grant.Name) || !nonceOK(req.Nonce) {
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
	allow := approve(ctx, b.Grant)
	if time.Now().Unix() >= id.Expires {
		return zero, ErrExpired
	}
	if !allow || ctx.Err() != nil {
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
	if ack.Step != "accepted" || !verify(b.Grant.Host, ack.Proof, frame("signal-v3-accepted", b.Grant.Signature)) {
		return zero, ErrDenied
	}
	return b, nil
}
func (c Client) Pair(parent context.Context, t Ticket, name string, confirm func(Grant) bool, save func(Binding) error) (Binding, error) {
	var zero Binding
	if c.Key == nil || c.Key.PublicKey().Type() != ssh.KeyAlgoED25519 {
		return zero, ErrInvalid
	}
	if _, err := ParseTicket(t.token()); err != nil || c.Hub != t.Address || !safeName(name) {
		return zero, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, Lifetime)
	defer cancel()
	m := newMailbox([]byte(t.Secret), "pair", false)
	if _, err := c.openV3(ctx, m, "pair"); err != nil {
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
	if id.Step != "identity" || ticketSecret(id) != t.Secret || !nonceOK(id.Nonce) || id.Grant.Admin == req.Grant.Host || id.Expires <= time.Now().Unix() || id.Expires > time.Now().Add(Lifetime+30*time.Second).Unix() || !verify(id.Grant.Admin, id.Proof, pairContext(t, req, id)) {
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
	if grant.Step != "grant" || grant.Grant != b.Grant || !b.Valid() || ctx.Err() != nil {
		return zero, ErrDenied
	}
	proof, err = sign(c.Key, frame("signal-v3-accepted", b.Grant.Signature))
	if err != nil {
		return zero, err
	}
	if err = save(b); err != nil {
		_ = m.send(ctx, pairingPacket{Step: "failed"})
		return zero, err
	}
	return b, m.send(ctx, pairingPacket{Step: "accepted", Proof: proof})
}
