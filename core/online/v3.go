package online

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const DefaultHub = "https://mqtt.xmszm.top"
const V3Path = "/one2all/v3"

// Keep the HTTP status, never a response body or invitation, for actionable diagnostics.
type HandshakeError struct {
	Status int
	Err    error
}

func (e *HandshakeError) Error() string {
	return fmt.Sprintf("WebSocket 握手失败（HTTP %d）", e.Status)
}
func (e *HandshakeError) Unwrap() error { return e.Err }

var (
	ErrOpenRoute  = errors.New("信令寻址失败")
	ErrAnswer     = errors.New("未收到电脑协商响应")
	ErrBusy       = errors.New("信令繁忙，请稍后重试")
	ErrPairClosed = errors.New("配对连接已关闭")
	ErrPeerSave   = errors.New("电脑未能保存授权，请查看电脑终端")
	ErrExpired    = errors.New("邀请已过期，请重新生成")
)

const PairLimit = 4096
const V3Limit = 96 << 10

// Pair-specific pseudonyms, not SSH identity keys. A locator alone is never
// sufficient to register, query presence, claim an invitation, or send SDP.
type Route struct {
	Role, Phone, PC, Session, Proof string
	Expires                         int64
}

func (r Route) Locator() string { return r.Phone + ":" + r.PC }
func (r Route) message(challenge string) []byte {
	return frame("public-v3", challenge, r.Role, r.Phone, r.PC, r.Session, fmt.Sprint(r.Expires))
}
func (r Route) Verify(challenge string) bool {
	if !nonceOK(challenge) || r.Phone == r.PC {
		return false
	}
	for _, p := range []string{r.Phone, r.PC} {
		b, e := encoding.DecodeString(p)
		if e != nil || len(b) != ed25519.PublicKeySize || encoding.EncodeToString(b) != p {
			return false
		}
	}
	pub := r.Phone
	switch r.Role {
	case "host", "pair":
		pub = r.PC
	case "invite", "offer", "check":
	default:
		return false
	}
	if (r.Role == "host" && !nonceOK(r.Session)) || (r.Role != "host" && r.Session != "") {
		return false
	}
	if r.Role == "invite" {
		if d := time.Until(time.Unix(r.Expires, 0)); d <= 0 || d > Lifetime+30*time.Second {
			return false
		}
	} else if r.Expires != 0 {
		return false
	}
	k, _ := encoding.DecodeString(pub)
	sig, e := encoding.DecodeString(r.Proof)
	return e == nil && ed25519.Verify(k, r.message(challenge), sig)
}

type StatusV3 struct {
	Status, Session string
	Lease           bool `json:",omitempty"`
}

// A single bounded, opaque pairing or ICE message. The Hub accepts only
// fixed steps/counts/directions and never provides an open stream.
type Envelope struct {
	Step, ID string
	Data     []byte
}

func (e Envelope) Fits(max int) bool { return len(e.Data) >= 28 && len(e.Data) <= max }
func derive(secret []byte, purpose string) []byte {
	k, e := hkdf.Key(sha256.New, secret, nil, "one2all-signal-v3/"+purpose, 32)
	if e != nil {
		panic(e)
	}
	return k
}

// Anchor a v3 registration to a bounded time estimate from its HTTPS
// upgrade. This never sets the system clock or relaxes the signed lifetime.
// Use monotonic elapsed time so a wall-clock correction cannot revive IDs.
type signalClock struct{ start, reference time.Time }

func newSignalClock(start, end time.Time, date string) signalClock {
	ref := end
	rtt := end.Sub(start)
	if server, e := http.ParseTime(date); e == nil && rtt >= 0 && rtt <= 5*time.Second {
		approx := server.Add(rtt/2 + 500*time.Millisecond)
		if delta := approx.Sub(end).Abs(); delta > 2*time.Second && delta <= 2*time.Minute {
			ref = approx
		}
	}
	return signalClock{end, ref.Round(0)}
}
func (c signalClock) now() time.Time { return c.reference.Add(time.Since(c.start)) }

type mailbox struct {
	clock signalClock
	lease bool
	ws    *websocket.Conn
	route Route
	key   ed25519.PrivateKey
	box   cipher.AEAD
	phone bool
	inbox chan Envelope
}

