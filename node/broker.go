package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/term"
	"one2all/core/mesh"
	"one2all/core/online"
)

// One explicit MQTT owner per computer. Independent from authorized_keys.
const brokerFile = "mqtt-owner.dat"
const sharedBanner = "SSH-2.0-one2all-shared1"

type brokerOwner struct {
	Broker  online.Broker
	Binding online.Binding
}

func (o brokerOwner) valid(key ssh.Signer) bool {
	return o.Broker.Valid() && o.Binding.Valid(o.Broker.Address) && o.Binding.Grant.HostID() == ssh.FingerprintSHA256(key.PublicKey())
}
func (o brokerOwner) save(dir string, key ssh.Signer) error {
	if !o.valid(key) {
		return online.ErrInvalid
	}
	data, e := json.Marshal(o)
	if e != nil {
		return e
	}
	data, e = protectOwner(data, true)
	if e != nil {
		return e
	}
	tmp, e := os.CreateTemp(dir, ".mqtt-owner-*")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(data)
	if ce := tmp.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	// Do not overwrite a simultaneous approval or silently replace another owner.
	return os.Link(tmp.Name(), filepath.Join(dir, brokerFile))
}
func readOwner(raw []byte, key ssh.Signer) (brokerOwner, error) {
	var o brokerOwner
	if len(raw) == 0 || len(raw) > 32<<10 {
		return o, online.ErrInvalid
	}
	data, e := protectOwner(raw, false)
	if e != nil || json.Unmarshal(data, &o) != nil || !o.valid(key) {
		return brokerOwner{}, online.ErrInvalid
	}
	return o, nil
}
func runBroker(args []string) error {
	dir, e := configDir()
	if e != nil {
		return e
	}
	path := filepath.Join(dir, brokerFile)
	if len(args) == 1 && args[0] == "off" {
		if err := os.Remove(path); err != nil {
			return err
		}
		fmt.Println("已撤销 MQTT 授权，节点将在约 2 秒内断开该线路。独立局域网授权不变。")
		return nil
	}
	if len(args) != 1 || args[0] != "status" {
		return errors.New("用法: one2all mqtt status|off")
	}
	raw, e := os.ReadFile(path)
	if errors.Is(e, os.ErrNotExist) {
		fmt.Println("未设置 MQTT 授权")
		return nil
	}
	if e != nil {
		return e
	}
	key, e := loadHostKey(dir)
	if e != nil {
		return e
	}
	o, e := readOwner(raw, key)
	if e != nil {
		return e
	}
	fmt.Printf("已授权手机：%s\n信令：%s（只显示授权配置，不代表在线）\n撤销：one2all mqtt off\n", o.Binding.Grant.AdminID(), o.Broker.Address)
	return nil
}
func runBrokerPair(args []string) error {
	if len(args) != 1 {
		return errors.New("用法: one2all pair <手机邀请>")
	}
	t, e := online.ParseTicket(args[0])
	if e != nil {
		return e
	}
	dir, e := configDir()
	if e != nil {
		return e
	}
	if _, e = os.Stat(filepath.Join(dir, brokerFile)); !errors.Is(e, os.ErrNotExist) {
		return errors.New("请先检查 one2all mqtt status；更换绑定前需在电脑上执行 one2all mqtt off")
	}
	if nodeRunning(2222) && !sharedRunning(2222) {
		return errors.New("旧节点正在运行。请保存终端工作，用原版本停止节点后再配对，不会自动结束会话")
	}
	key, e := loadHostKey(dir)
	if e != nil {
		return e
	}
	name, e := os.Hostname()
	if e != nil {
		return e
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("请在交互终端运行，不接受管道中的账号或授权")
	}
	fmt.Printf("请核对自己的 MQTT TLS 地址：%s\n不要向陌生地址提供凭据。请输入电脑专用 MQTT 用户名（不是云平台登录账号）：", t.Address)
	in := bufio.NewReader(os.Stdin)
	user, e := in.ReadString('\n')
	if e != nil {
		return e
	}
	fmt.Print("电脑 MQTT 密码（隐藏输入）：")
	pwd, e := term.ReadPassword(fd)
	fmt.Println()
	if e != nil {
		return e
	}
	defer clear(pwd)
	b := online.Broker{Address: t.Address, User: strings.TrimSpace(user), Password: string(pwd)}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	opts := nodeOptions{listen: ":2222"}
	startup := false
	_, e = (online.MQTT{Broker: b, Key: key}).Pair(ctx, t, name, func(g online.Grant) bool {
		fmt.Printf("手机指纹：%s\n电脑指纹：%s\n", g.AdminID(), g.HostID())
		fmt.Println("核对手机指纹。长期允许这部手机以当前用户身份使用终端、命令和文件。节点在后台运行，监听 TCP 2222（仅已有局域网授权可用）。仅限可信网络，不要公网映射。")
		fmt.Println("跨网通过 MQTT 交换加密信令，使用 Cloudflare STUN，只允许 P2P 直连。电脑保存 MQTT 凭据。撤销跨网授权：one2all mqtt off。")
		fmt.Print("输入 yes 同意，其他输入取消：")
		line, err := in.ReadString('\n')
		if err != nil || strings.TrimSpace(line) != "yes" {
			return false
		}
		fmt.Print("是否登录后自动启动？输入 yes 开启，直接回车不修改：")
		line, err = in.ReadString('\n')
		if err != nil {
			return false
		}
		startup = strings.TrimSpace(line) == "yes"
		fmt.Println("请在手机核对电脑指纹并批准加入。")
		return true
	}, func(binding online.Binding) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, _, err := ensureNode(opts); err != nil {
			return err
		}
		if !sharedRunning(2222) {
			return errors.New("运行中的节点不支持常驻信令")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return (brokerOwner{b, binding}).save(dir, key)
	})
	if e != nil {
		return fmt.Errorf("配对未完成，请检查 one2all mqtt status 后再试：%w", e)
	}
	if startup {
		if err := enableAutostart(opts); err != nil {
			fmt.Fprintln(os.Stderr, "未能开启自启：", err)
		}
	}
	fmt.Println("已完成长期授权，可以关闭窗口。撤销：one2all mqtt off；停止：one2all stop；关闭自启：one2all autostart off。")
	return nil
}
func sharedRunning(port int) bool {
	c, e := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
	if e != nil {
		return false
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(time.Second))
	line, e := bufio.NewReader(io.LimitReader(c, 256)).ReadString('\n')
	return e == nil && strings.TrimSpace(line) == sharedBanner
}

