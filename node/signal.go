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

// One explicit owner per computer. Independent from authorized_keys.
const ownerFile = "signal-owner.dat"
const sharedBanner = "SSH-2.0-one2all-signal3"

type signalOwner struct {
	Address string
	Binding online.Binding
}

func (o signalOwner) valid(key ssh.Signer) bool {
	addr, err := online.URL(o.Address)
	return err == nil && addr == o.Address && o.Binding.Valid() && o.Binding.Grant.HostID() == ssh.FingerprintSHA256(key.PublicKey())
}

// Serialize local mutations across separate CLI processes. The lock is held
// only during the final local commit (including a possible node switch),
// never during user input or I/O with the signaling server.
func editOwner(dir string, change func() error) error {
	lock := filepath.Join(dir, ".signal-owner-lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		return fmt.Errorf("信令授权正在修改，若进程异常退出请检查 %s: %w", lock, err)
	}
	defer os.Remove(lock)
	return change()
}
func (o signalOwner) save(dir string, key ssh.Signer) error {
	return editOwner(dir, func() error { return o.write(dir, key, false) })
}
func (o signalOwner) write(dir string, key ssh.Signer, replace bool) error {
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
	tmp, e := os.CreateTemp(dir, ".signal-owner-*")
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
	if replace {
		return os.Rename(tmp.Name(), filepath.Join(dir, ownerFile))
	}
	// Do not overwrite a simultaneous approval or silently replace another owner.
	return os.Link(tmp.Name(), filepath.Join(dir, ownerFile))
}
func readOwner(raw []byte, key ssh.Signer) (signalOwner, error) {
	var o signalOwner
	if len(raw) == 0 || len(raw) > 32<<10 {
		return o, online.ErrInvalid
	}
	data, e := protectOwner(raw, false)
	if e != nil || json.Unmarshal(data, &o) != nil || !o.valid(key) {
		return signalOwner{}, online.ErrInvalid
	}
	return o, nil
}
func serviceLabel(addr string) string {
	if addr == online.DefaultHub {
		return "默认"
	}
	return addr
}
func runSignal(args []string) error {
	dir, e := configDir()
	if e != nil {
		return e
	}
	path := filepath.Join(dir, ownerFile)
	if len(args) == 1 && args[0] == "off" {
		if err := editOwner(dir, func() error { return os.Remove(path) }); err != nil {
			return err
		}
		fmt.Println("已撤销跨网授权，节点将在约 2 秒内关闭此授权的局域网和 P2P 连接。独立局域网授权不变。")
		return nil
	}
	change := len(args) == 2 && args[0] == "use"
	if !change && (len(args) != 1 || args[0] != "status") {
		return errors.New("用法: one2all signal status|off|use <https://域名>")
	}
	raw, e := os.ReadFile(path)
	if errors.Is(e, os.ErrNotExist) {
		if change {
			return errors.New("未设置跨网授权，请先配对")
		}
		fmt.Println("未设置跨网授权")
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
	if change {
		if args[1] == "default" {
			args[1] = online.DefaultHub
		}
		addr, e := online.URL(args[1])
		if e != nil {
			return e
		}
		ctx, stop := context.WithTimeout(context.Background(), 12*time.Second)
		defer stop()
		if e = (online.Client{Hub: addr}).CheckV3(ctx); e != nil {
			return e
		}
		// Never recreate a grant that was revoked while checking the destination.
		return moveOwner(dir, key, raw, o, addr)
	}
	fmt.Printf("已授权手机：%s\n信令：%s（只显示授权配置，不代表在线）\n撤销：one2all signal off\n", o.Binding.Grant.AdminID(), serviceLabel(o.Address))
	return nil
}
func moveOwner(dir string, key ssh.Signer, raw []byte, o signalOwner, addr string) error {
	return editOwner(dir, func() error {
		current, err := os.ReadFile(filepath.Join(dir, ownerFile))
		if err != nil || !bytes.Equal(raw, current) {
			return errors.New("授权已变，请重新检查")
		}
		o.Address = addr
		if err = o.write(dir, key, true); err != nil {
			return err
		}
		fmt.Println("信令已切换，请在手机上将这台电脑的信令改为同一地址：", serviceLabel(addr))
		return nil
	})
}

// In interactive mode typing the code from one's own phone is the single
// authorization action. Never treat an argument supplied by a downloaded
// script, a pipe, or a legacy invitation as interactive consent.
func requestShort(in *bufio.Reader, out io.Writer) (online.ShortCode, error) {
	fmt.Fprintln(out, "仅输入自己手机上的 6 位短码。提交即长期授权该手机以当前用户身份使用终端、命令和文件，并开启后台运行和登录自启。")
	fmt.Fprintln(out, "优先局域网直连（UDP/TCP 2222），跨网仅 P2P。撤销：one2all signal off；关闭自启：one2all autostart off。")
	fmt.Fprint(out, "输入手机短码并授权（直接回车取消）：")
	line, err := in.ReadString('\n')
	if err != nil || strings.TrimSpace(line) == "" {
		return online.ShortCode{}, errors.New("已取消配对")
	}
	code, err := online.ParseShort(strings.TrimSpace(line))
	if err != nil || code.Address != online.DefaultHub {
		return online.ShortCode{}, errors.New("只接受内置信令的 6 位短码，自定义服务请使用手机复制的命令")
	}
	return code, nil
}
func confirmGrant(in *bufio.Reader, out io.Writer, g online.Grant, typed bool) (allowed, startup bool) {
	fmt.Fprintf(out, "手机指纹：%s\n电脑指纹：%s\n", g.AdminID(), g.HostID())
	if typed {
		return true, true
	}
	fmt.Fprintln(out, "请核对自己手机上的指纹。授权允许长期访问终端、命令和文件，后台运行并默认登录自启。已配对手机可通过局域网（UDP/TCP 2222）或 P2P 直连。")
	fmt.Fprintln(out, "撤销：one2all signal off；关闭自启：one2all autostart off。")
	fmt.Fprint(out, "输入 yes 授权并自启，输入 manual 授权但不新增自启，其他输入取消：")
	line, err := in.ReadString('\n')
	if err != nil {
		return false, false
	}
	switch strings.TrimSpace(line) {
	case "yes":
		return true, true
	case "manual":
		return true, false
	}
	return false, false
}
func runSignalPair(args []string) error {
	if len(args) > 1 {
		return errors.New("用法: one2all pair [手机邀请]")
	}
	typed := len(args) == 0
	var t online.Ticket
	var short online.ShortCode
	if !typed {
		var err error
		short, err = online.ParseShort(args[0])
		if err != nil {
			t, err = online.ParseTicket(args[0])
			if err != nil {
				return err
			}
		}
	}
	dir, e := configDir()
	if e != nil {
		return e
	}
	if _, e = os.Stat(filepath.Join(dir, ownerFile)); e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	} else if e == nil {
		return errors.New("这台电脑已配对，无需重复输入短码。请从手机设备列表连接；查看授权：one2all signal status")
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("请在交互终端运行并确认授权")
	}
	in := bufio.NewReader(os.Stdin)
	old, e := pairingNode(dir, 2222)
	if e != nil {
		return e
	}
	if old != nil {
		defer old.close()
		if !old.confirm(in, os.Stdout) {
			return errors.New("已取消切换，原节点和终端未改变")
		}
	}
	if typed {
		short, e = requestShort(in, os.Stdout)
		if e != nil {
			return e
		}
	}
	addr := short.Address
	if addr == "" {
		addr = t.Address
	}
	key, e := loadHostKey(dir)
	if e != nil {
		return e
	}
	name, e := os.Hostname()
	if e != nil {
		return e
	}
	fmt.Printf("信令服务：%s（仅用于配对和重连，不转发终端数据）\n", serviceLabel(addr))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	opts := nodeOptions{listen: ":2222"}
	startup := false
	client := online.Client{Hub: addr, Key: key}
	confirm := func(g online.Grant) bool {
		allowed, autostart := confirmGrant(in, os.Stdout, g, typed)
		if !allowed {
			return false
		}
		startup = autostart || (old != nil && old.autostart)
		if t.Address != "" {
			fmt.Println("请在手机核对电脑指纹并批准加入。")
		}
		return true
	}
	save := func(binding online.Binding) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return editOwner(dir, func() error {
			if _, err := os.Stat(filepath.Join(dir, ownerFile)); !errors.Is(err, os.ErrNotExist) {
				return errors.New("跨网授权已变化，未切换节点")
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if old != nil {
				if _, err := resolveShell(opts.shell); err != nil {
					return err
				}
				if err := old.stop(); err != nil {
					return err
				}
			}
			if _, _, err := ensureNode(opts); err != nil {
				return err
			}
			if banner, err := localBanner(2222); err != nil || banner != sharedBanner {
				return errors.New("新版节点未就绪，请检查 2222 端口及 node.log")
			}
			if err := verifyLocalHost(2222, key.PublicKey()); err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return (signalOwner{addr, binding}).write(dir, key, false)
		})
	}
	if short.Address != "" {
		_, e = client.PairShort(ctx, short, name, confirm, save)
	} else {
		_, e = client.Pair(ctx, t, name, confirm, save)
	}
	if e != nil {
		return fmt.Errorf("配对未完成，请检查 one2all signal status 后再试：%w", e)
	}
	if startup {
		if err := enableAutostart(opts); err != nil {
			fmt.Fprintln(os.Stderr, "未能开启自启：", err)
		}
	}
	fmt.Println("已保存长期授权，手机将尝试直连。可以关闭窗口。撤销：one2all signal off；停止：one2all stop；关闭自启：one2all autostart off。")
	return nil
}