func newMailbox(secret []byte, phase string, phone bool) *mailbox {
	a := ed25519.NewKeyFromSeed(derive(secret, phase+"/phone"))
	b := ed25519.NewKeyFromSeed(derive(secret, phase+"/pc"))
	block, _ := aes.NewCipher(derive(secret, phase+"/seal"))
	box, _ := cipher.NewGCMWithRandomNonce(block)
	r := Route{Phone: encoding.EncodeToString(a.Public().(ed25519.PublicKey)), PC: encoding.EncodeToString(b.Public().(ed25519.PublicKey))}
	if !phone {
		a = b
	}
	return &mailbox{key: a, route: r, box: box, phone: phone}
}
func (m *mailbox) aad(step, id string, fromPhone bool) []byte {
	return frame("envelope-v3", m.route.Locator(), step, id, fmt.Sprint(fromPhone))
}
func (m *mailbox) seal(step, id string, v any) (Envelope, error) {
	data, err := json.Marshal(v)
	if err != nil || len(data)+m.box.Overhead() > SignalLimit {
		return Envelope{}, ErrInvalid
	}
	return Envelope{step, id, m.box.Seal(nil, nil, data, m.aad(step, id, m.phone))}, nil
}
func (m *mailbox) unseal(e Envelope, v any) error {
	data, err := m.box.Open(nil, nil, e.Data, m.aad(e.Step, e.ID, !m.phone))
	if err != nil || json.Unmarshal(data, v) != nil {
		return ErrInvalid
	}
	return nil
}
func (m *mailbox) close() { m.ws.CloseNow() }
func (m *mailbox) send(ctx context.Context, v pairingPacket) error {
	e, err := m.seal(v.Step, "", v)
	if err != nil || !e.Fits(PairLimit) {
		return ErrInvalid
	}
	out, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	return wsjson.Write(out, m.ws, e)
}

