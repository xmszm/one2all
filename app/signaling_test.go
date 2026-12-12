package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"one2all/core/online"
)

func TestSignalDefaultsAreInvitationOnly(t *testing.T) {
	old := node{Name: "原电脑", HostKey: "pin", Hub: "mqtts://first.test:8883", P2P: true, Host: "10.0.0.1", Port: 2222}
	a := newApp([]node{old}, nil)
	n := a.network
	n.saved = "https://old.test"
	n.savedBroker = [2]string{"first.test:8883", "original"}
	tt := ui.NewTester(a.view, 390, 810)
	defer tt.Close()
	tt.Frame()
	a.open(old, "")
	r := a.active.Peek()
	defer r.close()
	m := a.monitors[old.id()]
	for _, d := range []signalDefault{{Custom: true, MQTT: true, Address: "mqtts://Other.test", User: " second "}, {Custom: true, Address: "https://new.test"}, {}} {
		if err := a.saveDefault(d); err != nil {
			t.Fatal(err)
		}
		n.prefill(1)
		n.prefill(2)
		wantHub, wantAddr, wantUser := n.saved, n.savedBroker[0], n.savedBroker[1]
		switch d.mode() {
		case 1:
			wantHub = d.Address
		case 2:
			wantAddr, wantUser = "other.test:8883", "second"
		}
		if n.address.Peek() != wantHub || n.mqtt.address.Peek() != wantAddr || n.mqtt.user.Peek() != wantUser || n.mqtt.password.Peek() != "" {
			t.Fatal("default leaked across providers")
		}
		if r.device != old || m.node() != old || a.nodes.Peek()[0] != old || a.active.Peek() != r || r.closed {
			t.Fatal("existing route or session changed")
		}
	}
	for _, d := range []signalDefault{{Custom: true, MQTT: true, Address: "broker.test"}, {Custom: true, Address: "http://insecure"}, {Custom: true, Address: "https://user:pwd@hub.test"}, {Custom: true, MQTT: true, Address: "wss://wrong", User: "u"}} {
		if a.saveDefault(d) == nil || n.preferred.Peek().Custom {
			t.Fatal("invalid default accepted")
		}
	}
}
func TestSignalSettings(t *testing.T) {
	a, tt := screen(t)
	defer tt.Close()
	n := a.network
	got := make(chan signalDefault, 1)
	n.check = func(_ context.Context, d signalDefault, pwd string) (online.Broker, error) {
		if pwd != "local-secret" {
			return online.Broker{}, errors.New("missing secret")
		}
		got <- d
		return online.Broker{}, nil
	}
	press(t, tt, "设置")
	press(t, tt, "信令服务")
	press(t, tt, "自定义")
	for _, f := range [][2]string{{"自定义 MQTT 地址", "Example.test"}, {"自定义 MQTT 用户名", "phone"}, {"自定义 MQTT 密码", "local-secret"}} {
		press(t, tt, f[0])
		tt.Type(f[1])
		tt.Frame()
	}
	press(t, tt, "测试并保存")
	for limit := time.Now().Add(time.Second); a.router.Path() != "/" && time.Now().Before(limit); {
		tt.Frame()
	}
	tt.Advance(time.Second)
	if a.router.Path() != "/" || !n.preferred.Peek().Custom || n.preferred.Peek().Address != "example.test:8883" {
		t.Fatal(tt.Texts())
	}
	select {
	case d := <-got:
		raw, _ := json.Marshal(d)
		if strings.Contains(string(raw), "local-secret") {
			t.Fatal("secret persisted in preferences")
		}
	default:
		t.Fatal("not tested")
	}
	a.openAdd()
	tt.Advance(time.Second)
	if n.mode.Peek() != 2 || n.mqtt.address.Peek() != "example.test:8883" || !tt.HasText("MQTT 长期授权") {
		t.Fatal(tt.Texts())
	}
	press(t, tt, "取消")
	press(t, tt, "信令服务")
	press(t, tt, "原有设置")
	press(t, tt, "保存设置")
	if n.preferred.Peek().Custom || n.preferred.Peek().Address != "example.test:8883" {
		t.Fatal("restore lost custom preset")
	}
	if len(tt.Untracked())+len(tt.OwnedWrites()) != 0 {
		t.Fatal(tt.Untracked(), tt.OwnedWrites())
	}
}
func TestSignalCancelDoesNotSave(t *testing.T) {
	a, tt := screen(t)
	defer tt.Close()
	stopped := make(chan struct{})
	a.network.check = func(ctx context.Context, _ signalDefault, _ string) (online.Broker, error) {
		<-ctx.Done()
		close(stopped)
		return online.Broker{}, nil
	}
	press(t, tt, "设置")
	press(t, tt, "信令服务")
	press(t, tt, "自定义")
	press(t, tt, "Hub 临时")
	press(t, tt, "自定义 Hub 地址")
	tt.Type("https://demo.test")
	press(t, tt, "测试并保存")
	press(t, tt, "取消测试")
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("check not canceled")
	}
	tt.Advance(time.Second)
	if a.network.preferred.Peek().Custom || a.router.Path() != "/signaling" {
		t.Fatal("late result applied")
	}
}

