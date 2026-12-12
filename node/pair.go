package main

import (
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"math/big"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// pairing 是限时的配对码：手机第一次连进来时把它当密码输入，
// 针就记住手机这次带来的公钥，以后用公钥直接登录。
type pairing struct {
	mu      sync.Mutex
	code    string
	expires time.Time
	fails   int
	offered map[string]ssh.PublicKey // SSH 会话 ID → 这次连接带来的公钥
	path    string
}

func newPairing(path string, ttl time.Duration) (*pairing, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return nil, err
	}
	return &pairing{
		code: fmt.Sprintf("%06d", n.Int64()), expires: time.Now().Add(ttl),
		offered: map[string]ssh.PublicKey{}, path: path,
	}, nil
}

func (p *pairing) open() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.code != "" && time.Now().Before(p.expires)
}

func (p *pairing) offer(sid []byte, key ssh.PublicKey) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.offered) > 1000 {
		p.offered = map[string]ssh.PublicKey{}
	}
	p.offered[string(sid)] = key
}

func (p *pairing) login(meta ssh.ConnMetadata, code string) (*ssh.Permissions, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.code == "" || time.Now().After(p.expires) {
		return nil, errors.New("pairing closed")
	}
	if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(code)), []byte(p.code)) != 1 {
		p.fails++
		log.Printf("配对码错误（%s，第 %d 次）", meta.RemoteAddr(), p.fails)
		if p.fails >= 5 {
			p.code = ""
			log.Printf("配对码连续错 5 次，配对已关闭。重新运行 one2all node -pair 获取新配对码")
		}
		return nil, errors.New("wrong pairing code")
	}
	sid := string(meta.SessionID())
	key := p.offered[sid]
	delete(p.offered, sid)
	perms := &ssh.Permissions{Extensions: map[string]string{"fp": "pairing-code"}}
	if key == nil {
		log.Printf("%s 用配对码登录，但没带公钥：这次放行，下次还要配对码。手机上先运行 ssh-keygen -t ed25519 再连，就能被记住", meta.RemoteAddr())
		return perms, nil
	}
	fp := ssh.FingerprintSHA256(key)
	if err := appendKey(p.path, key, "paired-"+time.Now().Format("20060102-150405")); err != nil {
		log.Printf("记住公钥失败: %v", err)
		return perms, nil
	}
	perms.Extensions["fp"] = fp
	log.Printf("配对成功：%s 的公钥 %s 已记住，下次不用配对码", meta.RemoteAddr(), fp)
	return perms, nil
}

func appendKey(path string, key ssh.PublicKey, comment string) error {
	keys, err := readAuthorized(path)
	if err != nil {
		return err
	}
	if _, ok := keys[ssh.FingerprintSHA256(key)]; ok {
		return nil
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) + " " + comment
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(f, line); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
