package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"one2all/core/mesh"
	"one2all/core/online"
	"one2all/core/version"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type server struct {
	host      ssh.Conn
	updater   *nodeUpdater
	phone     string
	discovery bool
	local     atomic.Pointer[localOwner]
	cfg       *ssh.ServerConfig
	sess      *sessions
	pools     *sync.Map // SSH public key fingerprint -> session table
	probe     *prober
	shell     string
}

type ptyReq struct {
	term       string
	cols, rows int
}

type winSize struct{ cols, rows int }

type nodeOptions struct {
	listen, shell string
	pair          bool
}

func runNode(args []string) error {
	fs := flag.NewFlagSet("node", flag.ExitOnError)
	listen := fs.String("listen", ":2222", "SSH 监听地址")
	shellFlag := fs.String("shell", "", "终端使用的 shell（默认 $ONE2ALL_SHELL；Windows 上是 pwsh/powershell，其他系统是 $SHELL）")
	hosted := fs.Bool("hosted", false, "使用看门狗的独立会话进程")
	managed := fs.Bool("managed", false, "由 one2all 看门狗管理")
	pairFlag := fs.Bool("pair", false, "开启 10 分钟配对：手机把配对码当密码登录一次，针就记住手机的公钥")
	fs.Parse(args)
	srv, ln, err := startNode(nodeOptions{listen: *listen, shell: *shellFlag, pair: *pairFlag})
	if err != nil {
		return err
	}
	dir, err := configDir()
	if err != nil {
		ln.Close()
		return err
	}
	key, err := loadHostKey(dir)
	if err != nil {
		ln.Close()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if *managed && !*pairFlag {
		srv.updater = &nodeUpdater{dir: dir, host: key, pools: srv.pools, metadata: nodeMetadata, install: stageDesktop, finish: func(tag string) { fmt.Println(tag); ln.Close() }}
	}
	if *hosted {
		if srv.updater == nil {
			ln.Close()
			return errors.New("需要后台模式")
		}
		if e := srv.bindHost(key, ln); e != nil {
			ln.Close()
			return e
		}
		defer srv.host.Close()
	}
	go srv.watchOwner(ctx, dir, key)
	writePID("node.pid")
	srv.serve(ln)
	return nil
}

// startNode 准备好针并开始监听，接受连接要再调 serve。
func startNode(o nodeOptions) (*server, net.Listener, error) {
	sh, err := resolveShell(o.shell)
	if err != nil {
		return nil, nil, fmt.Errorf("找不到 shell: %w", err)
	}
	dir, err := configDir()
	if err != nil {
		return nil, nil, err
	}
	signer, err := loadHostKey(dir)
	if err != nil {
		return nil, nil, err
	}
	keys := &keyStore{path: filepath.Join(dir, "authorized_keys")}
	var pair *pairing
	if o.pair {
		if pair, err = newPairing(keys.path, 10*time.Minute); err != nil {
			return nil, nil, err
		}
	}
	srv := &server{discovery: o.listen == ":2222", pools: new(sync.Map), probe: &prober{}, shell: sh}
	srv.cfg = &ssh.ServerConfig{
		ServerVersion: sharedBanner,
		PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			fp := ssh.FingerprintSHA256(key)
			if strings.HasPrefix(meta.User(), online.LANUserPrefix) {
				return srv.authorizeLocal(meta, fp)
			}
			if keys.allowed(key) {
				return &ssh.Permissions{Extensions: map[string]string{"fp": fp}}, nil
			}
			if pair != nil && pair.open() {
				pair.offer(meta.SessionID(), key)
				return nil, errors.New("key not authorized yet, use the pairing code")
			}
			log.Printf("拒绝 %s 的公钥 %s（要允许它，运行 one2all node -pair 配对，或 one2all key add <公钥>）", meta.RemoteAddr(), fp)
			return nil, errors.New("key not authorized")
		},
	}
	if pair != nil {
		srv.cfg.PasswordCallback = func(meta ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			return pair.login(meta, string(pw))
		}
		srv.cfg.KeyboardInteractiveCallback = func(meta ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			ans, err := ask(meta.User(), "", []string{"one2all 配对码: "}, []bool{false})
			if err != nil || len(ans) != 1 {
				return nil, errors.New("no answer")
			}
			return pair.login(meta, ans[0])
		}
	}
	srv.cfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", o.listen)
	if err != nil {
		return nil, nil, err
	}
	go srv.probe.run()

	log.Printf("one2all 针已启动，监听 %s", ln.Addr())
	log.Printf("shell     %s", sh)
	log.Printf("主机指纹  %s", ssh.FingerprintSHA256(signer.PublicKey()))
	log.Printf("配置目录  %s", dir)
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	for _, ip := range lanIPs() {
		log.Printf("连接方式  ssh -p %s %s", port, ip)
	}
	if pair != nil {
		log.Printf("配对码    %s（10 分钟内有效）：手机 ssh 连进来，提示输入密码时填它", pair.code)
	}
	return srv, ln, nil
}

