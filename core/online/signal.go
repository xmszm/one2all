package online

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"github.com/coder/websocket/wsjson"
)

const SignalLimit = 64 << 10
const SignalLifetime = 15 * time.Second

// Session changes on every desktop registration. The phone also verifies the
// signed grant against the locally pinned host fingerprint before disclosing SDP.
type Registration struct {
	Grant   Grant
	Session string
}
type Signal struct {
	ID        string
	Expires   int64
	SDP       string
	Signature string
}

func ValidNonce(n string) bool { return nonceOK(n) }

// Accept only the application-only UDP descriptions produced by mesh. In
// particular, don't accept a remote TURN candidate even when signed.
func ValidSDP(s string) bool {
	if len(s) > 32<<10 || !strings.HasPrefix(s, "v=0\r\n") || strings.ContainsRune(s, 0) {
		return false
	}
	media, candidates, fingerprints := 0, 0, 0
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "m="):
			if !strings.HasPrefix(line, "m=application ") {
				return false
			}
			media++
		case strings.HasPrefix(line, "a=fingerprint:"):
			if !strings.HasPrefix(line, "a=fingerprint:sha-256 ") {
				return false
			}
			fingerprints++
		case strings.HasPrefix(line, "a=candidate:"):
			f := strings.Fields(line)
			if len(f) < 8 || !strings.EqualFold(f[2], "udp") || f[6] != "typ" || (f[7] != "host" && f[7] != "srflx") {
				return false
			}
			candidates++
		}
	}
	return media == 1 && fingerprints == 1 && candidates > 0 && candidates <= 128
}

func (r Registration) message(s Signal, offer *Signal) []byte {
	role, binding := "offer", ""
	if offer != nil {
		role = "answer"
		binding = fmt.Sprintf("%x", sha256.Sum256([]byte(offer.Signature)))
	}
	return frame("signal", role, r.Grant.Signature, r.Session, s.ID, fmt.Sprint(s.Expires), binding, s.SDP)
}
func (r Registration) Valid(s Signal, offer *Signal) bool {
	return r.validAt(s, offer, time.Now())
}
func (r Registration) validAt(s Signal, offer *Signal, now time.Time) bool {
	key := r.Grant.Admin
	if offer != nil {
		if s.ID != offer.ID || s.Expires != offer.Expires {
			return false
		}
		key = r.Grant.Host
	}
	remaining := time.Unix(s.Expires, 0).Sub(now)
	return nonceOK(r.Session) && nonceOK(s.ID) && remaining > 0 && remaining <= SignalLifetime+5*time.Second && ValidSDP(s.SDP) && verify(key, s.Signature, r.message(s, offer))
}

// Exchange uses a short-lived WebSocket for one offer and exactly one answer.
func (c Client) Exchange(ctx context.Context, hostID, sdp string) (string, error) {
	if hostID == "" || !ValidSDP(sdp) {
		return "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, SignalLifetime)
	defer cancel()
	ws, err := c.open(ctx, Hello{Role: "signal", Target: hostID})
	if err != nil {
		return "", err
	}
	defer ws.CloseNow()
	var r Registration
	if err = wsjson.Read(ctx, ws, &r); err != nil {
		return "", err
	}
	if !nonceOK(r.Session) || !r.Grant.Valid() || r.Grant.Hub != c.Hub || r.Grant.HostID() != hostID || r.Grant.Admin != public(c.Key.PublicKey()) {
		return "", ErrDenied
	}
	offer := Signal{ID: Nonce(), Expires: time.Now().Add(SignalLifetime).Unix(), SDP: sdp}
	offer.Signature, err = sign(c.Key, r.message(offer, nil))
	if err != nil {
		return "", err
	}
	if err = wsjson.Write(ctx, ws, offer); err != nil {
		return "", err
	}
	var answer Signal
	if err = wsjson.Read(ctx, ws, &answer); err != nil {
		return "", err
	}
	if !r.Valid(answer, &offer) {
		return "", ErrDenied
	}
	return answer.SDP, nil
}

// AnswerFunc publishes the local description before waiting for ICE. The
// callback must not block on a live terminal; the caller owns its lifetime.
type AnswerFunc func(context.Context, string, func(string) error) error

func (c Client) Register(parent context.Context, g Grant, answer AnswerFunc) error {
	if !g.Valid() || g.Hub != c.Hub || g.Host != public(c.Key.PublicKey()) {
		return ErrDenied
	}
	r := Registration{Grant: g, Session: Nonce()}
	ws, err := c.open(parent, Hello{Role: "host", Ticket: r.Session, Grant: g})
	if err != nil {
		return err
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	ws.SetReadLimit(SignalLimit)
	slots := make(chan struct{}, 16)
	used := map[string]int64{}
	for {
		var offer Signal
		if err := wsjson.Read(ctx, ws, &offer); err != nil {
			return err
		}
		if !r.Valid(offer, nil) {
			continue
		}
		now := time.Now().Unix()
		for id, expiry := range used {
			if expiry <= now {
				delete(used, id)
			}
		}
		if _, ok := used[offer.ID]; ok || len(used) >= 128 {
			continue
		}
		used[offer.ID] = offer.Expires
		select {
		case slots <- struct{}{}:
		default:
			continue
		}
		go func() {
			defer func() { <-slots }()
			setup, stop := context.WithDeadline(ctx, time.Unix(offer.Expires, 0))
			defer stop()
			answer(setup, offer.SDP, func(sdp string) error {
				if !ValidSDP(sdp) {
					return ErrInvalid
				}
				reply := Signal{ID: offer.ID, Expires: offer.Expires, SDP: sdp}
				var err error
				reply.Signature, err = sign(c.Key, r.message(reply, &offer))
				if err != nil {
					return err
				}
				return wsjson.Write(setup, ws, reply)
			})
		}()
	}
}
