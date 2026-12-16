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
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"app/term"
	"one2all/core/mesh"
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
	P2P     bool   `json:"signalV2,omitempty"`
	V3      bool   `json:"signalV3,omitempty"`
}

func (n node) addr() string {
	if n.Host == "" && n.Hub != "" {
		if !strings.HasPrefix(n.Hub, "https://") {
			return "旧跨网授权 · 需重新邀请"
		}
		return "已配对电脑"
	}
	return net.JoinHostPort(n.Host, strconv.Itoa(n.Port))
}

// 主机指纹是身份；地址仅用于旧记录和配对握手。
func (n node) id() string {
	if n.HostKey != "" {
		return n.HostKey
	}
	if n.Host == "" && n.Hub != "" {
		return "unbound:" + n.Hub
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

func connectionRoute(cl *ssh.Client) string {
	if mesh.IsQUIC(cl.RemoteAddr()) {
		return quicRoute
	}
	if cl.RemoteAddr().Network() == mesh.Network {
		return peerRoute
	}
	return directRoute
}

// dial 连上针。先用公钥登录；带了配对码时公钥不认就用配对码登录，
// 针在这一步记住刚才的公钥，下次不用配对码。返回主机指纹。
func dial(ctx context.Context, n node, code string, signer ssh.Signer) (*ssh.Client, string, error) {
	return dialRoutes(ctx, n, code, signer, func(ctx context.Context) (net.Conn, error) {
		signal, err := n.provider(signer)
		if err != nil {
			return nil, err
		}
		opts := mesh.Options{STUN: mesh.PublicSTUN}
		if direct, ok := signal.(online.Direct); ok {
			return localOrPeer(ctx, direct.Binding, func() (net.Conn, error) { return dialV3(ctx, opts, direct, n.HostKey) })
		}
		return opts.Dial(ctx, func(ctx context.Context, sdp string) (string, error) { return signal.Exchange(ctx, n.HostKey, sdp) })
	})
}

// Establish the authenticated WSS route while ICE collects local candidates.
// A failed gather or cancellation must not leave a pending offer on the Hub.
func dialV3(parent context.Context, opts mesh.Options, d online.Direct, hostID string) (net.Conn, error) {
	return dialPreferred(parent, opts, func(opts mesh.Options) (net.Conn, error) { return dialV3Once(parent, opts, d, hostID) })
}

// Each attempt opens its own signed v3 mailbox. Never reuse an offer, retry an
// identity failure, or reconnect an already-established SSH session here.
func dialPreferred(ctx context.Context, opts mesh.Options, dial func(mesh.Options) (net.Conn, error)) (net.Conn, error) {
	opts.IPv4Only = true
	opts.PreferQUIC = true
	c, e := dial(opts)
	if e == nil || ctx.Err() != nil || !errors.Is(e, mesh.ErrQUICPath) || errors.Is(e, online.ErrInvalid) || errors.Is(e, online.ErrDenied) {
		return c, e
	}
	opts.PreferQUIC = false
	return dial(opts)
}
func dialV3Once(parent context.Context, opts mesh.Options, d online.Direct, hostID string) (net.Conn, error) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type prepared struct {
		exchange mesh.Exchange
		err      error
	}
	ready := make(chan prepared, 1)
	go func() {
		exchange, finish, err := d.PrepareOffer(ctx, hostID)
		if err == nil {
			context.AfterFunc(ctx, finish)
		}
		ready <- prepared{exchange, err}
	}()
	return opts.Dial(parent, func(wait context.Context, sdp string) (string, error) {
		select {
		case <-wait.Done():
			return "", fmt.Errorf("%w: %w", online.ErrOpenRoute, wait.Err())
		case result := <-ready:
			if result.err != nil {
				return "", result.err
			}
			defer cancel() // no signaling socket is needed during ICE checks
			return result.exchange(wait, sdp)
		}
	})
}

// A discovered endpoint is per dial. Never persist it as an independent
// LAN grant; revocation of the v3 binding must also revoke this route.
type pairedLANConn struct {
	net.Conn
	user string
}

func localOrPeer(ctx context.Context, b online.Binding, peer func() (net.Conn, error)) (net.Conn, error) {
	lan, e := b.LAN()
	if e != nil {
		return nil, e
	}
	addr, e := lan.Discover(ctx)
	if e == nil {
		c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp4", addr.String())
		if err == nil {
			local := c.LocalAddr().(*net.TCPAddr).AddrPort()
			local = netip.AddrPortFrom(local.Addr().Unmap(), local.Port())
			return &pairedLANConn{c, lan.User(local, addr)}, nil
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return peer()
}

var errSSHHandshake = errors.New("SSH 握手失败")

func dialRoutes(ctx context.Context, n node, code string, signer ssh.Signer, peer func(context.Context) (net.Conn, error)) (*ssh.Client, string, error) {
	if n.Hub != "" && (n.HostKey == "" || code != "") {
		return nil, "", fatalError{online.ErrDenied}
	}
	var firstKey sync.Once
	var seen string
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
			actual := ssh.FingerprintSHA256(key)
			firstKey.Do(func() { seen = actual })
			expected := n.HostKey
			if expected == "" {
				expected = seen
			}
			if expected != actual {
				return fmt.Errorf("%w（记下的是 %s，现在是 %s），可能连错了机器", errHostMismatch, expected, actual)
			}
			return nil
		},
	}
	lan := func() (*ssh.Client, error) {
		timeout := cfg.Timeout
		if n.Hub != "" {
			timeout = 2 * time.Second
		}
		conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", n.addr())
		if err != nil {
			return nil, err
		}
		return handshake(ctx, conn, n.addr(), cfg, timeout)
	}
	if n.Host != "" {
		cl, err := lan()
		if err == nil {
			return cl, seen, nil
		}
		if n.Hub == "" || authRejected(err) || ctx.Err() != nil {
			return nil, "", authFailure(err, code)
		}
	}
	if n.Hub == "" {
		return nil, "", errors.New("设备没有可用地址")
	}
	// A v1 record is not consent to share ICE addresses with a signaling service.
	if !n.P2P || !strings.HasPrefix(n.Hub, "https://") {
		return nil, "", fatalError{errors.New("请重新邀请这台电脑")}
	}
	direct, err := peer(ctx)
	if err == nil {
		peerCfg := *cfg
		if local, ok := direct.(*pairedLANConn); ok {
			peerCfg.User = local.user
		}
		cl, e := handshake(ctx, direct, n.Hub, &peerCfg, 8*time.Second)
		if e == nil {
			return cl, seen, nil
		}
		if authRejected(e) {
			return nil, "", authFailure(e, "")
		}
		err = fmt.Errorf("%w: %w", errSSHHandshake, e)
	}
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	if errors.Is(err, online.ErrDenied) || errors.Is(err, online.ErrInvalid) {
		return nil, "", fatalError{err}
	}
	// The phone may have returned to Wi-Fi during ICE. Only retry an address
	// already paired locally. Never dial an address advertised by the Hub as TCP.
	if n.Host != "" {
		cl, e := lan()
		if e == nil {
			return cl, seen, nil
		}
		if authRejected(e) {
			return nil, "", authFailure(e, code)
		}
	}
	if errors.Is(err, online.ErrOffline) {
		return nil, "", err
	}
	return nil, "", fmt.Errorf("%w: %w", mesh.ErrUnavailable, err)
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

var errHostMismatch = errors.New("电脑的主机指纹变了")

func authRejected(err error) bool {
	return errors.Is(err, errHostMismatch) || strings.Contains(err.Error(), "unable to authenticate")
}
func authFailure(err error, code string) error {
	if errors.Is(err, errHostMismatch) {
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
func startShell(ctx context.Context, c *ssh.Client, t *term.Terminal, name string, quick bool) (exited <-chan bool, err error) {
	sess, closeSession, err := sessionWithContext(ctx, c)
	if err != nil {
		return nil, err
	}
	cols, rows := t.Size()
	quick = quick && validSession(name) && cols > 0 && rows > 0 && cols <= 4096 && rows <= 4096
	if !quick {
		if err := sess.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{ssh.ECHO: 1}); err != nil {
			closeSession()
			return nil, err
		}
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		closeSession()
		return nil, err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		closeSession()
		return nil, err
	}
	sess.Stderr = t
	if quick {
		// One authenticated request for both terminal sizing and attach.
		err = sess.Start(fmt.Sprintf("one2all attach-window %d %d %s", cols, rows, name))
	} else if name == "main" {
		err = sess.Shell()
	} else if validSession(name) {
		err = sess.Start("one2all attach " + name)
	} else {
		err = errors.New("会话名称无效")
	}
	if err != nil {
		closeSession()
		return nil, err
	}
	t.Attach(stdin, func(cols, rows int) { sess.WindowChange(rows, cols) })
	ch := make(chan bool, 1)
	go func() {
		io.Copy(t, stdout)
		err := sess.Wait()
		var ee *ssh.ExitError
		ch <- err == nil || errors.As(err, &ee)
		closeSession()
	}()
	return ch, nil
}