// serve 一直接受连接，监听关掉时返回。
func (srv *server) serve(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			log.Printf("accept: %v", err)
			time.Sleep(time.Second)
			continue
		}
		go srv.handleConn(conn)
	}
}

func lanIPs() []string {
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip := n.IP.To4(); ip != nil && ip.IsPrivate() {
				out = append(out, ip.String())
			}
		}
	}
	return out
}

func (srv *server) forPhone(fp string) *server {
	if srv.pools == nil {
		return srv
	}
	table := &sessions{shell: srv.shell, m: map[string]*session{}}
	if fp != "" && fp != "pairing-code" {
		v, _ := srv.pools.LoadOrStore(fp, table)
		table = v.(*sessions)
	}
	return &server{sess: table, probe: srv.probe, shell: srv.shell, updater: srv.updater, phone: fp, host: srv.host}
}
func (srv *server) handleConn(nc net.Conn) {
	defer nc.Close()
	nc.SetDeadline(time.Now().Add(12 * time.Second))
	sc, chans, reqs, err := ssh.NewServerConn(nc, srv.cfg)
	if err != nil {
		if nc.RemoteAddr().Network() == mesh.Network {
			log.Printf("P2P 通道已建立，SSH 认证未完成（%T）", err)
		}
		return
	}
	nc.SetDeadline(time.Time{})
	user := sc.User()
	if id := sc.Permissions.Extensions["local-grant"]; id != "" {
		o := srv.local.Load()
		if o == nil || o.challenge != id || o.life.Err() != nil {
			return
		}
		stop := context.AfterFunc(o.life, func() { nc.Close() })
		defer stop()
		user = "local-v3"
	}
	who := fmt.Sprintf("%s@%s", user, sc.RemoteAddr())
	log.Printf("连接 %s（%s）", who, sc.Permissions.Extensions["fp"])
	go ssh.DiscardRequests(reqs)
	owner := srv.forPhone(sc.Permissions.Extensions["fp"])
	for nch := range chans {
		if nch.ChannelType() != "session" {
			nch.Reject(ssh.UnknownChannelType, "only session channels are supported")
			continue
		}
		ch, creqs, err := nch.Accept()
		if err != nil {
			continue
		}
		go owner.handleSession(ch, creqs)
	}
	log.Printf("断开 %s", who)
}

func (srv *server) handleSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	var pt *ptyReq
	var env []string
	winch := make(chan winSize, 16)
	started := false
	for req := range reqs {
		ok := false
		var start func() int
		switch req.Type {
		case "one2all-rtt":
			ok = true
		case "pty-req":
			var r struct {
				Term             string
				Cols, Rows, W, H uint32
				Modes            string
			}
			if ssh.Unmarshal(req.Payload, &r) == nil {
				pt = &ptyReq{term: r.Term, cols: int(r.Cols), rows: int(r.Rows)}
				if runtime.GOOS != "windows" && r.Term != "" {
					env = append(env, "TERM="+r.Term)
				}
				ok = true
			}
		case "env":
			var r struct{ Name, Value string }
			if ssh.Unmarshal(req.Payload, &r) == nil {
				env = append(env, r.Name+"="+r.Value)
				ok = true
			}
		case "window-change":
			var r struct{ Cols, Rows, W, H uint32 }
			if ssh.Unmarshal(req.Payload, &r) == nil {
				select {
				case winch <- winSize{int(r.Cols), int(r.Rows)}:
				default:
				}
				ok = true
			}
		case "shell":
			if !started {
				p, e := pt, env
				start = func() int {
					if p != nil && srv.host != nil {
						return srv.shellReq(ch, p, e, winch)
					}
					return srv.work(func() int { return srv.shellReq(ch, p, e, winch) })
				}
			}
		case "exec":
			var r struct{ Command string }
			if !started && ssh.Unmarshal(req.Payload, &r) == nil {
				p, e := pt, env
				start = func() int { return srv.execReq(ch, r.Command, p, e, winch) }
			}
		case "subsystem":
			var r struct{ Name string }
			if !started && ssh.Unmarshal(req.Payload, &r) == nil && r.Name == "sftp" {
				start = func() int { return srv.work(func() int { return srv.sftpReq(ch) }) }
			}
		}
		if start != nil {
			started, ok = true, true
		}
		if req.WantReply {
			req.Reply(ok, nil)
		}
		if start != nil {
			go func() {
				code := start()
				if code >= 0 {
					ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{uint32(code)}))
				}
				ch.Close()
			}()
		}
	}
	close(winch)
	ch.Close()
}

