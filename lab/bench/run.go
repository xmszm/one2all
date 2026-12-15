package bench

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"time"

	"golang.org/x/crypto/ssh"
	"one2all/core/online"
)

const echoName = "one2all-lab-echo-v1"
const payload = 256 << 10
const sampleSize = 16
const MaxSamples = 200

type Result struct {
	Engine                                Engine
	Setup, Ready, Median, P95, Peak, Bulk time.Duration
	Samples                               int
	Sent, Dropped, WireBytes              int64
	Failure                               string
}

func timing(d time.Duration) string {
	if d <= 0 {
		return "<1ms"
	}
	return d.Round(time.Microsecond).String()
}
func (r Result) String() string {
	if r.Failure != "" {
		return fmt.Sprintf("%s: %s", r.Engine, r.Failure)
	}
	s := fmt.Sprintf("%s connect=%s ssh-ready=%s echo p50=%s p95=%s peak=%s n=%d 256KiB-echo=%s", r.Engine, timing(r.Setup), timing(r.Ready), timing(r.Median), timing(r.P95), timing(r.Peak), r.Samples, timing(r.Bulk))
	if r.Sent != 0 {
		s += fmt.Sprintf(" UDP=%d dropped=%d bytes=%d", r.Sent, r.Dropped, r.WireBytes)
	}
	return s
}
func key() (ssh.Signer, error) {
	_, k, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		return nil, e
	}
	return ssh.NewSignerFromKey(k)
}
func serveEcho(ctx context.Context, c net.Conn, host ssh.Signer, phone ssh.PublicKey) error {
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	c.SetDeadline(time.Now().Add(60 * time.Second))
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, p ssh.PublicKey) (*ssh.Permissions, error) {
		if !bytes.Equal(p.Marshal(), phone.Marshal()) {
			return nil, online.ErrDenied
		}
		return &ssh.Permissions{}, nil
	}}
	cfg.AddHostKey(host)
	sc, channels, reqs, e := ssh.NewServerConn(c, cfg)
	if e != nil {
		return e
	}
	defer sc.Close()
	go ssh.DiscardRequests(reqs)
	n, ok := <-channels
	if !ok {
		return io.EOF
	}
	if n.ChannelType() != echoName || len(n.ExtraData()) != 0 {
		n.Reject(ssh.Prohibited, "echo only")
		return online.ErrDenied
	}
	ch, requests, e := n.Accept()
	if e != nil {
		return e
	}
	defer ch.Close()
	// KCP doesn't have TCP's FIN. Wait for the explicit verification message
	// instead of relying on a remote socket close or the 60 s safety timeout.
	done := make(chan struct{})
	go func() { defer close(done); _, _ = io.Copy(ch, io.LimitReader(ch, payload+sampleSize*(MaxSamples+1)+1)) }()
	select {
	case <-done:
		return io.ErrUnexpectedEOF
	case <-ctx.Done():
		return ctx.Err()
	case req, ok := <-requests:
		if !ok || req.Type != "verified" || !req.WantReply || len(req.Payload) != 0 {
			return online.ErrInvalid
		}
		if err := req.Reply(true, nil); err != nil {
			return err
		}
		select {
		case <-done:
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
		return nil
	}
}
func measure(ctx context.Context, phone ssh.Signer, host ssh.PublicKey, open func() (net.Conn, error), n int, r *Result) error {
	start := time.Now()
	r.Failure = "直连失败"
	c, e := open()
	if e != nil {
		return e
	}
	r.Setup = time.Since(start)
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	c.SetDeadline(start.Add(60 * time.Second))
	r.Failure = "SSH 验证失败"
	client, chs, reqs, e := ssh.NewClientConn(c, "lab", &ssh.ClientConfig{User: "lab", HostKeyCallback: ssh.FixedHostKey(host), Auth: []ssh.AuthMethod{ssh.PublicKeys(phone)}})
	if e != nil {
		return e
	}
	cl := ssh.NewClient(client, chs, reqs)
	defer cl.Close()
	ch, rq, e := cl.OpenChannel(echoName, nil)
	if e != nil {
		return e
	}
	defer ch.Close()
	go ssh.DiscardRequests(rq)
	r.Ready = time.Since(start)
	echo := func(size int) (time.Duration, error) {
		b := make([]byte, size)
		back := make([]byte, size)
		if _, e := rand.Read(b); e != nil {
			return 0, e
		}
		t := time.Now()
		if _, e := ch.Write(b); e != nil {
			return 0, e
		}
		if _, e := io.ReadFull(ch, back); e != nil {
			return 0, e
		}
		d := time.Since(t)
		if !bytes.Equal(b, back) {
			return 0, errors.New("echo mismatch")
		}
		return d, nil
	}
	r.Failure = "交互测试失败"
	if _, e = echo(sampleSize); e != nil {
		return e
	}
	samples := make([]time.Duration, n)
	for i := range samples {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		samples[i], e = echo(sampleSize)
		if e != nil {
			return e
		}
	}
	slices.Sort(samples)
	r.Samples = n
	r.Median = samples[(n-1)/2]
	r.P95 = samples[(95*n+99)/100-1]
	r.Peak = samples[n-1]
	r.Failure = "数据校验失败"
	r.Bulk, e = echo(payload)
	if e != nil {
		return e
	}
	r.Failure = "回执未确认"
	if ok, e := ch.SendRequest("verified", true, nil); e != nil || !ok {
		return errors.New("missing echo receipt")
	}
	r.Failure = ""
	return nil
}

func localTrial(parent context.Context, profile Profile, n int, engine Engine) (Result, error) {
	r := Result{Engine: engine, Failure: "初始化失败"}
	ctx, cancel := context.WithTimeout(parent, 60*time.Second)
	defer cancel()
	phone, e := key()
	if e != nil {
		return r, e
	}
	host, e := key()
	if e != nil {
		return r, e
	}
	counts := new(counters)
	a, e := fixture(profile, counts)
	if e != nil {
		return r, e
	}
	profile.Seed += 0x57b
	b, e := fixture(profile, counts)
	if e != nil {
		return r, e
	}
	client := path{engine, true, a, online.Nonce()}
	server := path{engine, true, b, client.secret}
	exchange := func(setup context.Context, offer string) (string, error) {
		reply := make(chan string, 1)
		failure := make(chan error, 1)
		go func() {
			c, e := server.answer(ctx, offer, func(s string) error { reply <- s; return nil })
			if e != nil {
				failure <- e
				return
			}
			serveEcho(ctx, c, host, phone.PublicKey())
		}()
		select {
		case s := <-reply:
			return s, nil
		case e := <-failure:
			return "", e
		case <-setup.Done():
			return "", setup.Err()
		}
	}
	e = measure(ctx, phone, host.PublicKey(), func() (net.Conn, error) { return client.dial(ctx, exchange) }, n, &r)
	r.Sent = counts.sent.Load()
	r.Dropped = counts.dropped.Load()
	r.WireBytes = counts.bytes.Load()
	return r, e
}
func Local(ctx context.Context, profile Profile, n int, emit func(Result)) error {
	if n < 1 || n > MaxSamples || profile.RTT < 0 || profile.RTT > time.Second || profile.Loss < 0 || profile.Loss > 0.2 {
		return errors.New("invalid profile")
	}
	var all error
	for _, engine := range engines {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r, e := localTrial(ctx, profile, n, engine)
		if e != nil {
			all = errors.Join(all, fmt.Errorf("%s: %w", engine, e))
		}
		emit(r)
	}
	return all
}
