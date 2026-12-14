package main

import (
	"bufio"
	"bytes"
	"strings"
	"testing"

	"one2all/core/online"
)

func TestInteractiveCodeIsSingleAuthorization(t *testing.T) {
	var out bytes.Buffer
	in := bufio.NewReader(strings.NewReader("k7m4d9\n"))
	s, e := requestShort(in, &out)
	if e != nil || s.Code != "K7M4D9" || s.Address != online.DefaultHub {
		t.Fatal("interactive code parse")
	}
	ok, start := confirmGrant(in, &out, online.Grant{}, true)
	if !ok || !start || strings.Contains(out.String(), "yes") || !strings.Contains(out.String(), "长期授权") || !strings.Contains(out.String(), "登录自启") {
		t.Fatal("expected consent before code, no extra prompts")
	}
	custom := online.ShortCode{Code: s.Code, Address: "https://example.org"}
	for _, v := range []string{"", "\n", "yes\n", "K7M4D9", custom.Token() + "\n", "K7M4D9;echo\n"} {
		if _, err := requestShort(bufio.NewReader(strings.NewReader(v)), &out); err == nil {
			t.Fatal("unexpected consent")
		}
	}
}
func TestPrefilledCodeStillRequiresLocalConsent(t *testing.T) {
	for _, tc := range []struct {
		line      string
		ok, start bool
	}{{"yes\n", true, true}, {"manual\r\n", true, false}, {"\n", false, false}, {"yes", false, false}, {"no\n", false, false}} {
		var out bytes.Buffer
		ok, start := confirmGrant(bufio.NewReader(strings.NewReader(tc.line)), &out, online.Grant{}, false)
		if ok != tc.ok || start != tc.start || strings.Count(out.String(), "yes") != 1 {
			t.Fatal(tc)
		}
	}
}