// shellReq：带终端时进入保持运行的 main 会话；不带终端时从 stdin 读命令。
func (srv *server) shellReq(ch ssh.Channel, pt *ptyReq, env []string, winch <-chan winSize) int {
	if pt == nil {
		return pipeExec(ch, srv.shell, stdinArgs(srv.shell), env)
	}
	return srv.attach(ch, "main", pt, env, winch)
}

func (srv *server) execReq(ch ssh.Channel, command string, pt *ptyReq, env []string, winch <-chan winSize) int {
	if f := strings.Fields(command); len(f) >= 2 && (f[0] == "one2all" || f[0] == "__one2all") {
		if f[1] == "upgrade" && pt == nil {
			return writeJSON(ch, srv.upgrade(f[2:]))
		}
		if srv.host != nil && (f[1] == "attach" || f[1] == "attach-window") {
			return srv.internal(ch, f[1], f[2:], pt, env, winch)
		}
		if f[1] == "watch" {
			return srv.watch(ch, f[2:])
		}
		return srv.work(func() int { return srv.internal(ch, f[1], f[2:], pt, env, winch) })
	}
	return srv.work(func() int {
		args := commandArgs(srv.shell, command)
		if pt != nil {
			return ptyExec(ch, srv.shell, args, pt, env, winch)
		}
		return pipeExec(ch, srv.shell, args, env)
	})
}

func (srv *server) internal(ch ssh.Channel, name string, args []string, pt *ptyReq, env []string, winch <-chan winSize) int {
	switch name {
	case "version":
		fmt.Fprintln(ch, "one2all", version.Tag)
		return 0
	case "status":
		st := collect(srv.probe.cpuPercent())
		st.Sessions = srv.listSessions()
		return writeJSON(ch, st)
	case "sessions":
		return writeJSON(ch, srv.listSessions())
	case "attach-window":
		if pt != nil || len(args) != 3 || len(args[2]) > 96 {
			return 2
		}
		cols, e1 := strconv.Atoi(args[0])
		rows, e2 := strconv.Atoi(args[1])
		if e1 != nil || e2 != nil || cols < 1 || rows < 1 || cols > 4096 || rows > 4096 {
			return 2
		}
		if runtime.GOOS != "windows" {
			env = append(env, "TERM=xterm-256color")
		}
		return srv.attach(ch, args[2], &ptyReq{term: "xterm-256color", cols: cols, rows: rows}, env, winch)
	case "attach":
		n := "main"
		if len(args) > 0 {
			n = args[0]
		}
		if pt == nil {
			fmt.Fprintf(ch.Stderr(), "attach 需要终端，请加 -t：ssh -t ... one2all attach %s\n", n)
			return 1
		}
		return srv.attach(ch, n, pt, env, winch)
	case "kill":
		if len(args) == 0 {
			fmt.Fprintln(ch.Stderr(), "用法: one2all kill <会话名>")
			return 2
		}
		if !srv.killSession(args[0]) {
			fmt.Fprintf(ch.Stderr(), "没有会话 %q\n", args[0])
			return 1
		}
		return 0
	}
	fmt.Fprintln(ch.Stderr(), "可用: one2all status | watch [秒] | sessions | attach <名字> | kill <名字>")
	return 2
}

func writeJSON(w io.Writer, v any) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return 1
	}
	w.Write(append(b, '\n'))
	return 0
}

