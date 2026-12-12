module one2all/node

go 1.27.5

require (
	github.com/aymanbagabas/go-pty v0.2.3
	github.com/pkg/sftp v1.13.13
	github.com/shirou/gopsutil/v4 v4.26.11
	golang.org/x/crypto v0.61.0
	golang.org/x/sys v0.51.0
	one2all/core v0.0.0
)

require (
	github.com/coder/websocket v1.8.14 // indirect
	github.com/creack/pty v1.1.24 // indirect
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/go-ole/go-ole v1.2.6 // indirect
	github.com/hashicorp/yamux v0.1.2 // indirect
	github.com/kr/fs v0.1.0 // indirect
	github.com/lufia/plan9stats v0.0.0-20211012122336-39d0f177ccd0 // indirect
	github.com/power-devops/perfstat v0.0.0-20260916203055-22a1a467d9f0 // indirect
	github.com/tklauser/go-sysconf v0.4.0 // indirect
	github.com/tklauser/numcpus v0.12.0 // indirect
	github.com/u-root/u-root v0.16.0 // indirect
	github.com/yusufpapurcu/wmi v1.2.4 // indirect
)

replace one2all/core => ../core
