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
	// Older apps match the original filename exactly, even via the GitHub API.
	return "io.github.xmszm.one2all-" + strings.TrimPrefix(r.Tag, "v") + "-android-arm64.apk"
}

// Page is the human-readable release page. No untrusted URLs or APK links.
func (r Release) Page() string {
	if code(r.Tag) <= 0 {
		return ""
	}
	return Releases + "/tag/" + r.Tag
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

// Only fetch metadata from the two hard-coded origins; reject all redirects.
func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "one2all-android-update")
	if url == api {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	cl := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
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
	resp, err := get(ctx, url)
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
