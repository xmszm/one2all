//go:build !windows

package main

import (
	"errors"
	"syscall"

	"golang.org/x/crypto/ssh"
)

const connectionRefused = syscall.ECONNREFUSED

func inspectLegacy(_ string, _ int, _ ssh.PublicKey) (*legacyNode, error) {
	return nil, errors.New("旧节点正在运行。请保存终端工作，用旧版 one2all stop 停止后重新配对；未结束任何会话")
}
