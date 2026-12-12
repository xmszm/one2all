package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// configDir 是针保存主机密钥和已允许公钥的目录：
// $ONE2ALL_HOME，或系统配置目录下的 one2all（Windows 上是 %AppData%\one2all）。
func configDir() (string, error) {
	if d := os.Getenv("ONE2ALL_HOME"); d != "" {
		return d, os.MkdirAll(d, 0o700)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	d := filepath.Join(base, "one2all")
	return d, os.MkdirAll(d, 0o700)
}

// loadHostKey 读取主机密钥，第一次运行时生成。指纹不变，客户端才不会报主机变了。
func loadHostKey(dir string) (ssh.Signer, error) {
	path := filepath.Join(dir, "host_ed25519")
	if b, err := os.ReadFile(path); err == nil {
		return ssh.ParsePrivateKey(b)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	block, err := ssh.MarshalPrivateKey(priv, "one2all host key")
	if err != nil {
		return nil, err
	}
	b := pem.EncodeToMemory(block)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return nil, err
	}
	return ssh.ParsePrivateKey(b)
}

// keyStore 是已允许的客户端公钥，文件改了就重新读，不用重启针。
type keyStore struct {
	path    string
	mu      sync.Mutex
	modTime time.Time
	size    int64
	keys    map[string]string // 指纹 → 备注
}

func (k *keyStore) allowed(pub ssh.PublicKey) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	fi, err := os.Stat(k.path)
	if err != nil {
		return false
	}
	if k.keys == nil || !fi.ModTime().Equal(k.modTime) || fi.Size() != k.size {
		keys, err := readAuthorized(k.path)
		if err != nil {
			return false
		}
		k.keys, k.modTime, k.size = keys, fi.ModTime(), fi.Size()
	}
	_, ok := k.keys[ssh.FingerprintSHA256(pub)]
	return ok
}

func readAuthorized(path string) (map[string]string, error) {
	keys := map[string]string{}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return keys, nil
	}
	if err != nil {
		return nil, err
	}
	for len(b) > 0 {
		pub, comment, _, rest, err := ssh.ParseAuthorizedKey(b)
		if err != nil {
			break
		}
		keys[ssh.FingerprintSHA256(pub)] = comment
		b = rest
	}
	return keys, nil
}

func runKey(args []string) error {
	dir, err := configDir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "authorized_keys")
	if len(args) == 0 {
		args = []string{"list"}
	}
	switch args[0] {
	case "list":
		keys, err := readAuthorized(path)
		if err != nil {
			return err
		}
		if len(keys) == 0 {
			fmt.Println("还没有允许任何公钥。用 one2all key add <公钥文件> 添加。")
			return nil
		}
		for fp, c := range keys {
			fmt.Println(fp, c)
		}
		return nil
	case "add":
		if len(args) < 2 {
			return errors.New("用法: one2all key add <公钥文件|公钥内容>")
		}
		text := strings.Join(args[1:], " ")
		if b, err := os.ReadFile(args[1]); err == nil {
			text = string(b)
		}
		pub, comment, _, _, err := ssh.ParseAuthorizedKey([]byte(text))
		if err != nil {
			return fmt.Errorf("不是有效的 SSH 公钥: %w", err)
		}
		keys, err := readAuthorized(path)
		if err != nil {
			return err
		}
		fp := ssh.FingerprintSHA256(pub)
		if _, ok := keys[fp]; ok {
			fmt.Println("已经允许过:", fp)
			return nil
		}
		line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
		if comment != "" {
			line += " " + comment
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		if _, err := fmt.Fprintln(f, line); err != nil {
			return err
		}
		fmt.Println("已允许:", fp, comment)
		return nil
	}
	return fmt.Errorf("未知子命令 %q（可用: add, list）", args[0])
}

func printInfo() error {
	dir, err := configDir()
	if err != nil {
		return err
	}
	signer, err := loadHostKey(dir)
	if err != nil {
		return err
	}
	keys, _ := readAuthorized(filepath.Join(dir, "authorized_keys"))
	sh, err := resolveShell("")
	if err != nil {
		sh = "（找不到: " + err.Error() + "）"
	}
	fmt.Printf("配置目录   %s\n主机指纹   %s\n已允许公钥 %d 个\n默认 shell %s\n",
		dir, ssh.FingerprintSHA256(signer.PublicKey()), len(keys), sh)
	return nil
}
