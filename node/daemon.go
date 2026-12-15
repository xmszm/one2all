package main

// 后台运行：one2all start 在后台起一个看门狗（one2all daemon），看门狗运行针，
// 针崩溃或被结束就自动重启。没有窗口，关掉终端、按 Ctrl+C 都不影响；
// 并设为登录后自动启动。one2all link 也走这里。

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var errAutostartUnsupported = errors.New("这个系统还不支持自动设置登录后启动")

// nodeFlags 是 start/stop/link/autostart 共用的参数。
func nodeFlags(fs *flag.FlagSet) *nodeOptions {
	o := &nodeOptions{}
	fs.StringVar(&o.listen, "listen", ":2222", "针的 SSH 监听地址")
	fs.StringVar(&o.shell, "shell", "", "终端使用的 shell（默认 $ONE2ALL_SHELL；Windows 上是 pwsh/powershell）")
	return o
}

// args 是用这些参数运行子命令 cmd 的命令行。
func (o nodeOptions) args(cmd string) []string {
	a := []string{cmd, "-listen", o.listen}
	if o.shell != "" {
		a = append(a, "-shell", o.shell)
	}
	return a
}

// ensureNode 确保针在后台运行，返回它的端口。已经在运行就什么都不做。
// 后台的看门狗和针的输出都写到配置目录下的 node.log。
func ensureNode(o nodeOptions) (port int, started bool, err error) {
	port = listenPort(o.listen)
	if port <= 0 {
		return 0, false, fmt.Errorf("监听地址 %q 要带固定端口，比如 :2222", o.listen)
	}
	if nodeRunning(port) {
		return port, false, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return 0, false, err
	}
	logPath, err := pidFile("node.log")
	if err != nil {
		return 0, false, err
	}
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, false, err
	}
	defer lf.Close()
	cmd, err := startDetached(func() *exec.Cmd {
		c := exec.Command(exe, o.args("daemon")...)
		c.Stdout, c.Stderr = lf, lf
		if home, err := os.UserHomeDir(); err == nil {
			c.Dir = home
		}
		return c
	})
	if err != nil {
		return 0, false, fmt.Errorf("后台启动针失败: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case err := <-exited:
			return 0, false, fmt.Errorf("后台的针启动后马上退出了（%v），看日志 %s", err, logPath)
		case <-timeout:
			return 0, false, fmt.Errorf("针 10 秒内没开始监听端口 %d，看日志 %s", port, logPath)
		case <-tick.C:
			if nodeRunning(port) {
				return port, true, nil
			}
		}
	}
}

// pidFile 是配置目录下的文件：daemon.pid 记看门狗，node.pid 记针。
func pidFile(name string) (string, error) {
	dir, err := configDir()
	return filepath.Join(dir, name), err
}

func writePID(name string) {
	if p, err := pidFile(name); err == nil {
		os.WriteFile(p, []byte(strconv.Itoa(os.Getpid())), 0o600)
	}
}

// killPID 结束 name 里记的进程，前提是它确实是 one2all（防止进程号已被别的程序复用）。
func killPID(name string) bool {
	p, err := pidFile(name)
	if err != nil {
		return false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid <= 0 || pid == os.Getpid() || !isOne2all(pid) {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	if proc.Kill() != nil {
		return false
	}
	if current, err := os.ReadFile(p); err == nil && string(current) == string(b) {
		_ = os.Remove(p)
	}
	return true
}

const (
	restartMin = time.Second
	restartMax = 30 * time.Second
)

// runDaemon 是看门狗：运行针，针退出了就等一会儿再起。连续很快退出时
// 等得越来越久（最多 30 秒）；针稳定跑过一分钟，就从 1 秒重新算。
func runDaemon(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	writePID("daemon.pid")
	log.Printf("看门狗已启动（进程 %d），针退出会自动重启", os.Getpid())
	delay := restartMin
	for {
		// The managed child writes exactly one canonical version tag on an
		// intentional update exit. Unexpected exits continue the normal watchdog loop.
		var next bytes.Buffer
		cmd := exec.Command(exe, append([]string{"node", "-managed"}, args...)...)
		cmd.Stdout, cmd.Stderr = &next, os.Stderr
		if home, err := os.UserHomeDir(); err == nil {
			cmd.Dir = home
		}
		began := time.Now()
		err := cmd.Run()
		if err == nil && next.Len() > 0 {
			if e := restartUpdated(exe, args, strings.TrimSpace(next.String())); e == nil {
				return nil
			} else {
				log.Printf("新版看门狗未启动：%v", e)
			}
		}
		if time.Since(began) > time.Minute {
			delay = restartMin
		}
		log.Printf("针退出了（%v），%v 后重启", err, delay)
		time.Sleep(delay)
		delay = min(delay*2, restartMax)
	}
}

func runStart(args []string) error {
	fs := flag.NewFlagSet("start", flag.ExitOnError)
	o := nodeFlags(fs)
	fs.Parse(args)
	port, started, err := ensureNode(*o)
	if err != nil {
		return err
	}
	if started {
		fmt.Printf("针已在后台启动（端口 %d），关掉这个窗口也不影响。\n", port)
	} else {
		fmt.Printf("针已经在运行（端口 %d）。\n", port)
	}
	if err := enableAutostart(*o); err != nil {
		fmt.Fprintln(os.Stderr, "没能设为登录后自动启动:", err)
	}
	return nil
}

func runStop(args []string) error {
	fs := flag.NewFlagSet("stop", flag.ExitOnError)
	o := nodeFlags(fs)
	fs.Parse(args)
	port := listenPort(o.listen)
	// 先停看门狗，免得它把针又拉起来。
	stopped := killPID("daemon.pid")
	if killPID("node.pid") {
		stopped = true
	}
	for i := 0; i < 25 && nodeRunning(port); i++ {
		time.Sleep(200 * time.Millisecond)
	}
	if nodeRunning(port) {
		return errors.New("端口仍有节点运行，请用启动该节点的原程序执行 stop，避免误停其他会话")
	}
	if !stopped {
		fmt.Println("针没在运行。")
		return nil
	}
	fmt.Println("针已停止。登录后仍会自动启动，要取消运行 one2all autostart off。")
	return nil
}

func runAutostart(args []string) error {
	if len(args) == 0 {
		return errors.New("用法: one2all autostart on|off")
	}
	fs := flag.NewFlagSet("autostart", flag.ExitOnError)
	o := nodeFlags(fs)
	fs.Parse(args[1:])
	switch args[0] {
	case "on":
		return enableAutostart(*o)
	case "off":
		if err := removeAutostart(); err != nil {
			return err
		}
		fmt.Println("已取消登录后自动启动。")
		return nil
	}
	return fmt.Errorf("未知参数 %q（可用: on, off）", args[0])
}

// enableAutostart 让登录后自动运行 one2all start。
func enableAutostart(o nodeOptions) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := setAutostart(exe, o.args("start")); err != nil {
		return err
	}
	fmt.Println("已设为登录后自动启动（取消：one2all autostart off）。")
	return nil
}
