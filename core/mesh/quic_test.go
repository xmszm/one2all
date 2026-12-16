package mesh

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"one2all/core/online"
)

func TestNegotiatedTransports(t *testing.T) {
	for _, tc := range []struct {
		name           string
		client, server bool
	}{{"both", true, true}, {"old-host", true, false}, {"old-phone", false, true}, {"legacy", false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 8*time.Second)
			defer stop()
			cli := Options{LoopbackOnly: true, IPv4Only: true, PreferQUIC: tc.client}
			srv := Options{LoopbackOnly: true, IPv4Only: true, PreferQUIC: tc.server}
			type result struct {
				c net.Conn
				e error
			}
			out := make(chan result, 1)
			sent := make(chan string, 1)
			calls := 0
			c, e := cli.Dial(ctx, func(wait context.Context, offer string) (string, error) {
				calls++
				if strings.Contains(offer, quicAttribute) != tc.client {
					t.Fatal("unexpected offer")
				}
				go func() {
					conn, err := srv.Answer(ctx, offer, func(s string) error { sent <- s; return nil })
					out <- result{conn, err}
				}()
				select {
				case a := <-sent:
					return a, nil
				case v := <-out:
					return "", v.e
				case <-wait.Done():
					return "", wait.Err()
				}
			})
			if e != nil {
				t.Fatal(e)
			}
			defer c.Close()
			var host net.Conn
			select {
			case got := <-out:
				if got.e != nil {
					t.Fatal(got.e)
				}
				host = got.c
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			defer host.Close()
			stop()
			for _, p := range []net.Conn{c, host} {
				if calls != 1 || IsQUIC(p.RemoteAddr()) != (tc.client && tc.server) || p.RemoteAddr().Network() != Network || p.RemoteAddr().String() != "peer" {
					t.Fatal("wrong route")
				}
				p.SetDeadline(time.Now().Add(4 * time.Second))
			}
			for _, pair := range [][2]net.Conn{{c, host}, {host, c}} {
				payload := make([]byte, 256<<10)
				rand.Read(payload)
				write := make(chan error, 1)
				go func() { _, e := pair[0].Write(payload); write <- e }()
				b := make([]byte, len(payload))
				if _, e = io.ReadFull(pair[1], b); e != nil || !bytes.Equal(b, payload) {
					t.Fatal("stream damaged", e)
				}
				if e = <-write; e != nil {
					t.Fatal(e)
				}
			}
			if tc.client && tc.server {
				c.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
				_, e := c.Read(make([]byte, 1))
				var timeout net.Error
				if !errors.As(e, &timeout) || !timeout.Timeout() {
					t.Fatal("deadline ignored", e)
				}
				c.SetReadDeadline(time.Time{})
				c.Close()
				c.Close()
			}
		})
	}
}
func TestQUICOfferValidation(t *testing.T) {
	o := Options{PreferQUIC: true, IPv4Only: true, LoopbackOnly: true}
	_, e := o.Dial(t.Context(), func(ctx context.Context, offer string) (string, error) {
		rtc, q, e := o.splitOffer(offer)
		if e != nil || q == "" {
			t.Fatal(e)
		}
		for _, bad := range []string{strings.Replace(q, " typ host", " typ relay", 1), strings.Replace(q, "127.0.0.1", "192.0.2.1", 1), strings.Replace(q, "UDP/QUIC", "UDP/OTHER", 1), strings.Replace(q, "a=fingerprint:sha-256 ", "a=fingerprint:sha-256 FF", 1)} {
			wire := rtc + quicAttribute + base64.RawStdEncoding.EncodeToString([]byte(bad)) + "\r\n"
			_, err := o.Answer(ctx, wire, func(string) error { t.Fatal("accepted invalid offer"); return nil })
			if !errors.Is(err, online.ErrInvalid) {
				t.Fatal(err)
			}
		}
		return strings.Replace(q, "a=fingerprint:sha-256 ", "a=fingerprint:sha-256 FF", 1), nil
	})
	if !errors.Is(e, online.ErrInvalid) || errors.Is(e, ErrQUICPath) {
		t.Fatal("invalid answer must not downgrade", e)
	}
}
