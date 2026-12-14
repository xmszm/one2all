package main

import (
	"context"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// The transport is shared, never a terminal channel. Only share pinned dials
// with the same phone identity and route policy. Never pool bootstrap codes.
type poolKey struct {
	phone, host, address, hub string
	p2p, v3                   bool
}
type sharedConn struct {
	ready  chan struct{}
	probe  chan struct{}
	cancel context.CancelFunc
	refs   int
	client *ssh.Client
	fp     string
	err    error
}
type clientPool struct {
	mu      sync.Mutex
	entries map[poolKey]*sharedConn
	connect func(context.Context, node, string, ssh.Signer) (*ssh.Client, string, error)
}

const dialLimit = 42 * time.Second

var connections = clientPool{connect: dial}

func (p *clientPool) acquire(ctx context.Context, n node, code string, key ssh.Signer) (*ssh.Client, string, func(), error) {
	if ctx.Err() != nil {
		return nil, "", nil, ctx.Err()
	}
	if code != "" || n.HostKey == "" {
		c, fp, e := p.connect(ctx, n, code, key)
		if e != nil {
			return nil, "", nil, e
		}
		done := make(chan struct{})
		go keepalive(c, done, nil)
		return c, fp, func() { close(done); c.Close() }, nil
	}
	k := poolKey{ssh.FingerprintSHA256(key.PublicKey()), n.HostKey, n.addr(), n.Hub, n.P2P, n.V3}
	p.mu.Lock()
	if p.entries == nil {
		p.entries = make(map[poolKey]*sharedConn)
	}
	s := p.entries[k]
	if s == nil {
		life, cancel := context.WithCancel(context.Background())
		s = &sharedConn{ready: make(chan struct{}), cancel: cancel, probe: make(chan struct{}, 1)}
		p.entries[k] = s
		go p.open(life, k, s, n, key)
	}
	s.refs++
	p.mu.Unlock()
	release := sync.OnceFunc(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		s.refs--
		if s.refs == 0 {
			if p.entries[k] == s {
				delete(p.entries, k)
			}
			s.cancel()
		}
	})
	select {
	case <-ctx.Done():
		release()
		return nil, "", nil, ctx.Err()
	case <-s.ready:
	}
	if s.err != nil {
		release()
		return nil, "", nil, s.err
	}
	return s.client, s.fp, release, nil
}
func (p *clientPool) open(life context.Context, k poolKey, s *sharedConn, n node, key ssh.Signer) {
	defer func() {
		p.mu.Lock()
		if p.entries[k] == s {
			delete(p.entries, k)
		}
		p.mu.Unlock()
		s.cancel()
	}()
	ctx, cancel := context.WithTimeout(life, dialLimit)
	s.client, s.fp, s.err = p.connect(ctx, n, "", key)
	cancel()
	close(s.ready)
	if s.err != nil {
		return
	}
	stop := context.AfterFunc(life, func() { s.client.Close() })
	defer stop()
	go keepalive(s.client, life.Done(), s.probe)
	s.client.Wait()
}
func sessionWithContext(ctx context.Context, c *ssh.Client) (*ssh.Session, func(), error) {
	// NewSession has no context API. Do not close a sibling's connection
	// when this request is canceled during channel open.
	type opened struct {
		s   *ssh.Session
		err error
	}
	ready := make(chan opened)
	go func() {
		s, e := c.NewSession()
		select {
		case ready <- opened{s, e}:
		case <-ctx.Done():
			if s != nil {
				s.Close()
			}
		}
	}()
	var sess *ssh.Session
	select {
	case o := <-ready:
		if o.err != nil {
			return nil, nil, o.err
		}
		sess = o.s
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	done := sync.OnceFunc(func() { sess.Close() })
	stop := context.AfterFunc(ctx, done)
	return sess, func() { stop(); done() }, nil
}

func (p *clientPool) probeAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.entries {
		select {
		case s.probe <- struct{}{}:
		default:
		}
	}
}