// A lost broker connection must not close working peer connections. Revocation
// and owner replacement, by contrast, cancel that lifetime immediately on reload.
func (srv *server) watchOwner(ctx context.Context, dir string, key ssh.Signer) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var current []byte
	var cancel context.CancelFunc
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	defer stop()
	for {
		raw, e := os.ReadFile(filepath.Join(dir, brokerFile))
		if e != nil {
			raw = nil
		}
		if !bytes.Equal(raw, current) {
			stop()
			current = raw
			if len(raw) > 0 {
				owner, e := readOwner(raw, key)
				if e != nil {
					log.Print("MQTT 配置无效，跨网连接已关闭")
				} else {
					cancel = srv.startOwner(ctx, owner, key)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (srv *server) startOwner(ctx context.Context, owner brokerOwner, key ssh.Signer) context.CancelFunc {
	life, cancel := context.WithCancel(ctx)
	go srv.serveOwner(life, owner, key)
	return cancel
}
func (srv *server) serveOwner(ctx context.Context, owner brokerOwner, key ssh.Signer) {
	g := owner.Binding.Grant
	// Never expose LAN password pairing to the online listener. Only the process,
	// PTY table and probe are shared, not the authentication configuration.
	peer := &server{cfg: onlineSSH(key, g.AdminID()), sess: srv.sess, probe: srv.probe, shell: srv.shell}
	link := online.MQTTLink{MQTT: online.MQTT{Broker: owner.Broker, Key: key}, Binding: owner.Binding}
	answer := peer.meshHandler(ctx, mesh.Options{STUN: mesh.PublicSTUN})
	delay := time.Second
	for ctx.Err() == nil {
		began := time.Now()
		err := link.Register(ctx, g, answer)
		if ctx.Err() != nil {
			return
		}
		if time.Since(began) > time.Minute {
			delay = time.Second
		}
		log.Printf("MQTT 信令中断（%v），%v 后重连", err, delay)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(60*time.Second, delay*2)
	}
}
