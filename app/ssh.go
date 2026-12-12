package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"app/term"
	"one2all/core/online"

	"github.com/egoist/mygo"
	"golang.org/x/crypto/ssh"
)

// clientKeyName 是手机私钥在系统钥匙串里的名字。
const clientKeyName = "one2all-client-key"

// defaultPort 是针默认监听的端口（one2all node -listen :2222）。
const defaultPort = 2222

// node 是一台配对过的电脑（针）。
type node struct {
	Name     string `json:"name"`
	Pinned   bool   `json:"pinned,omitempty"`
	LastUsed int64  `json:"lastUsed,omitempty"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	// HostKey 是第一次连上时记下的主机指纹，之后不一样就拒绝连接。
	HostKey string `json:"hostKey,omitempty"`
	Hub     string `json:"hub,omitempty"`
}

func (n node) addr() string {
	if n.Host == "" && n.Hub != "" {
		return "在线 · " + strings.TrimPrefix(n.Hub, "https://")
	}
	return net.JoinHostPort(n.Host, strconv.Itoa(n.Port))
}

// 主机指纹是身份；地址仅用于旧记录和配对握手。
func (n node) id() string {
	if n.HostKey != "" {
		return n.HostKey
	}
	return n.addr()
}

// parseTarget 解析表单里的地址和端口：地址里可以直接带 :端口。
func parseTarget(host, port string) (string, int, error) {
	host = strings.TrimSpace(host)
	p := defaultPort
	if h, ps, err := net.SplitHostPort(host); err == nil {
		host = h
		if n, err := strconv.Atoi(ps); err == nil {
			p = n
		}
	}
	if ps := strings.TrimSpace(port); ps != "" {
		n, err := strconv.Atoi(ps)
		if err != nil {
			return "", 0, errors.New("端口要是数字")
		}
		p = n
	}
	if host == "" {
		return "", 0, errors.New("请填电脑的地址")
	}
	if p <= 0 || p > 65535 {
		return "", 0, errors.New("端口要在 1–65535 之间")
	}
	return host, p, nil
}

var keyMu sync.Mutex

// clientSigner 是这台手机的身份：第一次用时生成 ed25519 私钥，存进系统钥匙串
// （iOS Keychain / Android 加密存储），以后一直用它，针就认得这台手机。
func clientSigner() (ssh.Signer, error) {
	keyMu.Lock()
	defer keyMu.Unlock()
	b, err := mygo.Secrets.Get(clientKeyName)
	if err == nil {
		return ssh.ParsePrivateKey(b)
	}
	if !errors.Is(err, mygo.ErrSecretNotFound) {
		return nil, fmt.Errorf("读取手机密钥失败: %w", err)
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	block, err := ssh.MarshalPrivateKey(priv, "one2all phone")
	if err != nil {
		return nil, err
	}
	b = pem.EncodeToMemory(block)
	if err := mygo.Secrets.Set(clientKeyName, b); err != nil {
		return nil, fmt.Errorf("保存手机密钥失败: %w", err)
	}
	return ssh.ParsePrivateKey(b)
}

// 记录实际选中的线路，不从 WebSocket 库实现相关的 RemoteAddr 猜测。
type relayConn struct{ net.Conn }
type relayAddr struct{ net.Addr }

func (relayAddr) Network() string        { return "one2all-relay" }
func (c relayConn) RemoteAddr() net.Addr { return relayAddr{c.Conn.RemoteAddr()} }
func connectionRoute(cl *ssh.Client) string {
	if cl.RemoteAddr().Network() == "one2all-relay" {
		return relayRoute
	}
	return directRoute
}

// dial 连上针。先用公钥登录；带了配对码时公钥不认就用配对码登录，
// 针在这一步记住刚才的公钥，下次不用配对码。返回主机指纹。
func dial(ctx context.Context, n node, code string, signer ssh.Signer) (*ssh.Client, string, error) {
	if n.Hub != "" && (n.HostKey == "" || code != "") {
		return nil, "", fatalError{online.ErrDenied}
	}
	var seen string
	var mismatch bool
	auth := []ssh.AuthMethod{ssh.PublicKeys(signer)}
	if code = strings.TrimSpace(code); code != "" {
		auth = append(auth,
			ssh.Password(code),
			ssh.KeyboardInteractive(func(_, _ string, qs []string, _ []bool) ([]string, error) {
				ans := make([]string, len(qs))
				for i := range ans {
					ans[i] = code
				}
				return ans, nil
			}))
	}
	cfg := &ssh.ClientConfig{
		User: "phone", Auth: auth, Timeout: 10 * time.Second,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			seen = ssh.FingerprintSHA256(key)
			if n.HostKey != "" && n.HostKey != seen {
				mismatch = true
				return fmt.Errorf("电脑的主机指纹变了（记下的是 %s，现在是 %s），可能连错了机器", n.HostKey, seen)
			}
			return nil
		},
	}
	var err error
	if n.Host != "" {
		timeout := cfg.Timeout
		if n.Hub != "" {
			timeout = 2 * time.Second
		}
		var conn net.Conn
		conn, err = (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", n.addr())
		if err == nil {
			var client *ssh.Client
			client, err = handshake(ctx, conn, n.addr(), cfg, timeout)
			if err == nil {
				return client, seen, nil
			}
			if mismatch || strings.Contains(err.Error(), "unable to authenticate") {
				return nil, "", authFailure(err, mismatch, code)
			}
		}
	}
	if n.Hub == "" {
		if err == nil {
			err = errors.New("设备没有可用地址")
		}
		return nil, "", err
	}
	route := online.Client{Hub: n.Hub, Key: signer}
	conn, err := route.Dial(ctx, n.HostKey)
	if err != nil {
		if errors.Is(err, online.ErrDenied) {
			return nil, "", fatalError{err}
		}
		return nil, "", err
	}
	cl, err := handshake(ctx, relayConn{conn}, n.Hub, cfg, cfg.Timeout)
	if err != nil {
		return nil, "", authFailure(err, mismatch, code)
	}
	return cl, seen, nil
}

func handshake(ctx context.Context, conn net.Conn, addr string, cfg *ssh.ClientConfig, timeout time.Duration) (*ssh.Client, error) {
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetDeadline(time.Now().Add(timeout))
	cc, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	return ssh.NewClient(cc, chans, reqs), nil
}
func authFailure(err error, mismatch bool, code string) error {
	if mismatch {
		return fatalError{err}
	}
	if strings.Contains(err.Error(), "unable to authenticate") {
		if code != "" {
			return fatalError{errors.New("配对码不对或已过期")}
		}
		return fatalError{errors.New("电脑拒绝了这部手机，请重新配对")}
	}
	return err
}

// startShell 开一个带终端的会话（默认进入 main，也可以接入指定会话），
// 把它接到 t 上。会话结束时 exited 收到一个值：true 是电脑上的 shell 自己退出了，
// false 是连接断了（这时会话还在电脑上跑，重连就回去）。
func startShell(c *ssh.Client, t *term.Terminal, name string) (exited <-chan bool, err error) {
	sess, err := c.NewSession()
	if err != nil {
		return nil, err
	}
	cols, rows := t.Size()
	if err := sess.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{ssh.ECHO: 1}); err != nil {
		sess.Close()
		return nil, err
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		sess.Close()
		return nil, err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		sess.Close()
		return nil, err
	}
	sess.Stderr = t
	if name == "main" {
		err = sess.Shell()
	} else if validSession(name) {
		err = sess.Start("one2all attach " + name)
	} else {
		err = errors.New("会话名称无效")
	}
	if err != nil {
		sess.Close()
		return nil, err
	}
	t.Attach(stdin, func(cols, rows int) { sess.WindowChange(rows, cols) })
	ch := make(chan bool, 1)
	go func() {
		io.Copy(t, stdout)
		err := sess.Wait()
		var ee *ssh.ExitError
		ch <- err == nil || errors.As(err, &ee)
		sess.Close()
	}()
	return ch, nil
}
