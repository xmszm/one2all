module one2all/hub

go 1.27.5

require (
	github.com/coder/websocket v1.8.14
	github.com/hashicorp/yamux v0.1.2
	golang.org/x/crypto v0.61.0
	one2all/core v0.0.0
)

require golang.org/x/sys v0.51.0 // indirect

replace one2all/core => ../core
