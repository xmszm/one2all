// Package distribution downloads public one2all assets. The optional mirror
// is never used as a source of versions, file names or trusted checksums.
package distribution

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
	"strings"
	"time"
)

const (
	Releases   = "https://github.com/xmszm/one2all/releases"
	repoAPI    = "https://api.github.com/repos/xmszm/one2all/releases"
	API        = repoAPI + "?per_page=50"
	Raw        = "https://raw.githubusercontent.com/xmszm/one2all/master/updates/"
	Pages      = "https://xmszm.github.io/one2all/updates/"
	mirrorBase = "https://gh-proxy.com/"
)

var ErrIntegrity = errors.New("更新包大小、分段或 SHA-256 不符，已拒绝更新")
var errInterrupted = errors.New("下载中断，请重试")
var assetPath = regexp.MustCompile(`^v[0-9]{1,5}\.[0-9]{1,2}\.[0-9]{1,2}/[a-zA-Z0-9][a-zA-Z0-9._-]{1,128}$`)

func request(ctx context.Context, url string, asset bool, byteRange string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "one2all-update")
	if asset {
		req.Header.Set("Accept-Encoding", "identity")
		if strings.HasPrefix(url, repoAPI+"/assets/") {
			req.Header.Set("Accept", "application/octet-stream")
		}
		if byteRange != "" {
			req.Header.Set("Range", byteRange)
		}
	} else if strings.HasPrefix(url, repoAPI) {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	client := http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if asset && len(via) <= 4 && r.URL.Scheme == "https" && r.URL.User == nil && (r.URL.Host == "release-assets.githubusercontent.com" || r.URL.Host == "objects.githubusercontent.com") {
			return nil
		}
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errInterrupted
	}
	if resp.StatusCode == 200 || asset && resp.StatusCode == 206 {
		return resp, nil
	}
	resp.Body.Close()
	if asset && (resp.StatusCode == 403 || resp.StatusCode == 404) || resp.StatusCode >= 500 || resp.StatusCode == 429 || resp.StatusCode == 408 {
		return nil, errInterrupted
	}
	return nil, fmt.Errorf("更新请求失败（HTTP %d）", resp.StatusCode)
}

// Do not block on a slow API before trying the much smaller project index.
// A valid API response normally wins without any additional requests.
func Metadata[T any](parent context.Context, index string, parse func([]byte) (T, error)) (T, error) {
	var zero T
	if index != "android-one2all.json" && index != "nodes.json" {
		return zero, ErrIntegrity
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	sources := []string{API, Raw + index, Pages + index}
	type result struct {
		value T
		err   error
	}
	results := make(chan result, len(sources))
	run := func(url string) {
		resp, err := request(ctx, url, false, "")
		if err != nil {
			results <- result{zero, err}
			return
		}
		defer resp.Body.Close()
		data, e := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
		if e != nil || len(data) > 4<<20 {
			results <- result{zero, ErrIntegrity}
			return
		}
		v, e := parse(data)
		results <- result{v, e}
	}
	timer := time.NewTimer(1500 * time.Millisecond)
	defer timer.Stop()
	go run(sources[0])
	sent, pending := 1, 1
	for pending > 0 {
		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case r := <-results:
			if r.err == nil {
				return r.value, nil
			}
			pending--
		case <-timer.C:
		}
		if sent < len(sources) {
			go run(sources[sent])
			sent++
			pending++
			timer.Reset(1500 * time.Millisecond)
		}
	}
	return zero, errors.New("无法获取版本信息，请检查网络后重试")
}

type Asset struct {
	Tag, Name, Digest string
	Size              int64
}

