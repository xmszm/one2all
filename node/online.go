package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"one2all/core/online"
)

// 在线入口与本机常驻节点分开。只接受这次批准的公钥，不开放密码配对，
// 不更改 authorized_keys、启动项或防火墙。退出这个窗口即结束授权。
func runJoin(args []string) error {
	if len(args) != 1 {
		return errors.New("用法: one2all join <手机邀请>")
	}
	invite, err := online.Parse(args[0])
	if err != nil {
		return err
	}
	dir, err := configDir()
	if err != nil {
		return err
	}
	signer, err := loadHostKey(dir)
	if err != nil {
		return err
	}
	name, err := os.Hostname()
	if err != nil {
		return err
	}
	fmt.Printf("Hub: %s\n管理员手机: %s\n这台电脑: %s (%s)\n", invite.Hub, invite.AdminID(), name, ssh.FingerprintSHA256(signer.PublicKey()))
	fmt.Println("仅在核对手机指纹后继续。将允许该手机以当前用户身份使用终端、命令和文件，直到关闭本窗口。")
	fmt.Print("输入 yes 确认：")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "yes" {
		return errors.New("未授权")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	client := online.Client{Hub: invite.Hub, Key: signer}
	fmt.Println("请在手机上核对电脑指纹并批准。")
	g, err := client.Join(ctx, invite, name)
	if err != nil {
		return err
	}
	shell, err := resolveShell("")
	if err != nil {
		return err
	}
	srv := &server{cfg: onlineSSH(signer, g.AdminID()), shell: shell, sess: &sessions{shell: shell, m: map[string]*session{}}, probe: &prober{}}
	go srv.probe.run()
	log.Printf("已获批准，正在连接 %s。Ctrl+C 结束在线共享（本次在线终端会话也将结束）。", g.Hub)
	for ctx.Err() == nil {
		err = client.Serve(ctx, g, srv.handleConn)
		if ctx.Err() != nil {
			break
		}
		if errors.Is(err, online.ErrDenied) {
			return err
		}
		log.Printf("Hub 连接中断，5 秒后重试：%v", err)
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
	return nil
}
func onlineSSH(host ssh.Signer, owner string) *ssh.ServerConfig {
	cfg := &ssh.ServerConfig{ServerVersion: "SSH-2.0-one2all", PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if owner == "" || ssh.FingerprintSHA256(key) != owner {
			return nil, online.ErrDenied
		}
		return &ssh.Permissions{Extensions: map[string]string{"fp": owner}}, nil
	}}
	cfg.AddHostKey(host)
	return cfg
}
