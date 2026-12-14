package online

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"net"
	"strings"
	"time"

	"filippo.io/cpace"
	"github.com/coder/websocket/wsjson"
	"golang.org/x/crypto/ssh"
)

// A routing prefix is public. Never derive routing keys, visible proofs or
// check digits from the private suffix: that would allow offline guessing.
const shortAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
const ShortLifetime = 5 * time.Minute

type ShortCode struct{ Address, Code string }

func (s ShortCode) Token() string {
	if s.Address == DefaultHub {
		return s.Code
	}
	return s.Code + "." + encoding.EncodeToString([]byte(s.Address))
}
func ParseShort(s string) (ShortCode, error) {
	if len(s) > 420 {
		return ShortCode{}, ErrInvalid
	}
	code, suffix, custom := strings.Cut(s, ".")
	if len(code) != 6 {
		return ShortCode{}, ErrInvalid
	}
	for i := range len(code) {
		if code[i] >= 128 {
			return ShortCode{}, ErrInvalid
		}
	}
	code = strings.ToUpper(code)
	for i := range len(code) {
		if !strings.ContainsRune(shortAlphabet, rune(code[i])) {
			return ShortCode{}, ErrInvalid
		}
	}
	addr := DefaultHub
	if custom {
		raw, e := encoding.DecodeString(suffix)
		if e != nil || encoding.EncodeToString(raw) != suffix {
			return ShortCode{}, ErrInvalid
		}
		addr = string(raw)
		u, e := URL(addr)
		if e != nil || u != addr || addr == DefaultHub {
			return ShortCode{}, ErrInvalid
		}
	}
	return ShortCode{addr, code}, nil
}
func freshShort(addr string) ShortCode {
	var buf [6]byte
	rand.Read(buf[:])
	for i, b := range buf {
		buf[i] = shortAlphabet[b&31]
	}
	return ShortCode{addr, string(buf[:])}
}
func (s ShortCode) route(phone bool) *mailbox {
	return newMailbox([]byte(s.Code[:2]), "short-v1/route", phone)
}
func (s ShortCode) info() *cpace.ContextInfo {
	return cpace.NewContextInfo("computer", "phone", frame("short-v1", s.Address, s.Code[:2]))
}

// The outer mailbox only supplies the five bounded v3 envelope slots. The
// PAKE has its own per-attempt keys; authenticate both devices with these
// before granting anything. Only a new invitation permits a second guess.
func shortChannel(key []byte, phone bool) (*mailbox, string) {
	m := newMailbox(key, "short-v1/handshake", phone)
	h := derive(key, "short-v1/challenge")
	return m, encoding.EncodeToString(h[:24])
}
func (m *mailbox) useChannel(inner *mailbox) { m.box = inner.box; m.route = inner.route }
func (m *mailbox) raw(ctx context.Context, step string, data []byte) error {
	out, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return wsjson.Write(out, m.ws, Envelope{Step: step, Data: data})
}
func (m *mailbox) receive(ctx context.Context, step string) (Envelope, error) {
	select {
	case <-ctx.Done():
		return Envelope{}, ctx.Err()
	case e, ok := <-m.inbox:
		if !ok {
			return Envelope{}, ErrPairClosed
		}
		if e.Step != step || e.ID != "" || !e.Fits(PairLimit) {
			return Envelope{}, ErrInvalid
		}
		return e, nil
	}
}
func shortBinding(key []byte, g Grant) Binding {
	return Binding{g, encoding.EncodeToString(derive(key, "short-v1/binding/"+g.Signature)[:24])}
}

type InviteEvents struct {
	Ready     func(ShortCode, time.Time)
	Restoring func(bool)
	Claimed   func()
	Approved  func()
	Wake      <-chan struct{}
}

