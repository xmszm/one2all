package main

import (
	"fmt"
	"strings"

	"one2all/core/status"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func infoRow(label string, value func() string) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Text(label).Style(muted, s.FontSize(13), s.Width(64))
		ui.Text(value).Style(s.FontSize(14), s.Grow(1), s.BreakAll(true))
	})
}

func (a *app) detailPage(m *monitor, openTerm func()) func() {
	return func() {
		metric := ui.NewSignal(0)
		ui.Column().Style(fill).Children(func() {
			ui.Row().Style(s.Padding(4, 8), s.Gap(8)).Children(func() {
				iconButton("返回设备", backIcon, a.router.Back)
				ui.Text(m.name).Style(s.FontSize(19), s.FontWeight(s.Semibold), s.Grow(1), s.SingleLine(true))
				stateLabel(m)
			})
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Column().Style(body).Children(func() {
					ui.Show(func() bool { return m.status.Get() != nil }, func() {
						ui.Column().Style(section).Children(func() {
							ui.Row().Children(func() {
								ui.Text("性能监控").Style(sectionTitle, s.Grow(1))
								ui.Text(func() string {
									if m.online.Get() {
										return "每 2 秒更新"
									}
									return "上次采样"
								}).Style(secondary)
							})
							segmented(metric, "监控指标", "CPU", "内存", "网络")
							ui.Dynamic(func() {
								switch metric.Get() {
								case 0:
									trend(m, []series{processor}, pctScale)
								case 1:
									trend(m, []series{memory}, pctScale)
								case 2:
									trend(m, []series{download, upload}, netScale)
								}
							})
						})
					})
					detailHeader(m)
					ui.Show(func() bool { return m.status.Get() != nil }, func() { disks(m); sessionList(m) })
				})
			})
			ui.Column().Style(s.NoShrink(true), s.Padding(10, 18), s.Background(paper)).Children(func() {
				ui.PrimaryButton("").Label("进入终端").Style(action, s.Gap(9)).OnClick(openTerm).Children(func() { glyph(prompt, 20, brandInk); ui.Text("进入终端") })
			})
		})
	}
}

func detailHeader(m *monitor) {
	ui.Column().Style(section).Children(func() {
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Icon(computer).Style(s.Width(21), s.Height(21), s.TextColor(brand))
			ui.Text(func() string {
				if addr := m.localAddr.Get(); addr != "" {
					return addr
				}
				return m.node().addr()
			}).Style(s.Grow(1), s.SingleLine(true), s.FontSize(15), s.FontWeight(s.Semibold))
		})
		ui.Show(func() bool { return m.latency.Get() != "" }, func() { infoRow("SSH 往返", m.latency.Get) })
		if m.node().Hub != "" {
			infoRow("信令", func() string { return m.node().Hub })
			if m.node().V3 {
				peerProbe(m, checkPeer)
			}
			infoRow("监控线路", func() string {
				if v := m.route.Get(); v != "" {
					return v
				}
				return "未连接"
			})
		}
		ui.Show(func() bool { return !m.online.Get() }, func() {
			ui.Text(func() string {
				if hint := m.issue.Get(); hint != "" {
					return hint
				}
				if st := m.status.Get(); st != nil {
					return "上次更新 " + st.Time.Local().Format("01-02 15:04:05") + "，正在尝试重连"
				}
				return "等待电脑响应，请检查网络和节点状态。"
			}).Style(secondary, s.BreakAll(true))
		})
		ui.Show(func() bool { return m.status.Get() != nil }, func() {
			ui.Show(func() bool { st := m.status.Get(); return st != nil && st.Version != "" }, func() { infoRow("电脑端版本", m.text(func(st *status.Status) string { return st.Version })) })
			infoRow("主机名", m.text(func(st *status.Status) string { return st.Hostname }))
			infoRow("系统", m.text(func(st *status.Status) string {
				if st.Platform != "" {
					return st.Platform
				}
				return st.OS
			}))
			infoRow("处理器", m.text(func(st *status.Status) string {
				return fmt.Sprintf("%s · %d 核 · %d 个进程", st.Arch, st.CPUCores, st.Procs)
			}))
			infoRow("运行时间", m.text(func(st *status.Status) string { return fmtUptime(st.UptimeSec) }))
			infoRow("内存", m.text(func(st *status.Status) string {
				if st.MemTotal == 0 {
					return "—"
				}
				return fmtBytes(float64(st.MemUsed)) + " / " + fmtBytes(float64(st.MemTotal)) + " · " + pct(m.memFrac())
			}))
		})
	})
}

// disks 每个分区一根条。分区变了才重建，用量变化只刷新文字和条。
func disks(m *monitor) {
	paths := ui.NewMemo(func() string {
		st := m.status.Get()
		if st == nil {
			return ""
		}
		ps := make([]string, len(st.Disks))
		for i, d := range st.Disks {
			ps[i] = d.Path
		}
		return strings.Join(ps, "\n")
	})
	disk := func(i int) (status.Disk, bool) {
		st := m.status.Get()
		if st == nil || i >= len(st.Disks) {
			return status.Disk{}, false
		}
		return st.Disks[i], true
	}
	ui.Column().Style(section).Children(func() {
		ui.Text("磁盘").Style(sectionTitle)
		ui.Dynamic(func() {
			p := paths.Get()
			if p == "" {
				ui.Text("没有读到分区").Style(muted, small)
				return
			}
			for i, path := range strings.Split(p, "\n") {
				frac := func() float64 {
					if d, ok := disk(i); ok && d.Total > 0 {
						return float64(d.Used) / float64(d.Total)
					}
					return 0
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.Text(path).Style(small, s.Grow(1))
						ui.Text(func() string {
							d, _ := disk(i)
							return fmtBytes(float64(d.Used)) + " / " + fmtBytes(float64(d.Total)) + " · " + pct(frac())
						}).Style(small, muted)
					})
					meter(path+" 磁盘用量", frac, brand)
				})
			}
		})
	})
}

// sessionList 是电脑上保持运行的终端会话。
func sessionList(m *monitor) {
	rows := ui.NewMemo(func() string {
		st := m.status.Get()
		if st == nil {
			return ""
		}
		var b strings.Builder
		for _, x := range st.Sessions {
			fmt.Fprintf(&b, "%s\t%d 个连接 · %d×%d\n", x.Name, x.Clients, x.Cols, x.Rows)
		}
		return b.String()
	})
	ui.Column().Style(section).Children(func() {
		ui.Text("终端会话").Style(sectionTitle)
		ui.Dynamic(func() {
			r := strings.TrimSuffix(rows.Get(), "\n")
			if r == "" {
				ui.Text("首次进入终端时会新建 main 会话").Style(muted, small)
				return
			}
			for _, line := range strings.Split(r, "\n") {
				name, info, _ := strings.Cut(line, "\t")
				ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.Text(name).Style(small, s.Grow(1))
					ui.Text(info).Style(small, muted)
				})
			}
		})
	})
}
