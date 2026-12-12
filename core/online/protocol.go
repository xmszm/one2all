// Package online implements the authenticated rendezvous for a single-owner Hub.
// Invitations are short-lived. The Hub holds neither private keys nor SSH credentials.
package online

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/hashicorp/yamux"
	"golang.org/x/crypto/ssh"
)

const Lifetime = 10 * time.Minute
const prefix = "o2n1:"
const Path = "/one2all/v1"

var encoding = base64.RawURLEncoding
var ErrInvalid = errors.New("邀请无效、过期或已使用")
var ErrDenied = errors.New("未获授权，请核对 Hub 地址与管理员指纹")
var ErrOffline = errors.New("电脑未在此 Hub 上线")

func URL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err == nil && u.Port() != "" {
		port, e := strconv.ParseUint(u.Port(), 10, 16)
		if e != nil || port == 0 {
			return "", errors.New("Hub 端口应为 1–65535")
		}
	}
	if err != nil || strings.HasSuffix(u.Host, ":") || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Trim(u.Path, "/") != "" || len(raw) > 300 {
		return "", errors.New("请填写 Hub 的 HTTPS 地址，例如 https://hub.example.com")
	}
	return "https://" + strings.ToLower(u.Host), nil
}
func Nonce() string { var b [24]byte; rand.Read(b[:]); return encoding.EncodeToString(b[:]) }
func nonceOK(s string) bool {
	b, err := encoding.DecodeString(s)
	return err == nil && len(b) == 24 && encoding.EncodeToString(b) == s
}
func public(k ssh.PublicKey) string { return encoding.EncodeToString(k.Marshal()) }
func Public(s string) (ssh.PublicKey, error) {
	b, err := encoding.DecodeString(s)
	if err != nil || len(b) != 51 {
		return nil, ErrInvalid
	}
	key, err := ssh.ParsePublicKey(b)
	if err != nil || key.Type() != ssh.KeyAlgoED25519 || public(key) != s {
		return nil, ErrInvalid
	}
	return key, nil
}
func fp(s string) string {
	key, err := Public(s)
	if err != nil {
		return ""
	}
	return ssh.FingerprintSHA256(key)
}
func frame(fields ...string) []byte {
	b, _ := json.Marshal(append([]string{"one2all-network-v1"}, fields...))
	return b
}
func sign(s ssh.Signer, msg []byte) (string, error) {
	sig, err := s.Sign(rand.Reader, msg)
	if err != nil {
		return "", err
	}
	return encoding.EncodeToString(sig.Blob), nil
}
func verify(pub, sig string, msg []byte) bool {
	k, e := Public(pub)
	if e != nil {
		return false
	}
	b, e := encoding.DecodeString(sig)
	return e == nil && k.Verify(msg, &ssh.Signature{Format: ssh.KeyAlgoED25519, Blob: b}) == nil
}

type Invitation struct {
	Hub, Admin, Secret string
	Expires            int64
}

func NewInvitation(hub string, key ssh.PublicKey) (Invitation, error) {
	addr, err := URL(hub)
	if err != nil {
		return Invitation{}, err
	}
	if key.Type() != ssh.KeyAlgoED25519 {
		return Invitation{}, ErrInvalid
	}
	return Invitation{addr, public(key), Nonce(), time.Now().Add(Lifetime).Unix()}, nil
}
func (i Invitation) Command() string {
	b, _ := json.Marshal(i)
	return "one2all join " + prefix + encoding.EncodeToString(b)
}
func Parse(s string) (Invitation, error) {
	var i Invitation
	if !strings.HasPrefix(s, prefix) || len(s) > 1024 {
		return i, ErrInvalid
	}
	b, e := encoding.DecodeString(s[len(prefix):])
	if e != nil || json.Unmarshal(b, &i) != nil || !i.valid() {
		return Invitation{}, ErrInvalid
	}
	return i, nil
}
func (i Invitation) valid() bool {
	addr, err := URL(i.Hub)
	now := time.Now().Unix()
	return err == nil && addr == i.Hub && nonceOK(i.Secret) && fp(i.Admin) != "" && i.Expires > now && i.Expires <= now+int64(Lifetime.Seconds())+30
}
func (i Invitation) AdminID() string { return fp(i.Admin) }
func (i Invitation) ticket() string {
	h := sha256.Sum256([]byte(i.Secret))
	return encoding.EncodeToString(h[:])
}

