package main

import (
	"encoding/json"
	"strconv"
	"time"

	"golang.org/x/crypto/ssh"
)

// watch 每隔几秒（默认 2）往通道写一行探针 JSON，直到手机断开。
// 手机端的设备列表和监控图表靠它：一条连接持续推送，不用反复连。
func (srv *server) watch(ch ssh.Channel, args []string) int {
	every := 2 * time.Second
	if len(args) > 0 {
		if n, err := strconv.Atoi(args[0]); err == nil && n >= 1 && n <= 60 {
			every = time.Duration(n) * time.Second
		}
	}
	managed := srv.updater != nil && srv.updater.allowed(srv.phone)
	enc := json.NewEncoder(ch)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		st := collect(srv.probe.cpuPercent())
		st.Sessions = srv.listSessions()
		st.PersistentHost = srv.host != nil
		st.QuickAttach = true
		st.ManagedUpdate = managed
		if enc.Encode(st) != nil { // 手机断开了
			return 0
		}
		<-t.C
	}
}
