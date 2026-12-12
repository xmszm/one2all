package update

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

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
		if e != nil || r.Tag != tc.want || (tc.want != "" && r.Page() != Releases+"/tag/"+tc.want) || (tc.want == "" && r.Page() != "") {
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
		if req.URL.String() != api && req.URL.String() != manifest {
			t.Fatal(req.URL)
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://release-assets.githubusercontent.com/demo.apk"}}, Body: http.NoBody}, nil
	})
	if _, e := Check(context.Background(), "v0.5.1", true); e == nil || calls != 2 {
		t.Fatal("unexpected redirect", calls, e)
	}
	if (Release{Tag: "v1.0.0/../../demo"}).Page() != "" {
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
