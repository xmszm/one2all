package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"net/netip"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"one2all/core/link"

	"golang.org/x/crypto/ssh"
)

type waited struct {
	a    link.Answer
	from netip.Addr
	err  error
}

// fakePhone 在本机开一个「手机」等电脑连回来。
func fakePhone(t *testing.T, key ssh.Signer) (link.Offer, <-chan waited) {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	o, err := link.NewOffer(key.PublicKey(), "测试手机", ln.Addr().(*net.TCPAddr).Port, []netip.Addr{netip.MustParseAddr("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	got := make(chan waited, 1)
	go func() {
		a, from, err := link.Wait(ctx, ln, o, key)
		got <- waited{a, from, err}
	}()
	return o, got
}

func TestLinkPhone(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONE2ALL_HOME", home)
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	phone, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}

	// 测试里不起后台进程：在本进程里启动针，代替 ensureNode。
	starts := 0
	ensure := func(listen string) func() (int, error) {
		return func() (int, error) {
			if p := listenPort(listen); nodeRunning(p) {
				return p, nil
			}
			srv, ln, err := startNode(nodeOptions{listen: listen})
			if err != nil {
				return 0, err
			}
			starts++
			t.Cleanup(func() { ln.Close() })
			go srv.serve(ln)
			return ln.Addr().(*net.TCPAddr).Port, nil
		}
	}

	// 第一次：针没在运行，启动它并通知手机。
	o, got := fakePhone(t, phone)
	if err := linkPhone(o, ensure("127.0.0.1:0")); err != nil {
		t.Fatal(err)
	}
	r := <-got
	if r.err != nil {
		t.Fatal(r.err)
	}
	if starts != 1 {
		t.Fatalf("针应该启动 1 次，实际 %d 次", starts)
	}
	port := r.a.Port
	hostKey, err := loadHostKey(home)
	if err != nil {
		t.Fatal(err)
	}
	if r.a.HostKey != ssh.FingerprintSHA256(hostKey.PublicKey()) {
		t.Fatalf("手机收到的主机指纹不对：%+v", r.a)
	}

	// 手机用公钥直接登录，不要配对码，并核对主机指纹。
	c, err := ssh.Dial("tcp", net.JoinHostPort(r.from.String(), strconv.Itoa(port)), &ssh.ClientConfig{
		User: "phone", Auth: []ssh.AuthMethod{ssh.PublicKeys(phone)}, Timeout: 5 * time.Second,
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			if ssh.FingerprintSHA256(k) != r.a.HostKey {
				return errors.New("主机指纹不对")
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal("公钥登录失败:", err)
	}
	defer c.Close()
	sess, err := c.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Output("one2all sessions"); err != nil {
		t.Fatal(err)
	}

	// 第二次（同一台手机重新复制命令）：针已经在运行，不再启动，公钥不重复记。
	o2, got2 := fakePhone(t, phone)
	if err := linkPhone(o2, ensure("127.0.0.1:"+strconv.Itoa(port))); err != nil {
		t.Fatal(err)
	}
	if r2 := <-got2; r2.err != nil || r2.a.Port != port {
		t.Fatalf("第二次通知不对：%+v %v", r2.a, r2.err)
	}
	if starts != 1 {
		t.Fatalf("针已经在运行，不该再启动：启动了 %d 次", starts)
	}
	keys, err := readAuthorized(filepath.Join(home, "authorized_keys"))
	if err != nil || len(keys) != 1 {
		t.Fatalf("应该只记了 1 个公钥：%v %v", keys, err)
	}
}

func TestFailedCallbackDoesNotAuthorize(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONE2ALL_HOME", home)
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	o, err := link.NewOffer(key, "phone", ln.Addr().(*net.TCPAddr).Port, []netip.Addr{netip.MustParseAddr("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(time.Second))
		var buf [1024]byte
		c.Read(buf[:])
		c.Write([]byte("ok\n"))
	}()
	if err := linkPhone(o, func() (int, error) { return 2222, nil }); err == nil {
		t.Fatal("accepted unsigned receipt")
	}
	o.Expires = uint32(time.Now().Unix())
	if err := linkPhone(o, func() (int, error) { t.Fatal("expired link started node"); return 0, nil }); err == nil {
		t.Fatal("accepted expired link")
	}
	keys, err := readAuthorized(filepath.Join(home, "authorized_keys"))
	if err != nil || len(keys) > 0 {
		t.Fatal("unexpected authorization", err)
	}
}
func TestOnlineKeyIsolation(t *testing.T) {
	key := func() ssh.Signer {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		k, err := ssh.NewSignerFromKey(priv)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	host, phone := key(), key()
	cfg := onlineSSH(host, ssh.FingerprintSHA256(phone.PublicKey()))
	if cfg.NoClientAuth || cfg.PasswordCallback != nil || cfg.KeyboardInteractiveCallback != nil {
		t.Fatal("online listener must require a public key")
	}
	if _, err := cfg.PublicKeyCallback(nil, host.PublicKey()); err == nil {
		t.Fatal("accepted a different key")
	}
	if _, err := cfg.PublicKeyCallback(nil, phone.PublicKey()); err != nil {
		t.Fatal(err)
	}
}
