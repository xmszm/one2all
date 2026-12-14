package online

import (
	"strings"
	"testing"
)

func TestShortCodes(t *testing.T) {
	for _, addr := range []string{DefaultHub, "https://example.org:8443"} {
		for range 100 {
			s := freshShort(addr)
			if got, e := ParseShort(s.Token()); e != nil || s != got {
				t.Fatal("code did not round trip")
			}
		}
	}
	s, e := ParseShort("k7m4d9")
	if e != nil || s.Token() != "K7M4D9" {
		t.Fatal("case")
	}
	other, _ := ParseShort("K7WWWW")
	if s.route(true).route.Locator() != other.route(false).route.Locator() {
		t.Fatal("route leaks private portion")
	}
	for _, bad := range []string{"", "OOOOOO", "K7M4D0", "K7M4D9;", "K7M4D9.", "K7M4D9." + encoding.EncodeToString([]byte("http://example.org")), "K7M4D9." + encoding.EncodeToString([]byte(DefaultHub)), strings.Repeat("a", 500)} {
		if _, e := ParseShort(bad); e == nil {
			t.Fatal("invalid code")
		}
	}
}
