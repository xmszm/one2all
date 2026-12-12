package online

import (
	"context"
	"time"
)

// Provider is the shared signed offer/answer transport. No io.Reader or
// net.Conn is exposed by a signaling provider.
type Provider interface {
	Exchange(context.Context, string, string) (string, error)
	Register(context.Context, Grant, AnswerFunc) error
}

var _ Provider = Client{}
var _ Provider = MQTTLink{}

type MQTTLink struct {
	MQTT
	Binding Binding
}
type wireSignal struct {
	Step, Session string
	Signal        Signal
}

func (l MQTTLink) open(ctx context.Context, phone bool) (*mailbox, error) {
	g := l.Binding.Grant
	expected := g.Host
	if phone {
		expected = g.Admin
	}
	if l.Key == nil || !l.Binding.Valid(l.Broker.Address) || public(l.Key.PublicKey()) != expected {
		return nil, ErrDenied
	}
	m := newMailbox([]byte(l.Binding.Secret), "signal", phone)
	if err := l.Broker.connect(ctx, m); err != nil {
		return nil, err
	}
	return m, nil
}
func (l MQTTLink) Exchange(parent context.Context, hostID, sdp string) (string, error) {
	if !ValidSDP(sdp) || hostID == "" || hostID != l.Binding.Grant.HostID() {
		return "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, SignalLifetime)
	defer cancel()
	m, err := l.open(ctx, true)
	if err != nil {
		return "", err
	}
	defer m.close()
	// A fresh challenge per dial, including after desktop restarts. Never send
	// candidates until the host proves it still holds the paired key.
	g := l.Binding.Grant
	// A publish can succeed while a freshly restarted desktop is still subscribing.
	// Retry only discovery; never replay a signed SDP offer.
	for attempt := 0; attempt < 3; attempt++ {
		id := Nonce()
		err = m.send(ctx, wireSignal{Step: "probe", Signal: Signal{ID: id}})
		if err != nil && err != ErrOffline {
			return "", err
		}
		probe, cancelProbe := context.WithTimeout(ctx, 1200*time.Millisecond)
		var challenge wireSignal
		for {
			challenge = wireSignal{}
			err = m.next(probe, &challenge)
			if err != nil || (challenge.Step == "ready" && challenge.Signal.ID == id) {
				break
			}
		}
		cancelProbe()
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err == context.DeadlineExceeded {
			continue
		}
		if err != nil {
			return "", err
		}
		if !nonceOK(challenge.Session) || !verify(g.Host, challenge.Signal.Signature, frame("mqtt-ready", g.Signature, id, challenge.Session)) {
			return "", ErrDenied
		}
		reg := Registration{g, challenge.Session}
		offer := Signal{ID: id, Expires: time.Now().Add(SignalLifetime).Unix(), SDP: sdp}
		offer.Signature, err = sign(l.Key, reg.message(offer, nil))
		if err != nil {
			return "", err
		}
		if err = m.send(ctx, wireSignal{"offer", reg.Session, offer}); err != nil {
			return "", err
		}
		for {
			var answer wireSignal
			if err = m.next(ctx, &answer); err != nil {
				return "", err
			}
			if answer.Step != "answer" || answer.Signal.ID != id || answer.Session != reg.Session {
				continue
			}
			if !reg.Valid(answer.Signal, &offer) {
				return "", ErrDenied
			}
			return answer.Signal.SDP, nil
		}
	}
	return "", ErrOffline
}
func (l MQTTLink) Register(ctx context.Context, g Grant, answer AnswerFunc) error {
	if g != l.Binding.Grant {
		return ErrDenied
	}
	m, err := l.open(ctx, false)
	if err != nil {
		return err
	}
	defer m.close()
	active, stop := context.WithCancel(ctx)
	defer stop()
	type request struct {
		reg     Registration
		expires time.Time
	}
	pending := map[string]request{}
	slots := make(chan struct{}, 8)
	for {
		var item wireSignal
		if err = m.next(active, &item); err != nil {
			return err
		}
		now := time.Now()
		for id, r := range pending {
			if !r.expires.After(now) {
				delete(pending, id)
			}
		}
		s := item.Signal
		if !nonceOK(s.ID) {
			continue
		}
		switch item.Step {
		case "probe":
			if _, seen := pending[s.ID]; seen || len(pending) >= 32 {
				continue
			}
			reg := Registration{g, Nonce()}
			pending[s.ID] = request{reg, now.Add(SignalLifetime)}
			sig, e := sign(l.Key, frame("mqtt-ready", g.Signature, s.ID, reg.Session))
			if e != nil {
				return e
			}
			setup, cancel := context.WithTimeout(active, SignalLifetime)
			e = m.send(setup, wireSignal{"ready", reg.Session, Signal{ID: s.ID, Signature: sig}})
			cancel()
			if e != nil && e != ErrOffline {
				return e
			}
		case "offer":
			r, ok := pending[s.ID]
			if !ok || item.Session != r.reg.Session || !r.reg.Valid(s, nil) {
				continue
			}
			delete(pending, s.ID)
			select {
			case slots <- struct{}{}:
			default:
				continue
			}
			go func() {
				defer func() { <-slots }()
				setup, cancel := context.WithDeadline(active, time.Unix(s.Expires, 0))
				defer cancel()
				answer(setup, s.SDP, func(sdp string) error {
					if !ValidSDP(sdp) {
						return ErrInvalid
					}
					a := Signal{ID: s.ID, Expires: s.Expires, SDP: sdp}
					sig, e := sign(l.Key, r.reg.message(a, &s))
					if e != nil {
						return e
					}
					a.Signature = sig
					return m.send(setup, wireSignal{"answer", r.reg.Session, a})
				})
			}()
		}
	}
}