// A lost signaling connection must not close working peer connections. Revocation
// and owner replacement, by contrast, cancel that lifetime immediately on reload.
func (srv *server) watchOwner(ctx context.Context, dir string, key ssh.Signer) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var current []byte
	var owner signalOwner
	var stopRegistration, revoke context.CancelFunc
	stop := func() {
		if stopRegistration != nil {
			stopRegistration()
			stopRegistration = nil
		}
		if revoke != nil {
			revoke()
			revoke = nil
		}
	}
	defer stop()
	var life context.Context
	for {
		raw, e := os.ReadFile(filepath.Join(dir, ownerFile))
		if e != nil {
			raw = nil
		}
		if !bytes.Equal(raw, current) {
			current = raw
			next, e := readOwner(raw, key)
			if e != nil {
				stop()
				if len(raw) > 0 {
					log.Print("信令配置无效，跨网连接已关闭")
				}
			} else {
				if revoke == nil || owner.Binding != next.Binding {
					stop()
					life, revoke = ownerContext(ctx)
					srv.startLocalOwner(life, next.Binding)
				} else if stopRegistration != nil {
					stopRegistration()
				}
				owner = next
				stopRegistration = srv.startOwner(life, owner, key)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func ownerContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}
func (srv *server) startOwner(ctx context.Context, owner signalOwner, key ssh.Signer) context.CancelFunc {
	life, cancel := context.WithCancel(ctx)
	go srv.serveOwner(life, ctx, owner, key)
	return cancel
}
func (srv *server) serveOwner(ctx, connections context.Context, owner signalOwner, key ssh.Signer) {
	g := owner.Binding.Grant
	// Never expose LAN password pairing to the online listener. Only the process,
	// PTY table and probe are shared, not the authentication configuration.
	peer := &server{cfg: onlineSSH(key, g.AdminID()), pools: srv.pools, probe: srv.probe, shell: srv.shell, updater: srv.updater, host: srv.host}
	link := online.Direct{Client: online.Client{Hub: owner.Address, Key: key}, Binding: owner.Binding}
	answer := peer.meshHandler(connections, mesh.Options{STUN: mesh.PublicSTUN, IPv4Only: true, PreferQUIC: true})
	delay := time.Second
	for ctx.Err() == nil {
		began := time.Now()
		err := link.Register(ctx, answer)
		if ctx.Err() != nil {
			return
		}
		if time.Since(began) > time.Minute {
			delay = time.Second
		}
		log.Printf("信令中断（%v），%v 后重连", err, delay)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(60*time.Second, delay*2)
	}
}
