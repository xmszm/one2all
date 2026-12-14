package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"one2all/core/status"
	"one2all/core/version"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	psnet "github.com/shirou/gopsutil/v4/net"
)

// 探针数据的类型在 core/status 里，手机端也用它。
type (
	DiskInfo = status.Disk
	Status   = status.Status
)

// prober 在后台持续采 CPU，这样请求探针时不用等采样。
type prober struct {
	mu  sync.Mutex
	cpu float64
}

func (p *prober) run() {
	for {
		v, err := cpu.Percent(2*time.Second, false)
		if err != nil || len(v) == 0 {
			time.Sleep(2 * time.Second)
			continue
		}
		p.mu.Lock()
		p.cpu = v[0]
		p.mu.Unlock()
	}
}

func (p *prober) cpuPercent() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cpu
}

func collect(cpuPct float64) Status {
	st := Status{Version: version.Tag, OS: runtime.GOOS, Arch: runtime.GOARCH, CPUPercent: cpuPct, CPUCores: runtime.NumCPU(), Time: time.Now()}
	st.Hostname, _ = os.Hostname()
	if hi, err := host.Info(); err == nil {
		st.Platform = strings.TrimSpace(hi.Platform + " " + hi.PlatformVersion)
		st.UptimeSec = hi.Uptime
		st.Procs = hi.Procs
	}
	if vm, err := mem.VirtualMemory(); err == nil {
		st.MemUsed, st.MemTotal = vm.Used, vm.Total
	}
	if io, err := psnet.IOCounters(false); err == nil && len(io) > 0 {
		st.NetRx, st.NetTx = io[0].BytesRecv, io[0].BytesSent
	}
	if parts, err := disk.Partitions(false); err == nil {
		seen := map[string]bool{}
		for _, pt := range parts {
			if seen[pt.Mountpoint] {
				continue
			}
			seen[pt.Mountpoint] = true
			u, err := disk.Usage(pt.Mountpoint)
			if err != nil || u.Total == 0 {
				continue
			}
			st.Disks = append(st.Disks, DiskInfo{Path: pt.Mountpoint, Used: u.Used, Total: u.Total})
		}
	}
	return st
}

func printStatus() error {
	pct := 0.0
	if v, err := cpu.Percent(500*time.Millisecond, false); err == nil && len(v) > 0 {
		pct = v[0]
	}
	b, err := json.MarshalIndent(collect(pct), "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}
