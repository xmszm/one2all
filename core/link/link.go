// Package link 实现局域网一次性邀请。手机以邀请密钥验证电脑回复，
// 电脑以手机公钥验证绑定本次邀请、主机指纹和随机挑战的签收回执。
package link

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

// Prefix 是令牌的开头，带协议版本。
const Prefix = "o2a2:"

const (
	Lifetime = 10 * time.Minute
	version  = 2
	maxName  = 48
	maxAddrs = 8
	fixedLen = 1 + ed25519.PublicKeySize + 16 + 4 + 2 + 1
)

var errBadToken = errors.New("令牌不对：请在手机上重新复制整条命令")

// Offer 是手机发出的连接邀请，编码进命令里。
type Offer struct {
	Expires uint32
	Key     ssh.PublicKey // 手机的公钥，只支持 ed25519
	Secret  [16]byte      // 一次性密钥，电脑用它给回复签名
	Port    uint16        // 手机上等电脑连回来的端口
	Addrs   []netip.Addr  // 手机的 IPv4 地址
	Name    string        // 手机的名字，写进 authorized_keys 的备注
}

// NewOffer 做一个邀请，随机生成一次性密钥。
func NewOffer(key ssh.PublicKey, name string, port int, addrs []netip.Addr) (Offer, error) {
	if _, err := rawKey(key); err != nil {
		return Offer{}, err
	}
	if port <= 0 || port > 65535 {
		return Offer{}, fmt.Errorf("端口 %d 不对", port)
	}
	o := Offer{Expires: uint32(time.Now().Add(Lifetime).Unix()), Key: key, Port: uint16(port), Name: clip(name)}
	for _, a := range addrs {
		if a = a.Unmap(); a.Is4() && !slices.Contains(o.Addrs, a) && len(o.Addrs) < maxAddrs {
			o.Addrs = append(o.Addrs, a)
		}
	}
	if len(o.Addrs) == 0 {
		return Offer{}, errors.New("手机没有局域网地址：先连上 Wi-Fi")
	}
	if _, err := rand.Read(o.Secret[:]); err != nil {
		return Offer{}, err
	}
	return o, nil
}

func rawKey(key ssh.PublicKey) (ed25519.PublicKey, error) {
	if ck, ok := key.(ssh.CryptoPublicKey); ok {
		if pk, ok := ck.CryptoPublicKey().(ed25519.PublicKey); ok && len(pk) == ed25519.PublicKeySize {
			return pk, nil
		}
	}
	return nil, errors.New("只支持 ed25519 公钥")
}

// clip 去掉控制字符，截到 maxName 字节以内。
func clip(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	for len(s) > maxName {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return s
}

// Encode 把邀请编成令牌：版本、公钥、密钥、期限、端口、地址、名字，base64url。
func (o Offer) Encode() string {
	pk, _ := rawKey(o.Key)
	b := make([]byte, 0, fixedLen+4*len(o.Addrs)+len(o.Name))
	b = append(b, version)
	b = append(b, pk...)
	b = append(b, o.Secret[:]...)
	b = binary.BigEndian.AppendUint32(b, o.Expires)
	b = binary.BigEndian.AppendUint16(b, o.Port)
	b = append(b, byte(len(o.Addrs)))
	for _, a := range o.Addrs {
		a4 := a.As4()
		b = append(b, a4[:]...)
	}
	b = append(b, o.Name...)
	return Prefix + base64.RawURLEncoding.EncodeToString(b)
}

// Command 是给用户复制到电脑上执行的命令。
func (o Offer) Command() string { return "one2all link " + o.Encode() }

// ParseOffer 解析令牌；整条命令（带引号、换行）粘进来也认。
func ParseOffer(s string) (Offer, error) {
	i := strings.Index(s, Prefix)
	if i < 0 {
		return Offer{}, errBadToken
	}
	s = s[i+len(Prefix):]
	if j := strings.IndexAny(s, " \t\r\n\"'"); j >= 0 {
		s = s[:j]
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) < fixedLen || b[0] != version {
		return Offer{}, errBadToken
	}
	p := 1
	key, err := ssh.NewPublicKey(ed25519.PublicKey(slices.Clone(b[p : p+ed25519.PublicKeySize])))
	if err != nil {
		return Offer{}, errBadToken
	}
	o := Offer{Key: key}
	p += ed25519.PublicKeySize
	copy(o.Secret[:], b[p:p+16])
	p += 16
	o.Expires = binary.BigEndian.Uint32(b[p:])
	p += 4
	if !o.Live() {
		return Offer{}, errBadToken
	}
	o.Port = binary.BigEndian.Uint16(b[p:])
	p += 2
	n := int(b[p])
	p++
	if o.Port == 0 || n == 0 || n > maxAddrs || len(b) < p+4*n {
		return Offer{}, errBadToken
	}
	for range n {
		o.Addrs = append(o.Addrs, netip.AddrFrom4([4]byte(b[p:p+4])))
		p += 4
	}
	name := b[p:]
	if len(name) > maxName || !utf8.Valid(name) {
		return Offer{}, errBadToken
	}
	o.Name = clip(string(name))
	return o, nil
}

// Answer 是电脑连回手机时送的信息，用 Offer 的一次性密钥签名。
type Answer struct {
	Challenge [16]byte `json:"challenge"`
	Name      string   `json:"name"`    // 电脑名
	Port      int      `json:"port"`    // 针的 SSH 端口
	HostKey   string   `json:"hostKey"` // 针的主机指纹，手机记下后每次连接都核对
	MAC       string   `json:"mac,omitempty"`
}

func (a Answer) sum(secret [16]byte) []byte {
	b, _ := json.Marshal([]any{"one2all-link-v2", a.Challenge, a.Name, a.Port, a.HostKey})
	h := hmac.New(sha256.New, secret[:])
	h.Write(b)
	return h.Sum(nil)
}

func (a Answer) valid(secret [16]byte) bool {
	m, err := hex.DecodeString(a.MAC)
	return err == nil && hmac.Equal(m, a.sum(secret))
}

func (o Offer) Live() bool {
	remaining := int64(o.Expires) - time.Now().Unix()
	return remaining > 0 && remaining <= int64(Lifetime/time.Second)+30
}
func receipt(o Offer, a Answer) []byte {
	b, _ := json.Marshal([]any{"one2all-receipt-v2", o.Encode(), a})
	return b
}

// Reply 是电脑这边：同时连手机的每个地址，送上签过名的 Answer。
// 返回第一个收下回复的手机地址。
func Reply(o Offer, a Answer, timeout time.Duration) (string, error) {
	if !o.Live() || len(o.Addrs) == 0 {
		return "", errBadToken
	}
	rand.Read(a.Challenge[:])
	a.MAC = hex.EncodeToString(a.sum(o.Secret))
	msg, err := json.Marshal(a)
	if err != nil {
		return "", err
	}
	msg = append(msg, '\n')
	type result struct {
		addr string
		err  error
	}
	ch := make(chan result, len(o.Addrs))
	for _, ip := range o.Addrs {
		addr := netip.AddrPortFrom(ip, o.Port).String()
		go func() { ch <- result{addr, send(addr, msg, timeout, o, a)} }()
	}
	var errs []error
	for range o.Addrs {
		r := <-ch
		if r.err == nil {
			return r.addr, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", r.addr, r.err))
	}
	return "", errors.Join(errs...)
}

func send(addr string, msg []byte, timeout time.Duration, o Offer, a Answer) error {
	c, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(timeout))
	if _, err := c.Write(msg); err != nil {
		return err
	}
	line, err := bufio.NewReader(io.LimitReader(c, 128)).ReadString('\n')
	if err != nil {
		return fmt.Errorf("手机没回应: %w", err)
	}
	sig, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(line))
	if err != nil || !o.Live() || o.Key.Verify(receipt(o, a), &ssh.Signature{Format: ssh.KeyAlgoED25519, Blob: sig}) != nil {
		return errors.New("手机拒绝了：命令可能已过期，请在手机上重新复制")
	}
	return nil
}

