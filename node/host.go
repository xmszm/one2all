package main

// The supervisor also hosts persistent PTYs. Every worker gets a fresh pair
// of inherited OS pipes, never a listening socket or a reusable IPC credential.
// SSH channel flow control keeps a stalled terminal from blocking other sessions.
import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"one2all/core/version"
)

const hostChannel = "one2all-pty-v1"

type pipeAddr struct{}

func (pipeAddr) Network() string { return "pipe" }
func (pipeAddr) String() string  { return "session-host" }

type pipeConn struct {
	io.ReadCloser
	out  io.WriteCloser
	once sync.Once
}

func (p *pipeConn) Write(b []byte) (int, error) { return p.out.Write(b) }
func (p *pipeConn) Close() error {
	p.once.Do(func() { p.out.Close(); p.ReadCloser.Close() })
	return nil
}
func (*pipeConn) LocalAddr() net.Addr              { return pipeAddr{} }
func (*pipeConn) RemoteAddr() net.Addr             { return pipeAddr{} }
func (*pipeConn) SetDeadline(time.Time) error      { return os.ErrNoDeadline }
func (*pipeConn) SetReadDeadline(time.Time) error  { return os.ErrNoDeadline }
func (*pipeConn) SetWriteDeadline(time.Time) error { return os.ErrNoDeadline }

type hostCall struct {
	Phone, Op, Name string
	Cols, Rows      int
	Env             []string
}

// Only the already-authenticated node maps an external connection to a phone.
// Never accept a phone selector or a host operation from SSH session input.
func (s *server) openHost(q hostCall) (ssh.Channel, <-chan *ssh.Request, error) {
	q.Phone = s.phone
	b, e := json.Marshal(q)
	if e != nil || len(b) > 32<<10 {
		return nil, nil, errors.New("会话参数过长")
	}
	return s.host.OpenChannel(hostChannel, b)
}

func (s *server) listSessions() []SessionInfo {
	if s.host == nil {
		return s.sess.list()
	}
	ch, reqs, e := s.openHost(hostCall{Op: "list"})
	if e != nil {
		return nil
	}
	defer ch.Close()
	go ssh.DiscardRequests(reqs)
	var rows []SessionInfo
	if json.NewDecoder(io.LimitReader(ch, 1<<20)).Decode(&rows) != nil {
		return nil
	}
	return rows
}
func (s *server) killSession(name string) bool {
	if s.host == nil {
		return s.sess.kill(name)
	}
	ch, reqs, e := s.openHost(hostCall{Op: "kill", Name: name})
	if e != nil {
		return false
	}
	defer ch.Close()
	go ssh.DiscardRequests(reqs)
	var ok bool
	return json.NewDecoder(io.LimitReader(ch, 16)).Decode(&ok) == nil && ok
}
func (s *server) hostedAttach(dst ssh.Channel, name string, pt *ptyReq, env []string, winch <-chan winSize) int {
	ch, requests, e := s.openHost(hostCall{Op: "attach", Name: name, Cols: pt.cols, Rows: pt.rows, Env: env})
	if e != nil {
		fmt.Fprintln(dst.Stderr(), "无法连接会话进程")
		return -1
	}
	defer ch.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case w, ok := <-winch:
				if !ok {
					return
				}
				if _, e := ch.SendRequest("size", false, ssh.Marshal(struct{ Cols, Rows uint32 }{uint32(w.cols), uint32(w.rows)})); e != nil {
					return
				}
			}
		}
	}()
	go func() { io.Copy(ch, dst); ch.CloseWrite() }()
	errDone := make(chan struct{})
	go func() { defer close(errDone); io.Copy(dst.Stderr(), ch.Stderr()) }()
	if _, e = io.Copy(dst, ch); e != nil {
		return -1
	}
	<-errDone
	for r := range requests {
		var status struct{ Code uint32 }
		if r.Type == "exit-status" && ssh.Unmarshal(r.Payload, &status) == nil {
			return int(status.Code)
		}
	}
	return -1
}
func (s *server) hostSession(n ssh.NewChannel) {
	var q hostCall
	if n.ChannelType() != hostChannel || len(n.ExtraData()) > 32<<10 || json.Unmarshal(n.ExtraData(), &q) != nil || q.Phone == "" || q.Phone == "pairing-code" || len(q.Name) > 256 || (q.Op != "list" && q.Op != "kill" && q.Op != "attach") {
		n.Reject(ssh.Prohibited, "invalid operation")
		return
	}
	ch, r, e := n.Accept()
	if e != nil {
		return
	}
	defer ch.Close()
	owner := s.forPhone(q.Phone)
	switch q.Op {
	case "list":
		json.NewEncoder(ch).Encode(owner.sess.list())
	case "kill":
		json.NewEncoder(ch).Encode(owner.sess.kill(q.Name))
	case "attach":
		sizes := make(chan winSize, 16)
		go func() {
			defer close(sizes)
			for req := range r {
				var size struct{ Cols, Rows uint32 }
				if req.Type == "size" && ssh.Unmarshal(req.Payload, &size) == nil {
					select {
					case sizes <- winSize{int(size.Cols), int(size.Rows)}:
					default:
					}
				}
			}
		}()
		code := owner.attach(ch, q.Name, &ptyReq{term: "xterm-256color", cols: q.Cols, rows: q.Rows}, q.Env, sizes)
		if code >= 0 {
			ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{uint32(code)}))
		}
	}
}

func connectHost(key ssh.Signer) (ssh.Conn, <-chan *ssh.Request, error) {
	pipe := &pipeConn{ReadCloser: os.Stdin, out: os.Stdout}
	c, chs, reqs, e := ssh.NewClientConn(pipe, "session-host", &ssh.ClientConfig{User: "worker", HostKeyCallback: ssh.FixedHostKey(key.PublicKey()), Auth: []ssh.AuthMethod{ssh.PublicKeys(key)}})
	if e != nil {
		return nil, nil, e
	}
	go func() {
		for ch := range chs {
			ch.Reject(ssh.Prohibited, "unsupported")
		}
	}()
	return c, reqs, nil
}

// Closing the private control channel also ends an orphan worker. Rotation
// is permitted only when no transfer, transient command or update is active.
func (s *server) bindHost(key ssh.Signer, ln net.Listener) error {
	c, reqs, e := connectHost(key)
	if e != nil {
		return e
	}
	s.host = c
	u := s.updater
	u.finish = func(tag string) { _, _, _ = c.SendRequest("upgrade", true, []byte(tag)); ln.Close() }
	go func() {
		defer ln.Close()
		for r := range reqs {
			if r.Type == "retire" && u.busy.TryLock() {
				if u.work.TryLock() {
					r.Reply(true, nil)
					return
				}
				u.busy.Unlock()
			}
			r.Reply(false, nil)
		}
	}()
	ok, _, e := c.SendRequest("ready-v1", true, []byte(version.Tag))
	if e != nil || !ok {
		c.Close()
		return errors.New("会话宿主未确认启动")
	}
	return nil
}