// Keep processing WebSocket Ping frames during human confirmation. The
// finite state machine accepts at most three messages in either direction.
func (m *mailbox) readPair(ctx context.Context) {
	m.inbox = make(chan Envelope, 3)
	go func() {
		defer close(m.inbox)
		for range 3 {
			var e Envelope
			if wsjson.Read(ctx, m.ws, &e) != nil || !e.Fits(PairLimit) || e.ID != "" {
				return
			}
			m.inbox <- e
		}
	}()
}
func (m *mailbox) next(ctx context.Context, v *pairingPacket) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case e, ok := <-m.inbox:
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !ok {
			return ErrPairClosed
		}
		if m.unseal(e, v) != nil || e.Step != v.Step {
			return ErrInvalid
		}
		switch v.Step {
		case "failed":
			return ErrPeerSave
		case "denied":
			return ErrDenied
		}
		return nil
	}
}
func (c Client) openV3(ctx context.Context, m *mailbox, role string) (string, error) {
	addr, err := URL(c.Hub)
	if err != nil || addr != c.Hub {
		return "", ErrInvalid
	}
	// A sleeping free host can take about a minute to start. Allow cold starts for
	// background host registration and explicit checks, not in-flight offers.
	timeout := 10 * time.Second
	if role == "invite" || role == "check" || role == "host" {
		timeout = 75 * time.Second
	}
	setup, stop := context.WithTimeout(ctx, timeout)
	defer stop()
	hc := http.Client{}
	if c.HTTP != nil {
		hc = *c.HTTP
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	started := time.Now()
	ws, resp, err := websocket.Dial(setup, "wss"+strings.TrimPrefix(addr, "https")+V3Path, &websocket.DialOptions{HTTPClient: &hc})
	if err != nil {
		if resp != nil {
			return "", &HandshakeError{Status: resp.StatusCode, Err: err}
		}
		return "", fmt.Errorf("无法连接信令服务 %s：%w", addr, err)
	}
	m.ws = ws
	m.clock = newSignalClock(started, time.Now(), resp.Header.Get("Date"))
	ok := false
	defer func() {
		if !ok {
			m.close()
		}
	}()
	ws.SetReadLimit(2048)
	var nonce string
	if err = wsjson.Read(setup, ws, &nonce); err != nil {
		return "", err
	}
	if !nonceOK(nonce) {
		return "", ErrInvalid
	}
	m.route.Role = role
	m.route.Proof = encoding.EncodeToString(ed25519.Sign(m.key, m.route.message(nonce)))
	if err = wsjson.Write(setup, ws, m.route); err != nil {
		return "", err
	}
	var reply StatusV3
	if err = wsjson.Read(setup, ws, &reply); err != nil {
		return "", err
	}
	switch reply.Status {
	case "offline":
		return "", ErrOffline
	case "invalid":
		return "", ErrInvalid
	case "busy":
		return "", ErrBusy
	case "ok":
	default:
		return "", ErrDenied
	}
	m.lease = role == "host" && reply.Lease
	if role == "offer" && !nonceOK(reply.Session) {
		return "", ErrInvalid
	}
	if role == "invite" || role == "pair" {
		ws.SetReadLimit(8192)
		m.readPair(ctx)
	} else {
		ws.SetReadLimit(V3Limit)
	}
	ok = true
	return reply.Session, nil
}
func (c Client) CheckV3(ctx context.Context) error {
	m := newMailbox([]byte(Nonce()), "check", true)
	_, err := c.openV3(ctx, m, "check")
	if err == nil {
		m.close()
	}
	return err
}

type Exchanger interface {
	Exchange(context.Context, string, string) (string, error)
}
type Direct struct {
	Client
	Binding Binding
}

// PrepareOffer authenticates the route in parallel with candidate gathering.
// Only the returned function may send an offer; the caller always closes it.
func (d Direct) PrepareOffer(parent context.Context, hostID string) (func(context.Context, string) (string, error), func(), error) {
	b := d.Binding
	g := b.Grant
	if !b.Valid() || d.Key == nil || g.Admin != public(d.Key.PublicKey()) || hostID != g.HostID() {
		return nil, nil, ErrDenied
	}
	m := newMailbox([]byte(b.Secret), "signal", true)
	session, err := d.openV3(parent, m, "offer")
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrOpenRoute, err)
	}
	var used atomic.Bool
	return func(ctx context.Context, sdp string) (string, error) {
		if !used.CompareAndSwap(false, true) || !ValidSDP(sdp) {
			return "", ErrInvalid
		}
		reg := Registration{g, session}
		offer := Signal{ID: Nonce(), Expires: m.clock.now().Add(SignalLifetime).Unix(), SDP: sdp}
		sig, err := sign(d.Key, reg.message(offer, nil))
		offer.Signature = sig
		if err != nil {
			return "", err
		}
		msg, err := m.seal("offer", offer.ID, offer)
		if err != nil {
			return "", err
		}
		if err = wsjson.Write(ctx, m.ws, msg); err != nil {
			return "", err
		}
		var reply Envelope
		var answer Signal
		if err = wsjson.Read(ctx, m.ws, &reply); err != nil {
			return "", fmt.Errorf("%w: %w", ErrAnswer, err)
		}
		if reply.Step != "answer" || reply.ID != offer.ID || m.unseal(reply, &answer) != nil || !reg.validAt(answer, &offer, m.clock.now()) {
			return "", ErrDenied
		}
		return answer.SDP, nil
	}, m.close, nil
}
func (d Direct) Exchange(parent context.Context, hostID, sdp string) (string, error) {
	if !ValidSDP(sdp) {
		return "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, SignalLifetime)
	defer cancel()
	exchange, closeOffer, e := d.PrepareOffer(ctx, hostID)
	if e != nil {
		return "", e
	}
	defer closeOffer()
	return exchange(ctx, sdp)
}
func (d Direct) Register(parent context.Context, answer AnswerFunc) error {
	b := d.Binding
	g := b.Grant
	if !b.Valid() || d.Key == nil || g.Host != public(d.Key.PublicKey()) {
		return ErrDenied
	}
	m := newMailbox([]byte(b.Secret), "signal", false)
	m.route.Session = Nonce()
	if _, err := d.openV3(parent, m, "host"); err != nil {
		return err
	}
	defer m.close()
	reg := Registration{g, m.route.Session}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	// Old hubs support WebSocket control pings only. An upgraded hub also
	// confirms that this socket still owns this exact route and session.
	acks := make(chan string, 1)
	go m.watchRegistration(ctx, acks, 35*time.Second)
	used := map[string]int64{}
	slots := make(chan struct{}, 8)
	for {
		var e Envelope
		var offer Signal
		if err := wsjson.Read(ctx, m.ws, &e); err != nil {
			return err
		}
		if m.lease && e.Step == "registered" && nonceOK(e.ID) && len(e.Data) == 0 {
			select {
			case acks <- e.ID:
			default:
			}
			continue
		}
		if e.Step != "offer" || !nonceOK(e.ID) || m.unseal(e, &offer) != nil || offer.ID != e.ID || !reg.validAt(offer, nil, m.clock.now()) {
			continue
		}
		now := m.clock.now().Unix()
		for id, until := range used {
			if until <= now {
				delete(used, id)
			}
		}
		if _, ok := used[e.ID]; ok || len(used) >= 128 {
			continue
		}
		used[e.ID] = offer.Expires
		select {
		case slots <- struct{}{}:
		default:
			continue
		}
		go func() {
			defer func() { <-slots }()
			remaining := time.Unix(offer.Expires, 0).Sub(m.clock.now())
			setup, stop := context.WithTimeout(ctx, min(remaining, SignalLifetime))
			defer stop()
			answer(setup, offer.SDP, func(sdp string) error {
				if !ValidSDP(sdp) {
					return ErrInvalid
				}
				reply := Signal{ID: offer.ID, Expires: offer.Expires, SDP: sdp}
				sig, err := sign(d.Key, reg.message(reply, &offer))
				if err != nil {
					return err
				}
				reply.Signature = sig
				msg, err := m.seal("answer", reply.ID, reply)
				if err != nil {
					return err
				}
				return wsjson.Write(setup, m.ws, msg)
			})
		}()
	}
}

func (m *mailbox) watchRegistration(ctx context.Context, acks <-chan string, interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		wait, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := m.checkRegistration(wait, acks)
		cancel()
		if err != nil {
			m.close()
			return
		}
	}
}
func (m *mailbox) checkRegistration(ctx context.Context, acks <-chan string) error {
	if !m.lease {
		return m.ws.Ping(ctx)
	}
	id := Nonce()
	if err := wsjson.Write(ctx, m.ws, Envelope{Step: "registration", ID: id}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case got := <-acks:
			if got == id {
				return nil
			}
		}
	}
}
