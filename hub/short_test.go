package main

import (
	"context"
	"errors"
	"golang.org/x/crypto/ssh"
	"net"
	"net/http"
	"net/http/httptest"
	"one2all/core/online"
	"testing"
	"time"
)

func TestShortReconnectAndConsent(t *testing.T) {
	for _, mode := range []string{"resume", "wrong", "reject", "save-error", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			h := newRendezvous()
			s := httptest.NewUnstartedServer(h)
			s.EnableHTTP2 = false
			sockets := make(chan net.Conn, 16)
			s.Config.ConnState = func(c net.Conn, st http.ConnState) {
				if st == http.StateHijacked {
					sockets <- c
				}
			}
			s.StartTLS()
			defer s.Close()
			phone, pc := v3client(t, s), v3client(t, s)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			wake := make(chan struct{}, 1)
			restoring := make(chan bool, 4)
			codes := make(chan online.ShortCode, 2)
			claimed := make(chan struct{}, 2)
			done := make(chan error, 1)
			var result online.Binding
			go func() {
				var e error
				result, e = phone.InviteShort(ctx, online.InviteEvents{Wake: wake, Ready: func(s online.ShortCode, deadline time.Time) { codes <- s }, Restoring: func(on bool) { restoring <- on }, Claimed: func() { claimed <- struct{}{} }, Approved: func() {}})
				done <- e
			}()
			var code online.ShortCode
			select {
			case code = <-codes:
			case e := <-done:
				t.Fatal(e)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if mode == "resume" || mode == "cancel" {
				select {
				case socket := <-sockets:
					socket.Close()
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				select {
				case on := <-restoring:
					if !on {
						t.Fatal("did not indicate recovery")
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				if mode == "cancel" {
					cancel()
					if !errors.Is(<-done, context.Canceled) {
						t.Fatal("canceled invitation survived")
					}
					return
				}
				wake <- struct{}{}
				select {
				case on := <-restoring:
					if on {
						t.Fatal("not restored")
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				if len(codes) != 0 {
					t.Fatal("changed published code")
				}
				wake <- struct{}{}
			}
			if mode == "wrong" {
				v := "A"
				if code.Code[5] == 'A' {
					v = "B"
				}
				code.Code = code.Code[:5] + v
			}
			approved, saved := false, false
			b, e := pc.PairShort(ctx, code, "test-PC", func(g online.Grant) bool {
				approved = g.AdminID() == ssh.FingerprintSHA256(phone.Key.PublicKey())
				return approved && mode != "reject"
			}, func(b online.Binding) error {
				if mode == "save-error" {
					return errors.New("fixture")
				}
				saved = true
				return nil
			})
			pe := <-done
			if len(claimed) != 1 || len(restoring) != 0 {
				t.Fatal("retried after claim")
			}
			if mode == "resume" {
				if e != nil || pe != nil || !saved || !approved || !b.Valid() || result != b {
					t.Fatal("pairing did not survive lost socket", e, pe)
				}
			} else if e == nil || pe == nil || saved || result.Valid() || mode == "wrong" && approved || mode == "save-error" && !errors.Is(pe, online.ErrPeerSave) {
				t.Fatal("invalid pairing", e, pe)
			}
			if _, e := pc.PairShort(ctx, code, "replay", func(online.Grant) bool { t.Fatal("prompted twice"); return true }, nil); !errors.Is(e, online.ErrInvalid) {
				t.Fatal("replay", e)
			}
		})
	}
}
