// Package update discovers Android builds in the public one2all GitHub releases.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"one2all/core/distribution"
	"one2all/core/version"
)

const (
	Releases = distribution.Releases
	maxAPK   = 150 << 20
)

var ErrIntegrity = distribution.ErrIntegrity

// Mirror MyGo's default versionCode mapping and refuse ambiguous versions.
func code(tag string) int { return version.Number(tag) }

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

// Check reads the Ed25519-signed release manifest and returns the Android
// APK entry when it is newer than current and allowed by the preview setting.
func Check(ctx context.Context, current string, preview bool) (Release, error) {
	if code(current) < 0 {
		return Release{}, errors.New("无法识别当前版本")
	}
	m, err := distribution.FetchManifest(ctx)
	if err != nil {
		return Release{}, err
	}
	if m.Prerelease && !preview || code(m.Tag) <= code(current) {
		return Release{}, nil
	}
	want := Release{Tag: m.Tag}.filename()
	for _, a := range m.Assets {
		if a.Name != want {
			continue
		}
		r := Release{Tag: m.Tag, Notes: strings.TrimSpace(m.Notes), Digest: strings.ToLower(a.Digest), Size: a.Size, Preview: m.Prerelease}
		if !r.valid() {
			return Release{}, ErrIntegrity
		}
		return r, nil
	}
	return Release{}, nil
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
