package main

import (
	"context"
	"errors"

	"one2all/core/mesh"
	"one2all/core/online"
)

// Use a short badge and a separate actionable explanation. Do not render
// raw network errors, which may contain addresses or signaling metadata.
func connectionIssue(err error) (string, string) {
	var fatal fatalError
	switch {
	case errors.Is(err, errHostMismatch):
		return "指纹变化", "电脑主机指纹与保存的记录不同，已停止连接。请先在电脑上核实身份。"
	case errors.Is(err, errPhoneKey):
		return "密钥不可用", "未能读取手机密钥，请解锁手机后重试。"
	case errors.Is(err, errMissingBinding):
		return "授权不可用", "手机未能读取这台电脑的有效授权。请核对当前手机身份和配对记录。"
	case errors.Is(err, online.ErrDenied):
		return "身份校验失败", "未通过设备身份或签名校验，已停止连接。请核对两端授权及系统时间。"
	case errors.Is(err, online.ErrInvalid):
		return "协商无效", "收到无效的连接协商，已停止连接。请检查两端版本及信令设置。"
	case errors.As(err, &fatal):
		return "授权失败", "电脑拒绝了当前身份，请检查设备授权。"
	case errors.Is(err, online.ErrOffline):
		return "电脑未上线", "信令未找到已授权的电脑。请检查电脑节点是否正在运行、两端信令地址是否一致。"
	case errors.Is(err, online.ErrBusy):
		return "信令繁忙", "信令服务繁忙，正在自动重试。"
	case errors.Is(err, online.ErrOpenRoute):
		return "信令未连通", signalError(err, stageConnect)
	case errors.Is(err, online.ErrAnswer):
		return "电脑未响应", "信令已找到电脑，但未收到协商回复。请检查电脑网络、节点版本和系统时间。"
	case errors.Is(err, mesh.ErrCandidates):
		return "网络地址不可用", "未取得可用的直连地址，请检查手机网络和 VPN 状态。"
	case errors.Is(err, mesh.ErrExchange):
		if errors.Is(err, context.DeadlineExceeded) {
			return "信令超时", "请同步两端系统时间。同一局域网下，请确认两端均已更新，网络允许 UDP 广播和 TCP 2222。"
		}
		return "信令中断", signalError(err, stageConnect)
	case errors.Is(err, errSSHHandshake):
		return "SSH 未连接", "直连已建立，但 SSH 握手未完成。请检查电脑节点状态。"
	case errors.Is(err, mesh.ErrConnectivity) || errors.Is(err, mesh.ErrUnavailable):
		return "直连失败", "未能建立 P2P 直连。请检查网络是否允许 UDP；同一 Wi-Fi 下可尝试独立局域网配对。"
	case errors.Is(err, context.DeadlineExceeded):
		return "连接超时", "连接超时，请检查两端网络。"
	default:
		return "连接中断", "未收到电脑数据，正在重试。请检查电脑节点是否运行。"
	}
}
