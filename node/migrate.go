package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const legacyBanner = "SSH-2.0-one2all"

// A banner is a capability hint, not proof of ownership. Stop the SSH
// handshake immediately after verifying the signature, before user auth.
func verifyLocalHost(port int, key ssh.PublicKey) error {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	verified := errors.New("local host verified")
	_, _, _, err = ssh.NewClientConn(c, addr, &ssh.ClientConfig{User: "one2all", HostKeyCallback: func(_ string, _ net.Addr, actual ssh.PublicKey) error {
		if bytes.Equal(key.Marshal(), actual.Marshal()) {
			return verified
		}
		return errors.New("different host key")
	}})
	if !errors.Is(err, verified) {
		return errors.New("运行中的节点与当前配置的主机密钥不匹配或无法验证，未接管")
	}
	return nil
}

func localBanner(port int) (string, error) {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	c, e := net.DialTimeout("tcp", addr, time.Second)
	if errors.Is(e, connectionRefused) {
		return "", nil
	}
	if e != nil {
		return "", e
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(time.Second))
	line, e := bufio.NewReader(io.LimitReader(c, 256)).ReadString('\n')
	if e != nil {
		return "", fmt.Errorf("端口 %d 已占用，无法识别服务，未更改进程", port)
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if line == "" {
		return "", fmt.Errorf("端口 %d 已被未知服务占用", port)
	}
	return line, nil
}

type legacyNode struct {
	path      string
	autostart bool
	stop      func() error
	close     func()
}

// Inspect before claiming an invitation. The caller must defer close even
// when the user declines, the short code expires or the phone disconnects.
func pairingNode(dir string, port int) (*legacyNode, error) {
	banner, err := localBanner(port)
	if err != nil {
		return nil, err
	}
	switch banner {
	case "":
		return nil, nil
	case legacyBanner, sharedBanner:
	default:
		return nil, fmt.Errorf("端口 %d 被其他服务或不兼容节点占用，请检查后重试；未更改任何进程", port)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "host_ed25519"))
	if err != nil {
		return nil, errors.New("没有找到运行中节点对应的主机密钥，未接管")
	}
	key, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		return nil, err
	}
	if err = verifyLocalHost(port, key.PublicKey()); err != nil {
		return nil, err
	}
	if banner == sharedBanner {
		return nil, nil
	}
	return inspectLegacy(dir, port, key.PublicKey())
}

func (old *legacyNode) confirm(in *bufio.Reader, out io.Writer) bool {
	fmt.Fprintf(out, "检测到旧版 one2all：%s\n切换到新版会结束旧节点的所有终端和后台任务，包括已断开的会话。主机密钥和局域网授权会保留。\n", old.path)
	if old.autostart {
		fmt.Fprintln(out, "原有登录自启将在配对成功后切换到新版。")
	}
	fmt.Fprint(out, "请先保存工作。输入 upgrade 同意在授权成功后切换，直接回车取消：")
	line, err := in.ReadString('\n')
	return err == nil && strings.TrimSpace(line) == "upgrade"
}
