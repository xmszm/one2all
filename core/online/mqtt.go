package online

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/eclipse/paho.golang/packets"
	"github.com/eclipse/paho.golang/paho"
	"golang.org/x/crypto/ssh"
)

// Broker credentials belong to one endpoint only. They never enter invitations,
// grants, application logs or MQTT payloads. Use a private TLS deployment.
type Broker struct {
	Address, User, Password string
	roots                   *x509.CertPool // for isolated TLS tests
}

var brokerName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,250}[a-z0-9])?$`)

func BrokerAddress(s string) (string, error) {
	s = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "mqtts://")
	if !strings.Contains(s, ":") {
		s += ":8883"
	}
	h, p, e := net.SplitHostPort(s)
	n, err := strconv.ParseUint(p, 10, 16)
	if e != nil || err != nil || n == 0 || !brokerName.MatchString(h) || strings.Contains(h, "..") || net.JoinHostPort(h, p) != s {
		return "", errors.New("请填写 MQTT TLS 域名和端口，例如 example.emqxsl.cn:8883")
	}
	return net.JoinHostPort(h, strconv.Itoa(int(n))), nil
}
func (b Broker) Valid() bool {
	addr, e := BrokerAddress(b.Address)
	return e == nil && addr == b.Address && len(b.User) > 0 && len(b.Password) > 0 && len(b.User) <= 256 && len(b.Password) <= 1024 && !strings.ContainsAny(b.User+b.Password, "\x00\r\n")
}

type MQTT struct {
	Broker Broker
	Key    ssh.Signer
}
type mailbox struct {
	conn     net.Conn
	client   *paho.Client
	incoming chan []byte
	sub, pub string
	aead     cipher.AEAD
}

func derive(secret []byte, purpose string) []byte {
	k, e := hkdf.Key(sha256.New, secret, nil, "one2all-mqtt-v1/"+purpose, 32)
	if e != nil {
		panic(e)
	}
	return k
}
func newMailbox(secret []byte, phase string, phone bool) *mailbox {
	topic := "one2all/v1/" + phase + "/" + encoding.EncodeToString(derive(secret, phase+"/topic")[:18])
	block, _ := aes.NewCipher(derive(secret, phase+"/data"))
	box, _ := cipher.NewGCMWithRandomNonce(block)
	m := &mailbox{sub: topic + "/phone", pub: topic + "/pc", aead: box, incoming: make(chan []byte, 16)}
	if !phone {
		m.sub, m.pub = m.pub, m.sub
	}
	return m
}
func (b Broker) connect(parent context.Context, m *mailbox) error {
	if !b.Valid() {
		return errors.New("请输入 MQTT 客户端用户名和密码，并检查地址")
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	d := tls.Dialer{Config: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: b.roots}}
	raw, e := d.DialContext(ctx, "tcp", b.Address)
	if e != nil {
		return fmt.Errorf("MQTT TLS 连接失败：%w", e)
	}
	m.conn = raw
	deadline, _ := ctx.Deadline()
	raw.SetDeadline(deadline)
	stop := context.AfterFunc(parent, func() { raw.Close() })
	defer stop()
	id := "o2a-" + Nonce()[:18]
	limit := uint32(SignalLimit + 1024)
	m.client = paho.NewClient(paho.ClientConfig{Conn: packets.NewThreadSafeConn(raw), ClientID: id, PacketTimeout: 6 * time.Second, OnPublishReceived: []func(paho.PublishReceived) (bool, error){m.receive}})
	ack, e := m.client.Connect(ctx, &paho.Connect{ClientID: id, CleanStart: true, KeepAlive: 45, UsernameFlag: true, PasswordFlag: true, Username: b.User, Password: []byte(b.Password), Properties: &paho.ConnectProperties{MaximumPacketSize: &limit}})
	if e != nil || ack == nil || ack.ReasonCode != 0 {
		raw.Close()
		return errors.New("MQTT 登录失败，请检查客户端账号、密码和 TLS 端口")
	}
	sub, e := m.client.Subscribe(ctx, &paho.Subscribe{Subscriptions: []paho.SubscribeOptions{{Topic: m.sub, QoS: 1, RetainHandling: 2, RetainAsPublished: true}}})
	if e != nil || sub == nil || len(sub.Reasons) != 1 || sub.Reasons[0] != 1 {
		raw.Close()
		return errors.New("无法订阅信令，请检查 one2all/v1/# 的 QoS 1 权限")
	}
	raw.SetDeadline(time.Time{})
	return nil
}
func (m *mailbox) receive(r paho.PublishReceived) (bool, error) {
	p := r.Packet
	if p.Topic == m.sub && !p.Retain && len(p.Payload) <= SignalLimit {
		data, e := m.aead.Open(nil, nil, p.Payload, []byte(m.sub))
		if e == nil {
			select {
			case m.incoming <- data:
			default:
			}
		}
	}
	return true, nil
}
func (m *mailbox) send(ctx context.Context, v any) error {
	data, e := json.Marshal(v)
	if e != nil || len(data)+m.aead.Overhead() > SignalLimit {
		return ErrInvalid
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	ttl := uint32(15)
	body := m.aead.Seal(nil, nil, data, []byte(m.pub))
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { m.conn.Close() })
	defer stop()
	resp, e := m.client.Publish(ctx, &paho.Publish{Topic: m.pub, QoS: 1, Payload: body, Properties: &paho.PublishProperties{MessageExpiry: &ttl}})
	if e != nil || resp == nil || resp.ReasonCode >= 128 {
		return errors.New("MQTT 发送失败，请检查发布权限和连接")
	}
	if resp.ReasonCode == 16 {
		return ErrOffline
	}
	return nil
}
func (m *mailbox) next(ctx context.Context, v any) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-m.client.Done():
		return errors.New("MQTT 连接已断开")
	case data := <-m.incoming:
		if json.Unmarshal(data, v) != nil {
			return ErrInvalid
		}
		return ctx.Err()
	}
}
func (m *mailbox) close() { m.conn.Close() }

// CheckPhone verifies TLS, authentication and the phone's QoS 1 subscription.
// It cannot certify a desktop's ACL or NAT reachability. Never publish a probe
// to an existing invitation or create a retained session for a settings test.
func (b Broker) CheckPhone(ctx context.Context) error {
	m := newMailbox([]byte(Nonce()), "pair", true)
	if err := b.connect(ctx, m); err != nil {
		return err
	}
	m.close()
	return ctx.Err()
}