func transientInvite(err error) bool {
	var hs *HandshakeError
	var ne net.Error
	var cert *tls.CertificateVerificationError
	if errors.As(err, &cert) {
		return false
	}
	if errors.As(err, &hs) {
		return hs.Status == 502 || hs.Status == 503 || hs.Status == 504
	}
	return errors.Is(err, ErrPairClosed) || errors.Is(err, ErrBusy) || errors.As(err, &ne)
}

// Wait for one request. Android may suspend an idle socket while the user
// pastes the command elsewhere. Re-advertise only the SAME unclaimed route,
// never extend its deadline, never replay the PAKE or any authorization step.
func (c Client) waitShort(ctx context.Context, ev InviteEvents) (*mailbox, ShortCode, []byte, error) {
	deadline, _ := ctx.Deadline()
	s := freshShort(c.Hub)
	issued, restoring := false, false
	delay := time.Second
	for attempt := 0; ; attempt++ {
		m := s.route(true)
		m.route.Expires = deadline.Unix()
		_, err := c.openV3(ctx, m, "invite")
		if err == nil {
			if !issued {
				issued = true
				ev.Ready(s, deadline)
			}
			if restoring {
				restoring = false
				ev.Restoring(false)
			}
			msg, e := m.waitRequest(ctx, ev.Wake)
			if e == nil {
				return m, s, msg, nil
			}
			m.close()
			err = e
		}
		if ctx.Err() != nil {
			return nil, s, nil, ctx.Err()
		}
		if !issued {
			if errors.Is(err, ErrBusy) && attempt < 4 {
				s = freshShort(c.Hub)
				continue
			}
			return nil, s, nil, err
		}
		if !transientInvite(err) {
			return nil, s, nil, err
		}
		if !restoring {
			restoring = true
			ev.Restoring(true)
		}
		select {
		case <-ctx.Done():
			return nil, s, nil, ctx.Err()
		case <-ev.Wake:
		case <-time.After(delay):
		}
		delay = min(8*time.Second, delay*2)
	}
}
func (m *mailbox) waitRequest(ctx context.Context, wake <-chan struct{}) ([]byte, error) {
	tick := time.NewTicker(25 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case msg, ok := <-m.inbox:
			if !ok {
				return nil, ErrPairClosed
			}
			if msg.Step != "request" || len(msg.Data) != 48 {
				return nil, ErrInvalid
			}
			return msg.Data, nil
		case <-wake:
		case <-tick.C:
		}
		ping, stop := context.WithTimeout(ctx, 6*time.Second)
		e := m.ws.Ping(ping)
		stop()
		if e != nil {
			m.close()
			msg, err := m.receive(ctx, "request")
			if err != nil {
				return nil, err
			}
			return msg.Data, nil
		}
	}
}
func (c Client) InviteShort(parent context.Context, ev InviteEvents) (Binding, error) {
	if c.Key == nil || c.Key.PublicKey().Type() != ssh.KeyAlgoED25519 || ev.Ready == nil || ev.Restoring == nil || ev.Claimed == nil || ev.Approved == nil {
		return Binding{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, ShortLifetime)
	defer cancel()
	m, code, request, err := c.waitShort(ctx, ev)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return Binding{}, ErrExpired
		}
		return Binding{}, err
	}
	defer m.close()
	ev.Claimed()
	reply, key, err := cpace.Exchange(code.Code[2:], code.info(), request)
	if err != nil {
		return Binding{}, ErrInvalid
	}
	inner, challenge := shortChannel(key, true)
	m.useChannel(inner)
	admin := public(c.Key.PublicKey())
	id := pairingPacket{Step: "identity", Grant: Grant{Admin: admin, Challenge: challenge}}
	id.Proof, err = sign(c.Key, frame("short-v1/identity", challenge, admin))
	if err != nil {
		return Binding{}, err
	}
	identity, err := m.seal("identity", "", id)
	if err != nil {
		return Binding{}, err
	}
	if err = m.raw(ctx, "identity", append(reply, identity.Data...)); err != nil {
		return Binding{}, err
	}
	var req pairingPacket
	if err = m.next(ctx, &req); err != nil {
		return Binding{}, err
	}
	g := req.Grant
	if req.Step != "confirm" || g.Admin != admin || g.Host == admin || g.HostID() == "" || g.Challenge != challenge || g.Hub != "" || g.Signature != "" || !safeName(g.Name) || !verify(g.Host, req.Proof, g.message()) {
		return Binding{}, ErrDenied
	}
	if ctx.Err() != nil {
		return Binding{}, ctx.Err()
	}
	g.Signature, err = sign(c.Key, g.message())
	if err != nil {
		return Binding{}, err
	}
	ev.Approved()
	if err = m.send(ctx, pairingPacket{Step: "grant", Grant: g}); err != nil {
		return Binding{}, err
	}
	var ack pairingPacket
	if err = m.next(ctx, &ack); err != nil {
		return Binding{}, err
	}
	if ack.Step != "accepted" || !verify(g.Host, ack.Proof, frame("short-v1/accepted", g.Signature)) {
		return Binding{}, ErrDenied
	}
	return shortBinding(key, g), nil
}
func (c Client) PairShort(parent context.Context, s ShortCode, name string, confirm func(Grant) bool, save func(Binding) error) (Binding, error) {
	if got, e := ParseShort(s.Token()); e != nil || got != s || c.Hub != s.Address || c.Key == nil || c.Key.PublicKey().Type() != ssh.KeyAlgoED25519 || !safeName(name) {
		return Binding{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, ShortLifetime)
	defer cancel()
	m := s.route(false)
	if _, err := c.openV3(ctx, m, "pair"); err != nil {
		return Binding{}, err
	}
	defer m.close()
	setup, stop := context.WithTimeout(ctx, 25*time.Second)
	defer stop()
	request, state, err := cpace.Start(s.Code[2:], s.info())
	if err != nil {
		return Binding{}, err
	}
	if err = m.raw(setup, "request", request); err != nil {
		return Binding{}, err
	}
	msg, err := m.receive(setup, "identity")
	if err != nil {
		return Binding{}, err
	}
	if len(msg.Data) < 32+28 {
		return Binding{}, ErrInvalid
	}
	key, err := state.Finish(msg.Data[:32])
	if err != nil {
		return Binding{}, ErrInvalid
	}
	inner, challenge := shortChannel(key, false)
	m.useChannel(inner)
	msg.Data = msg.Data[32:]
	var id pairingPacket
	if m.unseal(msg, &id) != nil || id.Step != "identity" || id.Grant.Challenge != challenge || !verify(id.Grant.Admin, id.Proof, frame("short-v1/identity", challenge, id.Grant.Admin)) {
		return Binding{}, ErrDenied
	}
	g := Grant{Admin: id.Grant.Admin, Host: public(c.Key.PublicKey()), Name: name, Challenge: challenge}
	if g.Admin == g.Host || ctx.Err() != nil || !confirm(g) || ctx.Err() != nil {
		_ = m.send(ctx, pairingPacket{Step: "denied"})
		return Binding{}, ErrDenied
	}
	proof, err := sign(c.Key, g.message())
	if err != nil {
		return Binding{}, err
	}
	if err = m.send(ctx, pairingPacket{Step: "confirm", Grant: g, Proof: proof}); err != nil {
		return Binding{}, err
	}
	var grant pairingPacket
	if err = m.next(ctx, &grant); err != nil {
		return Binding{}, err
	}
	g.Signature = grant.Grant.Signature
	b := shortBinding(key, g)
	if grant.Step != "grant" || g != grant.Grant || !b.Valid() || ctx.Err() != nil {
		return Binding{}, ErrDenied
	}
	proof, err = sign(c.Key, frame("short-v1/accepted", g.Signature))
	if err != nil {
		return Binding{}, err
	}
	if err = save(b); err != nil {
		_ = m.send(ctx, pairingPacket{Step: "failed"})
		return Binding{}, err
	}
	return b, m.send(ctx, pairingPacket{Step: "accepted", Proof: proof})
}
