// Package update discovers Android builds in the public one2all GitHub releases.
package update

import (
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
	"strconv"
	"strings"
	"time"
)

const (
	Releases = "https://github.com/xmszm/one2all/releases"
	api      = "https://api.github.com/repos/xmszm/one2all/releases?per_page=50"
	manifest = "https://raw.githubusercontent.com/xmszm/one2all/master/updates/android-one2all.json"
	maxAPK   = 150 << 20
)

var tagRE = regexp.MustCompile(`^v(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]?)\.(0|[1-9][0-9]?)$`)
var ErrIntegrity = errors.New("安装包大小或 SHA-256 不符，已取消更新")

// Mirror MyGo's default versionCode mapping and refuse ambiguous versions.
func code(tag string) int {
	m := tagRE.FindStringSubmatch(tag)
	if m == nil {
		return -1
	}
	v := 0
	for _, p := range m[1:] {
		n, _ := strconv.Atoi(p)
		v = v*100 + n
	}
	return v
}

type Release struct {
	Tag, Notes, Digest string
	Size               int64
	Preview            bool
}

func (r Release) filename() string {
	return "io.github.xmszm.one2all-" + strings.TrimPrefix(r.Tag, "v") + "-android-arm64.apk"
}
func (r Release) url() string {
	if !r.valid() {
		return ""
	}
	return Releases + "/download/" + r.Tag + "/" + r.filename()
}
func (r Release) valid() bool {
	b, err := hex.DecodeString(r.Digest)
	return err == nil && len(b) == sha256.Size && code(r.Tag) > 0 && r.Size > 0 && r.Size <= maxAPK
}

type releaseJSON struct {
	Tag               string `json:"tag_name"`
	Body              string `json:"body"`
	Draft, Prerelease bool
	Assets            []struct {
		Name, Digest, State string
		Size                int64
	}
}

func selectRelease(data []byte, current string, preview bool) (Release, error) {
	var list []releaseJSON
	if err := json.Unmarshal(data, &list); err != nil || list == nil || code(current) < 0 {
		return Release{}, errors.New("无法识别 GitHub 版本信息")
	}
	best := code(current)
	var chosen Release
	for _, entry := range list {
		v := code(entry.Tag)
		if entry.Draft || (!preview && entry.Prerelease) || v <= best {
			continue
		}
		r := Release{Tag: entry.Tag, Preview: entry.Prerelease, Notes: strings.TrimSpace(entry.Body)}
		for _, a := range entry.Assets {
			if a.Name == r.filename() && a.State == "uploaded" && strings.HasPrefix(a.Digest, "sha256:") {
				r.Digest = strings.ToLower(strings.TrimPrefix(a.Digest, "sha256:"))
				r.Size = a.Size
			}
		}
		if r.valid() {
			chosen = r
			best = v
		}
	}
	return chosen, nil
}

// No credentials or device information. Never accept a download URL from the
// release JSON; build it from a validated tag and the fixed repository instead.
func get(ctx context.Context, url string, download bool) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "one2all-android-update")
	if url == api {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	cl := http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if !download || len(via) > 4 || r.URL.Scheme != "https" || r.URL.User != nil || r.URL.Port() != "" {
			return http.ErrUseLastResponse
		}
		switch r.URL.Hostname() {
		case "release-assets.githubusercontent.com", "objects.githubusercontent.com":
			return nil
		}
		return http.ErrUseLastResponse
	}}
	resp, err := cl.Do(req)
	if err != nil {
		return nil, errors.New("无法连接 GitHub，请检查网络后重试")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		if resp.StatusCode == 403 || resp.StatusCode == 429 {
			return nil, errors.New("GitHub 暂时限制访问，请稍后重试")
		}
		return nil, fmt.Errorf("GitHub 请求失败（HTTP %d）", resp.StatusCode)
	}
	return resp, nil
}

// GitHub rate limits unauthenticated API calls on shared IPs. A small,
// post-publication index in the same repository can also announce an update.
func Check(ctx context.Context, current string, preview bool) (Release, error) {
	primary, cancel := context.WithTimeout(ctx, 10*time.Second)
	r, err := checkURL(primary, api, current, preview)
	cancel()
	if err == nil || ctx.Err() != nil {
		return r, err
	}
	backup, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	r, second := checkURL(backup, manifest, current, preview)
	if second != nil {
		return Release{}, err
	}
	return r, nil
}
func checkURL(ctx context.Context, url, current string, preview bool) (Release, error) {
	resp, err := get(ctx, url, false)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Release{}, errors.New("读取版本信息失败")
	}
	return selectRelease(data, current, preview)
}

func Download(ctx context.Context, r Release, dir string, progress func(float64)) (string, error) {
	// Retry only transient reads. Never retry a digest failure or follow an arbitrary URL.
	for attempt := 0; ; attempt++ {
		path, err := download(ctx, r, dir, progress)
		if attempt >= 1 || !errors.Is(err, errInterrupted) || ctx.Err() != nil {
			return path, err
		}
		progress(0)
	}
}

var errInterrupted = errors.New("下载中断，请重试")

func download(ctx context.Context, r Release, dir string, progress func(float64)) (string, error) {
	if !r.valid() {
		return "", ErrIntegrity
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	resp, err := get(ctx, r.url(), true)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.ContentLength >= 0 && resp.ContentLength != r.Size {
		return "", ErrIntegrity
	}
	return save(ctx, r, dir, resp.Body, progress)
}

func save(ctx context.Context, r Release, dir string, body io.Reader, progress func(float64)) (string, error) {
	if !r.valid() || dir == "" {
		return "", ErrIntegrity
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(dir, "download-*.part")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	h := sha256.New()
	w := io.MultiWriter(file, h)
	var written int64
	last := 0
	input := io.LimitReader(body, r.Size+1)
	buf := make([]byte, 64<<10)
	for {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		n, readErr := input.Read(buf)
		if n > 0 {
			if _, err = w.Write(buf[:n]); err != nil {
				return "", err
			}
			written += int64(n)
			if percent := int(written * 100 / r.Size); percent > last && percent < 100 {
				last = percent
				progress(float64(percent) / 100)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", errInterrupted
		}
	}
	if written != r.Size || hex.EncodeToString(h.Sum(nil)) != r.Digest {
		return "", ErrIntegrity
	}
	if err = file.Close(); err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	path := strings.TrimSuffix(file.Name(), ".part") + ".apk"
	if err = os.Rename(file.Name(), path); err != nil {
		return "", err
	}
	progress(1)
	return path, nil
}

// Prune only our own stale private cache entries, not a concurrent download
// or the file Android is reading during a package replacement.
func Prune(dir string, now time.Time) {
	if !filepath.IsAbs(dir) {
		return
	}
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if !strings.HasPrefix(f.Name(), "download-") || !f.Type().IsRegular() {
			continue
		}
		if ext := filepath.Ext(f.Name()); ext != ".apk" && ext != ".part" {
			continue
		}
		if info, e := f.Info(); e == nil && now.Sub(info.ModTime()) > 24*time.Hour {
			os.Remove(filepath.Join(dir, f.Name()))
		}
	}
}
