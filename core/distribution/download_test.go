package distribution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fake func(*http.Request) (*http.Response, error)

func (f fake) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func transport(t *testing.T, f fake) {
	old := http.DefaultTransport
	http.DefaultTransport = f
	t.Cleanup(func() { http.DefaultTransport = old })
}
func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, ContentLength: int64(len(body)), Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
func fixture(b []byte) Asset {
	return Asset{Tag: "v1.0.0", Name: "one2all-linux-amd64", Size: int64(len(b)), Digest: fmt.Sprintf("%x", sha256.Sum256(b))}
}
func TestResumeAndFailClosed(t *testing.T) {
	for _, mode := range []string{"resume", "ignored", "bad-range", "tamper"} {
		t.Run(mode, func(t *testing.T) {
			data := []byte("one2all verified fixture")
			a := fixture(data)
			dir := t.TempDir()
			part := filepath.Join(dir, "download-"+a.Digest+".part")
			if e := os.WriteFile(part, data[:5], 0600); e != nil {
				t.Fatal(e)
			}
			calls := 0
			transport(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Header.Get("Range") != "bytes=5-" || r.URL.Host != "github.com" || r.Header.Get("Accept-Encoding") != "identity" {
					t.Error("unexpected resume request")
				}
				if mode == "ignored" {
					return response(200, string(data)), nil
				}
				resp := response(206, string(data[5:]))
				resp.Header.Set("Content-Range", fmt.Sprintf("bytes 5-%d/%d", a.Size-1, a.Size))
				if mode == "bad-range" {
					resp.Header.Set("Content-Range", "bytes 1-2/3")
				}
				if mode == "tamper" {
					resp.Body = io.NopCloser(strings.NewReader(strings.Repeat("X", len(data)-5)))
				}
				return resp, nil
			})
			path, err := a.Fetch(t.Context(), dir, false, nil)
			if calls != 1 {
				t.Fatal(calls)
			}
			if mode == "tamper" || mode == "bad-range" {
				if !errors.Is(err, ErrIntegrity) {
					t.Fatal("accepted invalid data", err)
				}
				if _, err = os.Stat(part); !os.IsNotExist(err) {
					t.Fatal("retained bad part")
				}
				return
			}
			got, e := os.ReadFile(path)
			if err != nil || e != nil || !bytes.Equal(got, data) {
				t.Fatal("wrong resumed contents", err, e)
			}
		})
	}
}
func TestMirrorOptInAndFallback(t *testing.T) {
	a := fixture([]byte("verified"))
	calls := 0
	transport(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.URL.RawQuery != "" {
			t.Error("unexpected credentials")
		}
		if calls == 1 {
			if r.URL.Host != "gh-proxy.com" {
				t.Error("mirror not tried")
			}
			resp := response(200, "ver")
			resp.ContentLength = 8
			return resp, nil
		}
		if r.URL.Host != "github.com" || r.Header.Get("Range") != "bytes=3-" {
			t.Error("did not resume at origin")
		}
		resp := response(206, "ified")
		resp.Header.Set("Content-Range", "bytes 3-7/8")
		return resp, nil
	})
	if _, err := a.Fetch(t.Context(), t.TempDir(), true, nil); err != nil || calls != 2 {
		t.Fatal(err, calls)
	}
}
func TestCancelAndResume(t *testing.T) {
	b := bytes.Repeat([]byte{'x'}, 200000)
	a := fixture(b)
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	transport(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return response(200, string(b)), nil
		}
		if r.Header.Get("Range") != "bytes=65536-" {
			t.Error(r.Header.Get("Range"))
		}
		resp := response(206, string(b[65536:]))
		resp.Header.Set("Content-Range", "bytes 65536-199999/200000")
		return resp, nil
	})
	if _, e := a.Fetch(ctx, dir, false, func(float64) { cancel() }); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if _, e := a.Fetch(t.Context(), dir, false, nil); e != nil || calls != 2 {
		t.Fatal(e, calls)
	}
}
func TestSlowAPIDoesNotBlockIndex(t *testing.T) {
	released := make(chan struct{})
	transport(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case API:
			<-r.Context().Done()
			close(released)
			return nil, r.Context().Err()
		case Raw + "nodes.json":
			return response(503, ""), nil
		case Pages + "nodes.json":
			return response(200, "data"), nil
		}
		return nil, errors.New("untrusted source")
	})
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	s, e := Metadata(ctx, "nodes.json", func(raw []byte) (string, error) { return string(raw), nil })
	if e != nil || s != "data" {
		t.Fatal(s, e)
	}
	select {
	case <-released:
	case <-ctx.Done():
		t.Fatal("leaked API request")
	}
}
