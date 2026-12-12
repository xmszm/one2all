package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"one2all/core/link"

	"golang.org/x/crypto/ssh"
)

// runLink 执行手机上复制来的命令（one2all link o2a2:…）。执行它就是授权：
// 先确认手机签收，再写入公钥和启用登录启动。
func runLink(args []string) error {
	fs := flag.NewFlagSet("link", flag.ExitOnError)
	opts := nodeFlags(fs)
	fs.Parse(args)
	if fs.NArg() == 0 {
		return errors.New("用法: one2all link <手机上复制的令牌>")
	}
	o, err := link.ParseOffer(strings.Join(fs.Args(), " "))
	if err != nil {
		return err
	}
	fmt.Printf("手机指纹：%s\n", ssh.FingerprintSHA256(o.Key))
	fmt.Println("配对将允许这部手机以当前用户身份使用终端和文件，并在后台运行 SSH 节点。")
	if runtime.GOOS == "windows" {
		fmt.Println("Windows 登录后会自动启动；可用 autostart off 关闭。")
	}
	fmt.Print("请与手机上的指纹核对，输入 yes 授权：")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "yes" {
		return errors.New("已取消授权")
	}
	err = linkPhone(o, func() (int, error) {
		port, started, err := ensureNode(*opts)
		if err == nil && started {
			fmt.Printf("针已在后台启动（端口 %d）。\n", port)
		}
		return port, err
	})
	if err != nil {
		return err
	}
	if err := enableAutostart(*opts); err != nil && !errors.Is(err, errAutostartUnsupported) {
		fmt.Fprintln(os.Stderr, "没能设为登录后自动启动:", err)
	}
	fmt.Println("完成。针在后台运行，这个窗口可以关掉。")
	return nil
}

// 先验证手机签收，再保存授权。未响应或过期的邀请不能留下新公钥。
func linkPhone(o link.Offer, ensure func() (int, error)) error {
	if !o.Live() {
		return errors.New("邀请已过期，请重新生成")
	}
	dir, err := configDir()
	if err != nil {
		return err
	}
	signer, err := loadHostKey(dir)
	if err != nil {
		return err
	}
	port, err := ensure()
	if err != nil {
		return err
	}
	host, _ := os.Hostname()
	ans := link.Answer{Name: host, Port: port, HostKey: ssh.FingerprintSHA256(signer.PublicKey())}
	addr, err := link.Reply(o, ans, 5*time.Second)
	if err != nil {
		return fmt.Errorf("手机未确认，未添加授权。请连接同一 Wi-Fi 并重新生成命令：%w", err)
	}
	if err = appendKey(filepath.Join(dir, "authorized_keys"), o.Key, keyComment(o.Name)); err != nil {
		return fmt.Errorf("记住手机公钥失败，请重新配对：%w", err)
	}
	fmt.Printf("已获手机 %s 签收，已允许 %s 连接。\n", addr, ssh.FingerprintSHA256(o.Key))
	return nil
}

func keyComment(name string) string {
	c := "linked"
	if f := strings.Join(strings.Fields(name), "-"); f != "" {
		c += "-" + f
	}
	return c + "-" + time.Now().Format("20060102-150405")
}

func listenPort(addr string) int {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(p)
	return n
}

// nodeRunning 看本机这个端口上是不是已经有针（SSH 版本串是 SSH-2.0-one2all）。
func nodeRunning(port int) bool {
	if port <= 0 {
		return false
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 500*time.Millisecond)
	if err != nil {
		return false
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(time.Second))
	const banner = "SSH-2.0-one2all"
	buf := make([]byte, len(banner))
	n, _ := io.ReadFull(c, buf)
	return string(buf[:n]) == banner
}