// A grant is a public binding, not a bearer credential: either party must also
// prove possession of its private key on every fresh connection.
type Grant struct{ Hub, Admin, Host, Name, Challenge, Signature string }

func (g Grant) HostID() string  { return fp(g.Host) }
func (g Grant) AdminID() string { return fp(g.Admin) }
func (g Grant) message() []byte { return frame("grant", g.Hub, g.Admin, g.Host, g.Name, g.Challenge) }
func (g Grant) Valid() bool {
	addr, err := URL(g.Hub)
	return err == nil && addr == g.Hub && nonceOK(g.Challenge) && g.HostID() != "" && safeName(g.Name) && verify(g.Admin, g.Signature, g.message())
}
func safeName(name string) bool {
	return len(name) > 0 && len(name) <= 128 && strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) < 0
}
func (i Invitation) proof(g Grant) string {
	m := hmac.New(sha256.New, []byte(i.Secret))
	m.Write(g.message())
	return encoding.EncodeToString(m.Sum(nil))
}

type Hello struct {
	Role, Target, Pub, Ticket, Signature string
	Expires                              int64
	Grant                                Grant
}

func (h Hello) ID() string { return fp(h.Pub) }
func (h Hello) message(nonce string) []byte {
	b, _ := json.Marshal(h.Grant)
	return frame("auth", nonce, h.Role, h.Target, h.Pub, h.Ticket, fmt.Sprint(h.Expires), string(b))
}
func (h Hello) Verify(nonce string) bool { return verify(h.Pub, h.Signature, h.message(nonce)) }

type Packet struct {
	Status  string
	Grant   Grant
	Proof   string
	Devices []Grant
}

func MuxConfig() *yamux.Config {
	c := yamux.DefaultConfig()
	c.LogOutput = io.Discard
	c.KeepAliveInterval = 15 * time.Second
	c.ConnectionWriteTimeout = 10 * time.Second
	c.StreamOpenTimeout = 10 * time.Second
	c.StreamCloseTimeout = 10 * time.Second
	return c
}

type Client struct {
	Hub  string
	Key  ssh.Signer
	HTTP *http.Client
}

func (c Client) open(ctx context.Context, h Hello) (*websocket.Conn, error) {
	addr, err := URL(c.Hub)
	if err != nil {
		return nil, err
	}
	setup, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	hc := http.Client{}
	if c.HTTP != nil {
		hc = *c.HTTP
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ws, _, err := websocket.Dial(setup, "wss"+strings.TrimPrefix(addr, "https")+Path, &websocket.DialOptions{HTTPClient: &hc})
	if err != nil {
		return nil, fmt.Errorf("无法连接 Hub：%w", err)
	}
	ws.SetReadLimit(64 << 10)
	var nonce string
	if err = wsjson.Read(setup, ws, &nonce); err != nil {
		ws.CloseNow()
		return nil, err
	}
	if !nonceOK(nonce) {
		ws.CloseNow()
		return nil, ErrDenied
	}
	h.Pub = public(c.Key.PublicKey())
	h.Signature, err = sign(c.Key, h.message(nonce))
	if err != nil {
		ws.CloseNow()
		return nil, err
	}
	var p Packet
	if err = wsjson.Write(setup, ws, h); err == nil {
		err = wsjson.Read(setup, ws, &p)
	}
	if err != nil {
		ws.CloseNow()
		return nil, err
	}
	if p.Status != "ok" {
		ws.CloseNow()
		switch p.Status {
		case "offline":
			return nil, ErrOffline
		case "invalid":
			return nil, ErrInvalid
		}
		return nil, ErrDenied
	}
	return ws, nil
}
