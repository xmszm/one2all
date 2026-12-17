package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"one2all/core/distribution"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testRelease(tag string, b []byte) Release {
	return Release{Tag: tag, Size: int64(len(b)), Digest: fmt.Sprintf("%x", sha256.Sum256(b))}
}

func testManifest(t *testing.T, m distribution.Manifest) (body, sig []byte) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	oldKey := distribution.UpdatePublicKey
	distribution.UpdatePublicKey = base64.StdEncoding.EncodeToString(pub)
	t.Cleanup(func() { distribution.UpdatePublicKey = oldKey })
	body, err = json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return body, []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, body)))
}

func serveManifest(t *testing.T, body, sig []byte) {
	t.Helper()
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = fakeTransport(func(req *http.Request) (*http.Response, error) {
		u := req.URL.String()
		if !strings.HasSuffix(u, "/"+distribution.UpdateManifestName) && !strings.HasSuffix(u, "/"+distribution.UpdateSignatureName) {
			t.Fatalf("unexpected endpoint %s", u)
		}
		if strings.HasSuffix(u, distribution.UpdateSignatureName) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(sig))}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
}

func TestCheckSignedManifest(t *testing.T) {
	apk := "io.github.xmszm.one2all-0.10.0-android-arm64.apk"
	m := distribution.Manifest{Tag: "v0.10.0", Notes: "说明", Assets: []distribution.ManifestAsset{
		{Name: apk, Size: 1400, Digest: strings.Repeat("a", 64)},
		{Name: "one2all-windows-amd64.exe", Size: 1400, Digest: strings.Repeat("b", 64)},
	}}
	body, sig := testManifest(t, m)
	serveManifest(t, body, sig)
	check := func(current string, preview bool, want string) {
		t.Helper()
		r, err := Check(context.Background(), current, preview)
		if err != nil || r.Tag != want {
			t.Fatal(r, err)
		}
		if want != "" && (r.url() != Releases+"/download/"+want+"/"+r.filename() || r.Size != 1400) {
			t.Fatal(r)
		}
	}
	check("v0.5.0", true, "v0.10.0")
	check("v0.10.0", true, "")
	check("v1.0.0", true, "")

	beta := distribution.Manifest{Tag: "v0.11.0", Prerelease: true, Notes: "预览", Assets: []distribution.ManifestAsset{{Name: "io.github.xmszm.one2all-0.11.0-android-arm64.apk", Size: 100, Digest: strings.Repeat("c", 64)}}}
	body, sig = testManifest(t, beta)
	serveManifest(t, body, sig)
	check("v0.5.0", false, "")
	if r, err := Check(context.Background(), "v0.5.0", true); err != nil || r.Tag != "v0.11.0" || r.Size != 100 {
		t.Fatal(r, err)
	}
}

func TestCheckRejectsTamperedManifest(t *testing.T) {
	m := distribution.Manifest{Tag: "v0.10.0", Assets: []distribution.ManifestAsset{{Name: "io.github.xmszm.one2all-0.10.0-android-arm64.apk", Size: 100, Digest: strings.Repeat("a", 64)}}}
	body, sig := testManifest(t, m)
	tampered := bytes.Replace(body, []byte("v0.10.0"), []byte("v0.10.1"), 1)
	serveManifest(t, tampered, sig)
	if _, err := Check(context.Background(), "v0.5.0", true); err == nil {
		t.Fatal("tampered manifest accepted")
	}
	if _, err := distribution.VerifyManifest(body, sig); err != nil {
		t.Fatal(err)
	}
}

func TestSaveVerifiedOnly(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	data := bytes.Repeat([]byte("demo"), 200000)
	r := testRelease("v0.5.2", data)
	for _, body := range [][]byte{data[:10], append(bytes.Clone(data), 1), bytes.Repeat([]byte("x"), len(data)), data} {
		http.DefaultTransport = fakeTransport(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}, nil
		})
		dir := t.TempDir()
		last := 0.0
		path, e := Download(t.Context(), r, dir, func(f float64) {
			if f <= last || f > 1 {
				t.Fatal(f)
			}
			last = f
		})
		if !bytes.Equal(body, data) {
			if !errors.Is(e, ErrIntegrity) {
				t.Fatal(e)
			}
			if files, _ := os.ReadDir(dir); len(files) != 0 {
				t.Fatal("unverified file retained")
			}
			continue
		}
		if e != nil || last != 1 || filepath.Ext(path) != ".apk" {
			t.Fatal(e)
		}
		got, _ := os.ReadFile(path)
		if !bytes.Equal(got, data) {
			t.Fatal("wrong data")
		}
	}
}
func TestRedirectPolicy(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	b := []byte("package")
	r := testRelease("v1.2.3", b)
	for _, dest := range []string{"https://release-assets.githubusercontent.com/demo", "http://release-assets.githubusercontent.com/demo", "https://github.com.other.invalid/demo", "https://localhost/demo"} {
		calls := 0
		http.DefaultTransport = fakeTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				if req.URL.String() != r.url() {
					t.Fatal(req.URL)
				}
				return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{dest}}, Body: http.NoBody}, nil
			}
			return &http.Response{StatusCode: 200, ContentLength: int64(len(b)), Body: io.NopCloser(bytes.NewReader(b))}, nil
		})
		_, err := Download(context.Background(), r, t.TempDir(), func(float64) {})
		if strings.HasPrefix(dest, "https://release-assets.") {
			if err != nil || calls != 2 {
				t.Fatal(err, calls)
			}
		} else if err == nil || calls != 1 {
			t.Fatal("unexpected redirect", dest)
		}
	}
}
