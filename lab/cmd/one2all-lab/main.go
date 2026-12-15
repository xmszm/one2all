// one2all-lab is a temporary echo tester. It never starts a one2all node.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"os/signal"
	"time"

	"one2all/lab/bench"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	n := flag.Int("samples", 40, "small SSH echoes per engine")
	rtt := flag.Duration("rtt", 0, "simulated round-trip delay, e.g. 40ms")
	loss := flag.Float64("loss", 0, "simulated UDP loss fraction per direction")
	repeat := flag.Int("repeat", 1, "rounds")
	phone := flag.Bool("phone", false, "pair with the isolated Android lab for one benchmark")
	live := flag.Bool("live", false, "test public signaling with two ephemeral peers on this computer")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if flag.NArg() != 0 || *repeat < 1 || *repeat > 20 || *phone && *live || math.IsNaN(*loss) || (*phone || *live) && (*rtt != 0 || *loss != 0 || *repeat != 1 || *n != 40) {
		flag.Usage()
		return fmt.Errorf("invalid flags")
	}
	show := func(r bench.Result) { fmt.Println(r) }
	if *phone {
		fmt.Println("仅限 one2all 直连实验。临时测试，不允许远程命令、文件或终端访问。")
		fmt.Print("请输入手机实验页的 LAB- 测试码，回车同意本次测试：")
		line, e := bufio.NewReader(os.Stdin).ReadString('\n')
		if e != nil {
			return e
		}
		if e = bench.Desktop(ctx, line, func(msg string) { fmt.Println(msg) }); e != nil {
			return fmt.Errorf("测试未全部完成，请查看手机结果或重新生成测试码")
		}
		fmt.Println("测试结束，已关闭临时连接。")
		return nil
	}
	if *live {
		fmt.Println("IPv4 / public signaling / both peers on this computer / not a WAN test")
		started := false
		ev := bench.Events{Invite: func(token string) {
			if token != "" && !started {
				started = true
				go func() {
					if bench.Desktop(ctx, token, func(string) {}) != nil {
						cancel()
					}
				}()
			}
		}, Status: func(s string) { fmt.Println(s) }, Result: show}
		if e := bench.Phone(ctx, ev); e != nil {
			return fmt.Errorf("公网协商或直连实验未全部通过 (%T)", e)
		}
		return nil
	}
	ok := true
	for i := 0; i < *repeat; i++ {
		fmt.Printf("IPv4 loopback / round %d / RTT %s / UDP loss %.1f%%\n", i+1, *rtt, 100*(*loss))
		start := time.Now()
		e := bench.Local(ctx, bench.Profile{RTT: *rtt, Loss: *loss, Seed: uint64(i + 1)}, *n, show)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			ok = false
		}
		fmt.Println("elapsed", time.Since(start))
		if ctx.Err() != nil {
			break
		}
	}
	if !ok {
		return fmt.Errorf("incomplete run")
	}
	return nil
}
