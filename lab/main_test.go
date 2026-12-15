package main

import (
	"context"
	"github.com/egoist/mygo/ui"
	"one2all/lab/bench"
	"strings"
	"testing"
	"time"
)

func TestCancelAndCompare(t *testing.T) {
	stopped := make(chan struct{})
	tt := ui.NewTester(func() {
		screen(func(ctx context.Context, mode int, ev bench.Events) error {
			if mode == 0 {
				ev.Invite("LAB-DEMO")
				<-ctx.Done()
				ev.Status("stale")
				close(stopped)
				return ctx.Err()
			}
			for _, engine := range []bench.Engine{bench.RTC, bench.QUIC, bench.KCP} {
				ev.Result(bench.Result{Engine: engine, Ready: 450 * time.Millisecond, Median: 40 * time.Millisecond, P95: 60 * time.Millisecond, Samples: 40})
			}
			return nil
		})
	}, 390, 810)
	defer tt.Close()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if e := tt.Click(label); e != nil {
			t.Fatal(e)
		}
		tt.Advance(300 * time.Millisecond)
	}
	wait := func(text string) {
		t.Helper()
		for until := time.Now().Add(2 * time.Second); !tt.HasText(text) && time.Now().Before(until); {
			tt.Frame()
		}
		if !tt.HasText(text) {
			t.Fatal(tt.Texts())
		}
	}
	click("生成测试码")
	wait("LAB-DEMO")
	click("停止测试")
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("worker not canceled")
	}
	click("本机模拟")
	click("开始模拟")
	wait("测试完成")
	tt.Advance(time.Second)
	if tt.HasText("LAB-DEMO") || tt.HasText("stale") || !tt.HasText("450") || len(tt.OwnedWrites())+len(tt.Untracked()) != 0 {
		t.Fatal(tt.Texts(), tt.OwnedWrites(), tt.Untracked())
	}
	click("复制详细结果")
	if !strings.Contains(tt.Clipboard(), "QUIC") || strings.Contains(tt.Clipboard(), "LAB-") {
		t.Fatal("unsafe or incomplete report")
	}
}