// Wait 只在主循环签收第一个有效回复。并发或取消的连接拿不到回执。
func Wait(ctx context.Context, ln net.Listener, o Offer, key ssh.Signer) (Answer, netip.Addr, error) {
	defer ln.Close()
	if ctx.Err() != nil {
		return Answer{}, netip.Addr{}, ctx.Err()
	}
	if !o.Live() || key == nil || !slices.Equal(o.Key.Marshal(), key.PublicKey().Marshal()) {
		return Answer{}, netip.Addr{}, errBadToken
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(int64(o.Expires), 0))
	defer cancel()
	type hit struct {
		a Answer
		c net.Conn
	}
	hits := make(chan hit)
	failed := make(chan error, 1)
	slots := make(chan struct{}, 12)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				failed <- err
				return
			}
			select {
			case slots <- struct{}{}:
			default:
				c.Close()
				continue
			}
			go func() {
				defer func() { <-slots }()
				a, ok := check(c, o.Secret)
				if !ok {
					c.Close()
					return
				}
				select {
				case hits <- hit{a, c}:
				case <-ctx.Done():
					c.Close()
				}
			}()
		}
	}()
	select {
	case h := <-hits:
		defer h.c.Close()
		if ctx.Err() != nil {
			return Answer{}, netip.Addr{}, ctx.Err()
		}
		sig, err := key.Sign(rand.Reader, receipt(o, h.a))
		if err != nil {
			return Answer{}, netip.Addr{}, err
		}
		if _, err = io.WriteString(h.c, base64.RawStdEncoding.EncodeToString(sig.Blob)+"\n"); err != nil {
			return Answer{}, netip.Addr{}, err
		}
		return h.a, h.c.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap(), nil
	case err := <-failed:
		return Answer{}, netip.Addr{}, err
	case <-ctx.Done():
		return Answer{}, netip.Addr{}, ctx.Err()
	}
}

func check(c net.Conn, secret [16]byte) (Answer, bool) {
	c.SetDeadline(time.Now().Add(5 * time.Second))
	line, err := bufio.NewReader(io.LimitReader(c, 4096)).ReadBytes('\n')
	if err != nil {
		return Answer{}, false
	}
	var a Answer
	if json.Unmarshal(line, &a) != nil || a.Port <= 0 || a.Port > 65535 || !a.valid(secret) {
		io.WriteString(c, "bad\n")
		return Answer{}, false
	}
	return a, true
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10") // Tailscale 等虚拟局域网

// LANAddrs 是本机的局域网 IPv4 地址，默认路由的那个排第一。
// Android 上列网卡可能被系统拦住，所以先用「拨一个 UDP」问出默认路由的
// 本机地址（UDP 拨号不发包）。
func LANAddrs() []netip.Addr {
	var out []netip.Addr
	add := func(a netip.Addr) {
		a = a.Unmap()
		if a.Is4() && (a.IsPrivate() || cgnat.Contains(a)) && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		if ua, ok := c.LocalAddr().(*net.UDPAddr); ok {
			add(ua.AddrPort().Addr())
		}
		c.Close()
	}
	if as, err := net.InterfaceAddrs(); err == nil {
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok {
				if ip, ok := netip.AddrFromSlice(n.IP); ok {
					add(ip)
				}
			}
		}
	}
	return out
}