func TestSignalFailedTestPreservesSelection(t *testing.T) {
	a, tt := screen(t)
	defer tt.Close()
	current := signalDefault{Custom: true, Address: "https://old.test"}
	a.network.preferred.Set(current)
	a.network.check = func(context.Context, signalDefault, string) (online.Broker, error) {
		return online.Broker{}, errors.New("测试未通过")
	}
	press(t, tt, "设置")
	press(t, tt, "信令服务")
	press(t, tt, "测试并保存")
	for limit := time.Now().Add(time.Second); !tt.HasText("测试未通过") && time.Now().Before(limit); {
		tt.Frame()
	}
	if !tt.HasText("测试未通过") || a.network.preferred.Peek() != current || a.router.Path() != "/signaling" {
		t.Fatal(tt.Texts())
	}
}

func TestBrokerPresets(t *testing.T) {
	for _, tc := range []struct{ label, address, user, field string }{
		{"one2all", "mqtt.xmszm.top:8883", "phone", "固定域名密码"},
		{"flespi", "mqtt.flespi.io:8883", "123456", "flespi Token Key"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			a, tt := screen(t)
			defer tt.Close()
			n := a.network
			n.prefill(2)
			if n.mqtt.address.Peek() != fixedBroker || n.mqtt.user.Peek() != fixedUser {
				t.Fatal("missing initial prefill")
			}
			n.savedBroker = [2]string{"kept.test:8883", "keep"}
			n.prefill(2)
			if n.mqtt.address.Peek() != "kept.test:8883" {
				t.Fatal("overwrote saved config")
			}
			n.check = func(ctx context.Context, d signalDefault, pwd string) (online.Broker, error) {
				if pwd != "fixture-only" || d.Address != tc.address || d.User != tc.user || !d.MQTT {
					return online.Broker{}, errors.New("invalid credentials")
				}
				return online.Broker{}, nil
			}
			press(t, tt, "设置")
			press(t, tt, "信令服务")
			press(t, tt, "one2all")
			if tc.label == "flespi" {
				press(t, tt, "固定域名密码")
				tt.Type("do-not-forward")
				press(t, tt, "自定义")
				press(t, tt, "flespi")
				press(t, tt, "flespi Token ID")
				tt.Type(tc.user)
				tt.Frame()
			}
			if !tt.HasText(tc.address) || tt.HasText("自定义 MQTT 地址") {
				t.Fatal(tt.Texts())
			}
			press(t, tt, tc.field)
			tt.Type("fixture-only")
			press(t, tt, "测试并保存")
			for limit := time.Now().Add(time.Second); a.router.Path() != "/" && time.Now().Before(limit); {
				tt.Frame()
			}
			tt.Advance(time.Second)
			if n.preferred.Peek().label() != tc.label || n.preferred.Peek().Address != tc.address {
				t.Fatal(tt.Texts())
			}
			a.openAdd()
			tt.Advance(time.Second)
			if !tt.HasText("更改本次连接") || tt.HasText("手机 MQTT 用户名") || n.mqtt.password.Peek() != "" {
				t.Fatal(tt.Texts())
			}
			press(t, tt, "更改本次连接")
			if !tt.HasText("手机 MQTT 用户名") {
				t.Fatal(tt.Texts())
			}
			if len(tt.Untracked())+len(tt.OwnedWrites()) != 0 {
				t.Fatal(tt.Untracked(), tt.OwnedWrites())
			}
		})
	}
}
func TestRejectTokenInUsername(t *testing.T) {
	if _, e := (signalDefault{Custom: true, MQTT: true, Address: flespiBroker, User: "secret-not-id"}).normalized(); !errors.Is(e, errTokenID) {
		t.Fatal(e)
	}
	if _, e := mqttConfig("MQTTs://MQTT.FLESPI.IO", "secret-not-id", "other"); !errors.Is(e, errTokenID) {
		t.Fatal(e)
	}
}
