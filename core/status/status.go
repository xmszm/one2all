// Package status 是针的探针数据：电脑节点采集，手机端显示。两边共用这些类型。
package status

import "time"

// Disk 是一个分区的用量。
type Disk struct {
	Path  string `json:"path"`
	Used  uint64 `json:"used"`
	Total uint64 `json:"total"`
}

// Session 是针上一个保持运行的终端会话。
type Session struct {
	Name    string    `json:"name"`
	Command string    `json:"command"`
	PID     int       `json:"pid"`
	Clients int       `json:"clients"`
	Cols    int       `json:"cols"`
	Rows    int       `json:"rows"`
	Created time.Time `json:"created"`
}

// Status 是一次采样。NetRx/NetTx 是开机以来收发的总字节数，
// 手机用相邻两次采样算出速率。
type Status struct {
	PersistentHost bool      `json:"persistent_host,omitempty"`
	QuickAttach    bool      `json:"quick_attach,omitempty"`
	ManagedUpdate  bool      `json:"managed_update,omitempty"`
	Version        string    `json:"version,omitempty"`
	Hostname       string    `json:"hostname"`
	OS             string    `json:"os"`
	Platform       string    `json:"platform"`
	Arch           string    `json:"arch"`
	UptimeSec      uint64    `json:"uptime_sec"`
	CPUPercent     float64   `json:"cpu_percent"`
	CPUCores       int       `json:"cpu_cores"`
	MemUsed        uint64    `json:"mem_used"`
	MemTotal       uint64    `json:"mem_total"`
	NetRx          uint64    `json:"net_rx"`
	NetTx          uint64    `json:"net_tx"`
	Procs          uint64    `json:"procs"`
	Disks          []Disk    `json:"disks"`
	Sessions       []Session `json:"sessions,omitempty"`
	Time           time.Time `json:"time"`
}