// attach 把通道接到一个保持运行的会话。通道断开只是离开会话，
// 会话里的程序继续跑；会话里的 shell 退出时，把退出码带回去。
func (srv *server) attach(ch ssh.Channel, name string, pt *ptyReq, env []string, winch <-chan winSize) int {
	if srv.host != nil {
		return srv.hostedAttach(ch, name, pt, env, winch)
	}
	s, err := srv.sess.get(name, pt.cols, pt.rows, env)
	if err != nil {
		fmt.Fprintln(ch.Stderr(), "启动会话失败:", err)
		return 1
	}
	c := s.attach(pt.cols, pt.rows)
	defer s.detach(c)
	served := make(chan struct{})
	go func() { s.serve(c, ch); close(served) }()
	inputDone := make(chan struct{})
	go func() { io.Copy(s.p, ch); close(inputDone) }()
	for {
		select {
		case w, ok := <-winch:
			if !ok {
				winch = nil
				continue
			}
			s.resize(w.cols, w.rows, false)
		case <-s.done:
			<-served
			return s.code
		case <-inputDone: // 客户端关了输入：只是离开会话，会话继续跑
			return 0
		case <-c.gone:
			return -1
		}
	}
}

// ptyExec 在一个临时终端里运行命令（ssh -t host 命令），不保持。
func ptyExec(ch ssh.Channel, shell string, args []string, pt *ptyReq, env []string, winch <-chan winSize) int {
	p, cmd, err := startPTY(shell, args, pt.cols, pt.rows, env)
	if err != nil {
		fmt.Fprintln(ch.Stderr(), "启动失败:", err)
		return 127
	}
	var once sync.Once
	closeP := func() { once.Do(func() { p.Close() }) }
	defer closeP()
	go io.Copy(p, ch)
	outDone := make(chan struct{})
	go func() { io.Copy(ch, p); close(outDone) }()
	waited := make(chan int, 1)
	go func() { err := cmd.Wait(); waited <- ptyExitCode(err, cmd) }()
	for {
		select {
		case w, ok := <-winch:
			if !ok {
				winch = nil
				continue
			}
			p.Resize(w.cols, w.rows)
		case code := <-waited:
			select {
			case <-outDone:
			case <-time.After(200 * time.Millisecond):
			}
			closeP()
			select {
			case <-outDone:
			case <-time.After(time.Second):
			}
			return code
		}
	}
}

// pipeExec 不带终端运行命令，Agent 用 ssh host 命令 时走这里：
// stdout/stderr 分开、退出码准确。
func pipeExec(ch ssh.Channel, shell string, args []string, env []string) int {
	cmd := exec.Command(shell, args...)
	cmd.Env = append(os.Environ(), env...)
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	cmd.Stdout = ch
	cmd.Stderr = ch.Stderr()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		fmt.Fprintln(ch.Stderr(), err)
		return 127
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(ch.Stderr(), "启动失败:", err)
		return 127
	}
	// 不等 stdin：ssh 不加 -n 时 stdin 一直开着，等它会卡住。
	go func() { io.Copy(stdin, ch); stdin.Close() }()
	err = cmd.Wait()
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return 1
}

func (srv *server) sftpReq(ch ssh.Channel) int {
	var opts []sftp.ServerOption
	if home, err := os.UserHomeDir(); err == nil {
		opts = append(opts, sftp.WithServerWorkingDirectory(home))
	}
	s, err := sftp.NewServer(ch, opts...)
	if err != nil {
		return 1
	}
	defer s.Close()
	if err := s.Serve(); err != nil && !errors.Is(err, io.EOF) {
		log.Printf("sftp: %v", err)
	}
	return 0
}

func resolveShell(s string) (string, error) {
	if s == "" {
		s = os.Getenv("ONE2ALL_SHELL")
	}
	if s == "" {
		if runtime.GOOS == "windows" {
			for _, c := range []string{"pwsh.exe", "powershell.exe", "cmd.exe"} {
				if p, err := exec.LookPath(c); err == nil {
					return p, nil
				}
			}
		}
		if s = os.Getenv("SHELL"); s == "" {
			s = "/bin/sh"
		}
	}
	return exec.LookPath(s)
}

func shellKind(shell string) string {
	switch strings.ToLower(strings.TrimSuffix(strings.ToLower(filepath.Base(shell)), ".exe")) {
	case "pwsh", "powershell":
		return "ps"
	case "cmd":
		return "cmd"
	}
	return "sh"
}

func interactiveArgs(shell string) []string {
	switch shellKind(shell) {
	case "ps":
		return []string{"-NoLogo"}
	case "cmd":
		return nil
	}
	return []string{"-l"}
}

func commandArgs(shell, command string) []string {
	switch shellKind(shell) {
	case "ps":
		return []string{"-NoLogo", "-NoProfile", "-Command", command}
	case "cmd":
		return []string{"/c", command}
	}
	return []string{"-c", command}
}

func stdinArgs(shell string) []string {
	if shellKind(shell) == "ps" {
		return []string{"-NoLogo", "-NoProfile", "-Command", "-"}
	}
	return nil
}
