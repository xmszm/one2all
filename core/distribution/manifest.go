package distribution

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"one2all/core/version"
)

// UpdatePublicKey is the Ed25519 key that signs update-manifest.json.
// The matching private key lives only outside the repository and in CI secrets.
var UpdatePublicKey = "MaCoK2YCcwRgTyLcasSAcKKVkRab9mUhfy2VNOEq4F8="

const (
	UpdateManifestName  = "update-manifest.json"
	UpdateSignatureName = "update-manifest.json.sig"
)

var updateAssetName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

// Manifest lists every release asset with its size and SHA-256. It is signed
// with Ed25519 so clients do not have to trust GitHub API or Pages metadata.
type Manifest struct {
	Tag        string          `json:"tag"`
	Prerelease bool            `json:"prerelease"`
	Notes      string          `json:"notes"`
	Assets     []ManifestAsset `json:"assets"`
}

type ManifestAsset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"sha256"`
}

func manifestSources() []string {
	return []string{
		Raw + UpdateManifestName,
		Pages + UpdateManifestName,
		Releases + "/latest/download/" + UpdateManifestName,
	}
}

func fetchManifestBytes(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "one2all-update")
	req.Header.Set("Accept-Encoding", "identity")
	client := &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return http.ErrUseLastResponse
		}
		if r.URL.Scheme != "https" || r.URL.User != nil {
			return http.ErrUseLastResponse
		}
		switch r.URL.Host {
		case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
			return nil
		}
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errInterrupted
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("更新签名清单请求失败")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, ErrIntegrity
	}
	return data, nil
}

// VerifyManifest checks the detached Ed25519 signature and the manifest fields.
func VerifyManifest(data, signature []byte) (Manifest, error) {
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(UpdatePublicKey))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return Manifest{}, ErrIntegrity
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signature)))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return Manifest{}, ErrIntegrity
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), data, sig) {
		return Manifest{}, ErrIntegrity
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, ErrIntegrity
	}
	if version.Number(m.Tag) <= 0 || len(m.Assets) == 0 || len(m.Assets) > 128 {
		return Manifest{}, ErrIntegrity
	}
	seen := map[string]bool{}
	for _, a := range m.Assets {
		if !updateAssetName.MatchString(a.Name) || a.Name == UpdateManifestName || a.Name == UpdateSignatureName || seen[a.Name] {
			return Manifest{}, ErrIntegrity
		}
		seen[a.Name] = true
		digest, err := hex.DecodeString(a.Digest)
		if err != nil || len(digest) != 32 || a.Size <= 0 || a.Size > 150<<20 {
			return Manifest{}, ErrIntegrity
		}
	}
	return m, nil
}

// FetchManifest returns the first signed manifest that verifies from the
// GitHub raw copy, GitHub Pages or the latest Release asset.
func FetchManifest(parent context.Context) (Manifest, error) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	type result struct {
		manifest Manifest
		err      error
	}
	sources := manifestSources()
	results := make(chan result, len(sources))
	for _, base := range sources {
		base := base
		go func() {
			data, err := fetchManifestBytes(ctx, base, 1<<20)
			if err != nil {
				results <- result{Manifest{}, err}
				return
			}
			sigURL := strings.TrimSuffix(base, UpdateManifestName) + UpdateSignatureName
			sig, err := fetchManifestBytes(ctx, sigURL, 4096)
			if err != nil {
				results <- result{Manifest{}, err}
				return
			}
			m, err := VerifyManifest(data, sig)
			results <- result{m, err}
		}()
	}
	for range sources {
		select {
		case <-ctx.Done():
			return Manifest{}, errors.New("检查更新超时，请检查网络后重试")
		case r := <-results:
			if r.err == nil {
				return r.manifest, nil
			}
		}
	}
	return Manifest{}, errors.New("无法获取已签名的版本信息，请检查网络后重试")
}
