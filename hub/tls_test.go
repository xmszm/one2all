package main

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTLSMode(t *testing.T) {
	for _, bad := range []string{"*.example.org", "https://example.org", "127.0.0.1", "localhost", "bad name.test", "a..test"} {
		if _, e := automaticTLS(bad, t.TempDir(), ":443", true); e == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, tc := range []struct {
		listen, cache string
		ok            bool
	}{{":443", "", true}, {":8443", "cache", true}, {":443", "cache", false}} {
		if _, e := automaticTLS("hub.example.org", tc.cache, tc.listen, tc.ok); e == nil {
			t.Fatal(tc)
		}
	}
	cfg, e := automaticTLS("hub.example.org", t.TempDir(), ":443", true)
	if e != nil {
		t.Fatal(e)
	}
	if _, err := cfg.GetCertificate(&tls.ClientHelloInfo{ServerName: "wrong.example.org"}); err == nil {
		t.Fatal("unapproved domain")
	}
}
func TestHealth(t *testing.T) {
	r := httptest.NewRecorder()
	newHub("example").ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/one2all/healthz", nil))
	if r.Code != 200 || r.Body.String() != "one2all-signal-v2\n" {
		t.Fatal(r.Code)
	}
}

func TestRenderAddress(t *testing.T) {
	for _, tc := range [][3]string{{"", "", "10000"}, {"false", "web", "10000"}, {"true", "worker", "10000"}, {"true", "web", "0"}, {"true", "web", "65536"}, {"true", "web", ""}, {"true", "web", ":443"}, {"true", "web", "10000 "}} {
		if addr, err := renderAddress(tc[0], tc[1], tc[2]); err == nil || addr != "" {
			t.Fatal("invalid Render listener", tc)
		}
	}
	if addr, err := renderAddress("true", "web", "10000"); err != nil || addr != "0.0.0.0:10000" {
		t.Fatal(addr, err)
	}
}

func TestRenderHealth(t *testing.T) {
	w := httptest.NewRecorder()
	newRendezvous().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/one2all/healthz", nil))
	if w.Code != 200 || w.Body.String() != "one2all-signal-v3\n" {
		t.Fatal(w.Code, w.Body.String())
	}
}
