package link

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func phoneKey(t *testing.T) ssh.Signer {
	t.Helper()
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

func TestOfferRoundTrip(t *testing.T) {
	k := phoneKey(t).PublicKey()
	addrs := []netip.Addr{netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("::1"), netip.MustParseAddr("10.0.0.5")}
	o, err := NewOffer(k, " 小米\n手机 ", 40123, addrs)
	if err != nil {
		t.Fatal(err)
	}
	cmd := o.Command()
	if len(cmd) > 128 {
		t.Errorf("命令太长（%d）：%s", len(cmd), cmd)
	}
	for _, in := range []string{o.Encode(), cmd, `"` + cmd + `"`, "  " + cmd + "\r\n"} {
		got, err := ParseOffer(in)
		if err != nil {
			t.Fatalf("ParseOffer(%q): %v", in, err)
		}
		if got.Name != "小米手机" || got.Port != 40123 || got.Secret != o.Secret || len(got.Addrs) != 2 ||
			ssh.FingerprintSHA256(got.Key) != ssh.FingerprintSHA256(k) {
			t.Fatalf("解析结果不对：%+v", got)
		}
	}
}

func TestParseOfferRejectsGarbage(t *testing.T) {
	o, err := NewOffer(phoneKey(t).PublicKey(), "p", 1, []netip.Addr{netip.MustParseAddr("10.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{"", "one2all link", Prefix, Prefix + "!!!", o.Encode()[:len(Prefix)+20]} {
		if _, err := ParseOffer(in); err == nil {
			t.Errorf("ParseOffer(%q) 应该失败", in)
		}
	}
}

func TestReplyAndWait(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	key := phoneKey(t)
	o, err := NewOffer(key.PublicKey(), "phone", ln.Addr().(*net.TCPAddr).Port, []netip.Addr{netip.MustParseAddr("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type res struct {
		a    Answer
		from netip.Addr
		err  error
	}
	got := make(chan res, 1)
	go func() {
		a, from, err := Wait(ctx, ln, o, key)
		got <- res{a, from, err}
	}()

	// 密钥不对的回复要被拒绝，手机继续等。
	bad := o
	bad.Secret[0] ^= 1
	if _, err := Reply(bad, Answer{Name: "evil", Port: 22, HostKey: "SHA256:evil"}, 2*time.Second); err == nil {
		t.Fatal("密钥不对的回复不该被接受")
	}
	if _, err := Reply(o, Answer{Name: "pc", Port: 2222, HostKey: "SHA256:x"}, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	r := <-got
	if r.err != nil {
		t.Fatal(r.err)
	}
	if r.a.Name != "pc" || r.a.Port != 2222 || r.a.HostKey != "SHA256:x" || r.from != netip.MustParseAddr("127.0.0.1") {
		t.Fatalf("收到的不对：%+v from %v", r.a, r.from)
	}
}

func TestWaitCancel(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := Wait(ctx, ln, Offer{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("应该是 context.Canceled，实际 %v", err)
	}
}

func TestSignedReceiptBoundToChallenge(t *testing.T) {
	k := phoneKey(t)
	o, err := NewOffer(k.PublicKey(), "phone", 2222, []netip.Addr{netip.MustParseAddr("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	a := Answer{Name: "pc", Port: 2222, HostKey: "SHA256:pc"}
	sig, err := k.Sign(rand.Reader, receipt(o, a))
	if err != nil {
		t.Fatal(err)
	}
	a.Challenge[0]++
	if k.PublicKey().Verify(receipt(o, a), sig) == nil {
		t.Fatal("receipt replayable")
	}
	o.Expires = uint32(time.Now().Unix())
	if _, err := ParseOffer(o.Encode()); err == nil {
		t.Fatal("accepted expired invitation")
	}
}