// github.com and api.github.com can have very different routes. Look up the
// exact tag on the official API, never follow a URL supplied by release JSON.
// Even when the tag came from a cached index the two sources must agree.
func (a Asset) apiDownload(parent context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	resp, e := request(ctx, repoAPI+"/tags/"+a.Tag, false, "")
	if e != nil {
		return "", e
	}
	defer resp.Body.Close()
	var release struct {
		Tag    string `json:"tag_name"`
		Draft  bool
		Assets []struct {
			ID, Size            int64
			Name, State, Digest string
		}
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if e != nil || len(b) > 1<<20 || json.Unmarshal(b, &release) != nil {
		return "", errInterrupted
	}
	if release.Draft || release.Tag != a.Tag {
		return "", ErrIntegrity
	}
	for _, asset := range release.Assets {
		if asset.Name != a.Name {
			continue
		}
		if asset.State != "uploaded" || asset.ID <= 0 || asset.Size != a.Size || asset.Digest != "sha256:"+a.Digest {
			return "", ErrIntegrity
		}
		return fmt.Sprintf("%s/assets/%d", repoAPI, asset.ID), nil
	}
	return "", errInterrupted
}

// Fetch resumes only in an app-private cache, keyed by the official digest.
// An interrupted file never receives an executable name before verification.
func (a Asset) Fetch(parent context.Context, dir string, accelerate bool, progress func(float64)) (string, error) {
	digest, e := hex.DecodeString(a.Digest)
	if e != nil || len(digest) != sha256.Size || a.Size <= 0 || a.Size > 150<<20 || !assetPath.MatchString(a.Tag+"/"+a.Name) || !filepath.IsAbs(dir) {
		return "", ErrIntegrity
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	url := Releases + "/download/" + a.Tag + "/" + a.Name
	ctx, cancel := context.WithTimeout(parent, 12*time.Minute)
	defer cancel()
	path := filepath.Join(dir, "download-"+a.Digest+".part")
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return "", e
	}
	defer f.Close()
	discard := func() (string, error) { f.Close(); os.Remove(path); return "", ErrIntegrity }
	if progress == nil {
		progress = func(float64) {}
	}
	// Prefer the normal release URL. After a transport failure, change route
	// instead of repeatedly dialing the same unreachable domain. A partial
	// transfer on the API path should resume on that path.
	alternate := ""
	for attempt := 0; ; {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		offset, e := f.Seek(0, io.SeekEnd)
		if e != nil {
			return "", e
		}
		if offset > a.Size {
			return discard()
		}
		if offset == a.Size {
			break
		}
		target := url
		if alternate != "" {
			target = alternate
		} else if accelerate && attempt != 1 {
			target = mirrorBase + url
		}
		err := a.transfer(ctx, target, f, offset, progress)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err == nil {
			attempt = 0
			continue
		}
		if errors.Is(err, ErrIntegrity) {
			return discard()
		}
		if !errors.Is(err, errInterrupted) && !(accelerate && attempt < 2) {
			return "", err
		}
		if written, e := f.Seek(0, io.SeekEnd); e == nil && written >= offset+(256<<10) {
			attempt = 0
		}
		if attempt == 2 {
			return "", err
		}
		if target == url && errors.Is(err, errInterrupted) {
			other, lookup := a.apiDownload(ctx)
			if errors.Is(lookup, ErrIntegrity) {
				return discard()
			}
			if lookup == nil {
				alternate = other
			}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 250 * time.Millisecond):
			attempt++
		}
	}
	if _, e = f.Seek(0, io.SeekStart); e != nil {
		return "", e
	}
	hash := sha256.New()
	n, e := io.Copy(hash, io.LimitReader(f, a.Size+1))
	if e != nil {
		return "", e
	}
	if n != a.Size || hex.EncodeToString(hash.Sum(nil)) != a.Digest {
		return discard()
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if e = f.Close(); e != nil {
		return "", e
	}
	progress(1)
	return path, nil
}
func (a Asset) transfer(parent context.Context, url string, f *os.File, offset int64, progress func(float64)) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	wait := 18 * time.Second
	if strings.HasPrefix(url, Releases+"/") {
		wait = 6 * time.Second
	}
	idle := time.AfterFunc(wait, cancel)
	defer idle.Stop()
	// Bound requests on the fallback route. Long-lived downloads can stall
	// mid-response even when the API and the CDN both answer promptly.
	end := a.Size
	byteRange := ""
	if strings.HasPrefix(url, repoAPI+"/assets/") && a.Size-offset > 2<<20 {
		end = offset + (2 << 20)
		byteRange = fmt.Sprintf("bytes=%d-%d", offset, end-1)
	} else if offset > 0 {
		byteRange = fmt.Sprintf("bytes=%d-", offset)
	}
	resp, e := request(ctx, url, true, byteRange)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	idle.Reset(18 * time.Second)
	if resp.StatusCode == 206 {
		if resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", offset, end-1, a.Size) {
			return ErrIntegrity
		}
	} else {
		end = a.Size
		if offset > 0 {
			// A server that ignores Range sent a complete file. Never append it.
			if e = f.Truncate(0); e != nil {
				return e
			}
			if _, e = f.Seek(0, io.SeekStart); e != nil {
				return e
			}
			offset = 0
			progress(0)
		}
	}
	if resp.ContentLength >= 0 && resp.ContentLength != end-offset {
		return ErrIntegrity
	}
	last := offset * 100 / a.Size
	if offset > 0 {
		progress(float64(offset) / float64(a.Size))
	}
	input := io.LimitReader(resp.Body, end-offset+1)
	buf := make([]byte, 64<<10)
	for {
		if ctx.Err() != nil {
			return errInterrupted
		}
		n, readErr := input.Read(buf)
		if n > 0 {
			idle.Reset(18 * time.Second)
			offset += int64(n)
			if offset > end {
				return ErrIntegrity
			}
			if _, e = f.Write(buf[:n]); e != nil {
				return e
			}
			if p := offset * 100 / a.Size; p > last && p < 100 {
				progress(float64(p) / 100)
				last = p
			}
		}
		if readErr == io.EOF && offset == end {
			return nil
		}
		if readErr != nil {
			return errInterrupted
		}
	}
}
