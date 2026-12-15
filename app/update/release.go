// Package update discovers Android builds in the public one2all GitHub releases.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"one2all/core/distribution"
)

const (
	Releases = distribution.Releases
	api      = distribution.API
	manifest = distribution.Raw + "android-one2all.json"
	maxAPK   = 150 << 20
)

var tagRE = regexp.MustCompile(`^v(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]?)\.(0|[1-9][0-9]?)$`)
var ErrIntegrity = distribution.ErrIntegrity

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

func Check(ctx context.Context, current string, preview bool) (Release, error) {
	return distribution.Metadata(ctx, "android-one2all.json", func(data []byte) (Release, error) { return selectRelease(data, current, preview) })
}

var downloadMu sync.Mutex

func Download(ctx context.Context, r Release, dir string, progress func(float64)) (string, error) {
	return DownloadVia(ctx, r, dir, false, progress)
}
func DownloadVia(ctx context.Context, r Release, dir string, accelerate bool, progress func(float64)) (string, error) {
	if !r.valid() {
		return "", ErrIntegrity
	}
	downloadMu.Lock()
	defer downloadMu.Unlock()
	asset := distribution.Asset{Tag: r.Tag, Name: r.filename(), Digest: r.Digest, Size: r.Size}
	path, e := asset.Fetch(ctx, dir, accelerate, progress)
	if e != nil {
		return "", e
	}
	// Give each verified download a fresh URI; a canceled callback may still
	// be cleaning up a previous installation attempt for this version.
	dest, e := os.CreateTemp(dir, "download-*.apk")
	if e != nil {
		return "", e
	}
	dest.Close()
	if e = os.Rename(path, dest.Name()); e != nil {
		os.Remove(dest.Name())
		return "", e
	}
	return dest.Name(), nil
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
