package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testRelease(tag string, b []byte) Release {
	return Release{Tag: tag, Size: int64(len(b)), Digest: fmt.Sprintf("%x", sha256.Sum256(b))}
}
func TestChooseRelease(t *testing.T) {
	asset := func(tag string, preview, draft bool, digest string) map[string]any {
		return map[string]any{"tag_name": tag, "prerelease": preview, "draft": draft, "body": "说明", "assets": []any{map[string]any{"name": Release{Tag: tag}.filename(), "digest": digest, "size": 1400, "state": "uploaded", "browser_download_url": "https://other.invalid/pkg"}}}
	}
	good := "sha256:" + strings.Repeat("a", 64)
	raw, _ := json.Marshal([]any{asset("v0.10.0", true, false, good), asset("v9.9.9", false, true, good), asset("v0.6.1", false, false, good), asset("v0.5.1", false, false, good), asset("v0.11.0", false, false, "bad"), asset("v2.0.0/../../bad", false, false, good)})
	for _, tc := range []struct {
		from    string
		preview bool
		want    string
	}{{"v0.5.0", true, "v0.10.0"}, {"v0.5.0", false, "v0.6.1"}, {"v0.10.0", true, ""}, {"v1.0.0", false, ""}} {
		r, e := selectRelease(raw, tc.from, tc.preview)
		if e != nil || r.Tag != tc.want || (tc.want != "" && r.url() != Releases+"/download/"+tc.want+"/"+r.filename()) || (tc.want == "" && r.url() != "") {
			t.Fatal(r, e)
		}
	}
	for _, s := range []string{"v1.100.0", "v00.3.4", "v1.0.0-beta", "1.0.0", "v1.2.3/extra"} {
		if code(s) >= 0 {
			t.Fatal(s)
		}
	}
	if _, err := selectRelease([]byte(`null`), "v1.0.0", true); err == nil {
		t.Fatal("bad response")
	}
}

func TestRejectLegacyPackage(t *testing.T) {
	data := `[{"tag_name":"v0.6.0","assets":[{"name":"one2all-0.6.0-android-arm64.apk","state":"uploaded","digest":"sha256:` + strings.Repeat("a", 64) + `","size":123}]}]`
	r, err := selectRelease([]byte(data), "v0.5.2", true)
	if err != nil || r.Tag != "" {
		t.Fatalf("legacy APK offered to new app: %+v, %v", r, err)
	}
}

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCheckCannotFollowAPKRedirect(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	calls := 0
	http.DefaultTransport = fakeTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != api && req.URL.String() != manifest && req.URL.String() != "https://xmszm.github.io/one2all/updates/android-one2all.json" {
			t.Fatal(req.URL)
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://release-assets.githubusercontent.com/demo.apk"}}, Body: http.NoBody}, nil
	})
	if _, e := Check(context.Background(), "v0.5.1", true); e == nil || calls != 3 {
		t.Fatal("unexpected redirect", calls, e)
	}
	if (Release{Tag: "v1.0.0/../../demo"}).url() != "" {
		t.Fatal("invalid release page")
	}
}

func TestAPIQuotaFallback(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	calls := 0
	http.DefaultTransport = fakeTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		switch req.URL.String() {
		case api:
			return &http.Response{StatusCode: 403, Body: http.NoBody}, nil
		case manifest:
			raw := `[{"tag_name":"v1.0.0","prerelease":true,"assets":[{"name":"io.github.xmszm.one2all-1.0.0-android-arm64.apk","state":"uploaded","digest":"sha256:` + strings.Repeat("a", 64) + `","size":123}]}]`
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
		default:
			t.Fatal("unexpected endpoint")
			return nil, errors.New("unexpected endpoint")
		}
	})
	r, err := Check(context.Background(), "v0.5.0", true)
	if err != nil || r.Tag != "v1.0.0" || calls != 2 {
		t.Fatal(r, err, calls)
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
