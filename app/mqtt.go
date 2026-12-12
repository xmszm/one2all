package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/preferences"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
	"one2all/core/online"
)

func mqttKey(kind, id string) string {
	return fmt.Sprintf("mqtt-%s-%x", kind, sha256.Sum256([]byte(id)))
}
func mqttRecord(host string) string        { return mqttKey("peer", host) }
func mqttAccount(addr, user string) string { return mqttKey("account", addr+"\x00"+user) }
func mqttConfig(addr, user, pwd string) (online.Broker, error) {
	var b online.Broker
	addr, err := online.BrokerAddress(addr)
	if err != nil {
		return b, err
	}
	user = strings.TrimSpace(user)
	if pwd == "" && user != "" {
		if raw, e := mygo.Secrets.Get(mqttAccount(addr, user)); e == nil {
			pwd = string(raw)
		}
	}
	b = online.Broker{Address: addr, User: user, Password: pwd}
	if !b.Valid() {
		return b, errors.New("请输入手机专用的 MQTT 用户名和密码")
	}
	return b, nil
}

type peerRecord struct {
	User    string
	Binding online.Binding
}

func storePeer(b online.Broker, p online.Binding) error {
	if !p.Valid(b.Address) {
		return online.ErrDenied
	}
	data, e := json.Marshal(peerRecord{b.User, p})
	if e != nil {
		return e
	}
	return mygo.Secrets.Set(mqttRecord(p.Grant.HostID()), data)
}
func (n node) unified() bool { return n.P2P && strings.HasPrefix(n.Hub, "mqtts://") }
func (n node) provider(key ssh.Signer) (online.Provider, error) {
	if !n.unified() {
		return online.Client{Hub: n.Hub, Key: key}, nil
	}
	data, e := mygo.Secrets.Get(mqttRecord(n.HostKey))
	var p peerRecord
	if e != nil || json.Unmarshal(data, &p) != nil || p.Binding.Grant.Hub != n.Hub || p.Binding.Grant.HostID() != n.HostKey {
		return nil, online.ErrDenied
	}
	b, e := mqttConfig(n.Hub, p.User, "")
	if e != nil {
		return nil, online.ErrDenied
	}
	return online.MQTTLink{MQTT: online.MQTT{Key: key, Broker: b}, Binding: p.Binding}, nil
}

type brokerForm struct {
	address, user, password *ui.Signal[string]
}

func newBrokerForm() brokerForm {
	return brokerForm{ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")}
}
func (f brokerForm) load() {
	var saved [2]string
	if preferences.Get("mqttProfile", &saved) {
		f.address.Set(saved[0])
		f.user.Set(saved[1])
	}
}
func (f brokerForm) fields() {
	ui.Text("MQTT 长期授权").Style(sectionTitle)
	ui.Text("填写自己的 EMQX 或 HiveMQ 客户端账号。电脑使用另一个账号，双方通过加密信令协商直连，不中继。使用 Cloudflare STUN。").Style(secondary)
	ui.TextInput(f.address).Keyboard(ui.KeyboardURL).Capitalize(ui.CapitalizeNone).Autocorrect(false).Placeholder("部署域名，默认端口 8883").Label("MQTT 地址").Style(s.Width(s.Fill), s.Height(48))
	ui.TextInput(f.user).Capitalize(ui.CapitalizeNone).Autocorrect(false).Placeholder("手机 MQTT 用户名").Label("手机 MQTT 用户名").Style(s.Width(s.Fill), s.Height(48))
	ui.TextInput(f.password).Password(true).Capitalize(ui.CapitalizeNone).Autocorrect(false).Placeholder("密码，已保存可留空").Label("手机 MQTT 密码").Style(s.Width(s.Fill), s.Height(48))
	ui.Text("连接成功后密码存入系统密钥库，不会复制到邀请命令。电脑同意后节点可在后台运行。").Style(secondary)
}
func forgetMQTT(id string) { _ = mygo.Secrets.Delete(mqttRecord(id)) }
