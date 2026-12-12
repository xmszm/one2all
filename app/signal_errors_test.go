package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"one2all/core/online"
)

func TestSignalErrorsAreStageSpecific(t *testing.T) {
	for _, tc := range []struct {
		stage inviteStage
		err   error
		want  string
	}{
		{stageConnect, &online.HandshakeError{Status: 403}, "HTTP 403"},
		{stageConnect, &online.HandshakeError{Status: 503}, "未就绪"},
		{stageConnect, &net.DNSError{Err: "no such host"}, "DNS"},
		{stageConnect, &tls.CertificateVerificationError{Err: errors.New("untrusted")}, "证书"},
		{stageConnect, context.DeadlineExceeded, "超时"},
		{stageIssued, online.ErrPairClosed, "命令已失效"},
		{stageIssued, online.ErrExpired, "已过期"},
		{stageReview, online.ErrDenied, "授权已取消"},
		{stageApproved, online.ErrPeerSave, "电脑未能保存"},
		{stageApproved, online.ErrPairClosed, "signal status"},
	} {
		got := signalError(fmt.Errorf("private-data: %w", tc.err), tc.stage)
		if !strings.Contains(got, tc.want) || strings.Contains(got, "private-data") {
			t.Fatal(got)
		}
	}
}
func TestRetryOnlyBeforeTicket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, tc := range []struct {
			status int
			issued bool
			want   int
		}{{503, false, 4}, {504, true, 1}, {403, false, 1}, {429, false, 1}} {
			calls := 0
			notices := 0
			err := withWakeRetry(t.Context(), func() error { calls++; return &online.HandshakeError{Status: tc.status} }, func() bool { return !tc.issued }, func() { notices++ })
			if err == nil || calls != tc.want || notices != min(1, tc.want-1) {
				t.Fatal(tc, calls, notices)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		calls := 0
		err := withWakeRetry(ctx, func() error { calls++; return &online.HandshakeError{Status: 502} }, func() bool { return true }, cancel)
		if !errors.Is(err, context.Canceled) || calls != 1 {
			t.Fatal(err, calls)
		}
	})
}
func TestBuiltInSignalProbeNoSave(t *testing.T) {
	a, tt := screen(t)
	defer tt.Close()
	initial := signalDefault{Address: "https://old.test", Custom: true}
	a.network.preferred.Set(initial)
	a.network.check = func(_ context.Context, addr string) error {
		if addr != online.DefaultHub {
			return errors.New("wrong address")
		}
		return nil
	}
	press(t, tt, "设置")
	press(t, tt, "信令服务")
	press(t, tt, "内置信令")
	press(t, tt, "测试内置信令")
	for until := time.Now().Add(time.Second); !tt.HasText("握手成功") && time.Now().Before(until); {
		tt.Frame()
	}
	if !tt.HasText("握手成功") || a.network.preferred.Peek() != initial || a.linkCmd.Peek() != "" || a.router.Path() != "/signaling" {
		t.Fatal(tt.Texts())
	}
}
