package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"one2all/core/version"
)

const releaseAPI = "https://api.github.com/repos/xmszm/one2all/releases?per_page=50"
const nodeIndex = "https://raw.githubusercontent.com/xmszm/one2all/master/updates/nodes.json"

var releasePattern = regexp.MustCompile(`^v(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]?)\.(0|[1-9][0-9]?)$`)

func releaseNumber(s string) int {
	m := releasePattern.FindStringSubmatch(s)
	if m == nil {
		return -1
	}
	v := 0
	for _, part := range m[1:] {
		n, _ := strconv.Atoi(part)
		v = v*100 + n
	}
	return v
}

type nodeAsset struct {
	Name, Digest, State string
	Size                int64
}
type nodeRelease struct {
	Tag    string `json:"tag_name"`
	Draft  bool
	Assets []nodeAsset
}

func assetName() string {
	name := "one2all-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}
func latestNode(items []nodeRelease) (string, nodeAsset, error) {
	var asset nodeAsset
	best := ""
	for _, item := range items {
		if item.Draft || releaseNumber(item.Tag) <= releaseNumber(best) {
			continue
		}
		for _, a := range item.Assets {
			if a.Name != assetName() || a.State != "uploaded" {
				continue
			}
			best, asset = item.Tag, a
		}
	}
	if best == "" {
		return "", nodeAsset{}, errors.New("没有找到适合本机的版本")
	}
	digest, ok := strings.CutPrefix(asset.Digest, "sha256:")
	b, err := hex.DecodeString(digest)
	if !ok || err != nil || len(b) != sha256.Size || asset.Size <= 0 || asset.Size > 128<<20 {
		return "", nodeAsset{}, errors.New("版本校验信息无效")
	}
	return best, asset, nil
}
func fetchRelease(ctx context.Context, url string, asset bool) (io.ReadCloser, error) {
	client := http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if asset && len(via) <= 4 && r.URL.Scheme == "https" && r.URL.User == nil && (r.URL.Host == "release-assets.githubusercontent.com" || r.URL.Host == "objects.githubusercontent.com") {
			return nil
		}
		return http.ErrUseLastResponse
	}}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("无法连接 GitHub")
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, fmt.Errorf("获取更新失败 (HTTP %d)", resp.StatusCode)
	}
	return resp.Body, nil
}
func nodeMetadata(url string) (string, nodeAsset, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	r, err := fetchRelease(ctx, url, false)
	if err != nil {
		return "", nodeAsset{}, err
	}
	defer r.Close()
	var items []nodeRelease
	if json.NewDecoder(io.LimitReader(r, 4<<20)).Decode(&items) != nil {
		return "", nodeAsset{}, errors.New("更新索引无效")
	}
	return latestNode(items)
}

// Only replace an explicitly confirmed, idle executable. Leave the previous
// version available and never signal the daemon or rewrite startup settings.
func installNode(path string, asset nodeAsset, r io.Reader, active func() bool, versioned bool) error {
	old := path + ".previous"
	if _, e := os.Lstat(old); !errors.Is(e, os.ErrNotExist) {
		return fmt.Errorf("请先移走上一次的备份：%s", old)
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".one2all-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, asset.Size+1))
	if e != nil {
		return errors.New("下载中断，未更改当前版本")
	}
	if n != asset.Size || asset.Digest != "sha256:"+hex.EncodeToString(h.Sum(nil)) {
		return errors.New("下载大小或 SHA-256 不符，未更改当前版本")
	}
	if e = f.Chmod(0755); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if active() {
		return errRunning
	}
	if versioned {
		return os.Link(f.Name(), path)
	}
	if e = os.Rename(path, old); e != nil {
		return e
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return errors.Join(e, os.Rename(old, path))
	}
	return nil
}

var errRunning = errors.New("节点或看门狗正在运行。请先保存终端任务并用原程序停止节点，再更新；不会自动结束会话")

func nodeActive() bool {
	for _, file := range []string{"node.pid", "daemon.pid"} {
		p, e := pidFile(file)
		if e != nil {
			return true
		}
		raw, e := os.ReadFile(p)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil {
			return true
		}
		pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
		if pid > 0 && isOne2all(pid) {
			return true
		}
	}
	return nodeRunning(2222)
}
func runUpdate(args []string) error {
	if len(args) > 1 || len(args) == 1 && args[0] != "--check" {
		return errors.New("用法：one2all update [--check]")
	}
	tag, a, e := nodeMetadata(releaseAPI)
	if e != nil {
		tag, a, e = nodeMetadata(nodeIndex)
	}
	if e != nil {
		return e
	}
	if releaseNumber(tag) <= releaseNumber(version.Tag) {
		fmt.Println("已是最新版本", version.Tag)
		return nil
	}
	fmt.Printf("one2all %s → %s (%s，含预览版)\n", version.Tag, tag, a.Name)
	if len(args) != 0 {
		return nil
	}
	if nodeActive() {
		return errRunning
	}
	path, e := os.Executable()
	if e != nil {
		return e
	}
	path, e = filepath.EvalSymlinks(path)
	if e != nil {
		return e
	}
	// Release installers address binaries by version and pin their hashes. Never
	// replace a file under an old version's name, or break future integrity checks.
	versioned := releaseNumber(filepath.Base(filepath.Dir(path))) > 0
	if versioned {
		path = filepath.Join(filepath.Dir(filepath.Dir(path)), tag, filepath.Base(path))
	}
	fmt.Printf("安装到 %s，保留旧版，不自动重启。输入 yes 继续：", path)
	line, e := bufio.NewReader(os.Stdin).ReadString('\n')
	if e != nil || strings.TrimSpace(line) != "yes" {
		return errors.New("更新已取消")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	r, e := fetchRelease(ctx, "https://github.com/xmszm/one2all/releases/download/"+tag+"/"+a.Name, true)
	if e != nil {
		return e
	}
	defer r.Close()
	if versioned {
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return e
		}
	}
	if e = installNode(path, a, r, nodeActive, versioned); e != nil {
		return e
	}
	fmt.Println("已校验并安装", tag, path)
	if versioned {
		fmt.Println("请使用新路径启动。如配置了 PATH 或自启，请一并切换至新路径。")
	}
	return nil
}
