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
