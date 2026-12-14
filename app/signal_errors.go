package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"time"

	"one2all/core/online"
)

type inviteStage int

const (
	stageConnect inviteStage = iota
	stageIssued
	stageReview
	stageApproved
)

var errPhoneKey = errors.New("无法读取手机身份，请重新打开添加页")

// Never retry a published ticket, a denied request, or a certificate error.
// A late automatic replacement could leave a stale command in the clipboard.
func withWakeRetry(ctx context.Context, run func() error, canRetry func() bool, notice func()) error {
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := run()
		if err == nil || ctx.Err() != nil || attempt >= 3 || !canRetry() {
			return err
		}
		var hs *online.HandshakeError
		if !errors.As(err, &hs) || (hs.Status != 502 && hs.Status != 503 && hs.Status != 504) {
			return err
		}
		if attempt == 0 {
			notice()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After((2 * time.Second) << attempt):
		}
	}
}
func signalError(err error, stage inviteStage) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var hs *online.HandshakeError
	var network net.Error
	switch {
	case errors.Is(err, errStoreBinding):
		return errStoreBinding.Error()
	case errors.Is(err, errPhoneKey):
		return errPhoneKey.Error()
	case errors.Is(err, online.ErrExpired):
		return "邀请已过期，请重新生成并复制新命令。"
	case errors.Is(err, online.ErrPeerSave):
		return "电脑未能保存授权，请查看电脑终端的报错。"
	case errors.Is(err, online.ErrDenied):
		return "授权已取消或短码验证失败，请重新生成邀请。"
	case stage == stageApproved:
		return "未收到电脑的最终确认。先在电脑上执行 one2all signal status 检查授权。"
	case errors.Is(err, online.ErrInvalid):
		return "邀请或信令响应无效，请重新生成邀请。"
	case stage == stageReview:
		return "配对过程中连接中断，请重新生成短码并检查电脑提示。"
	case stage != stageConnect:
		return "配对连接已断开，刚才的命令已失效。请重新生成并复制，保持手机在此页，检查电脑端提示。"
	case errors.Is(err, online.ErrBusy):
		return "信令服务繁忙，请稍后重试。"
	case errors.As(err, &dns):
		return "信令域名解析失败，请检查手机网络和 DNS。"
	case errors.As(err, &cert):
		return "信令证书验证失败，请检查手机时间、域名和服务证书。"
	case errors.As(err, &hs):
		switch hs.Status {
		case 429:
			return "信令请求过多（HTTP 429），请稍后重试。"
		case 502, 503, 504:
			return fmt.Sprintf("信令服务未就绪（HTTP %d），请稍后重试。", hs.Status)
		}
		return fmt.Sprintf("WebSocket 握手失败（HTTP %d），请检查信令地址和反向代理。", hs.Status)
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &network) && network.Timeout():
		return "连接信令超时，服务可能正在唤醒，请稍后重试。"
	default:
		return "无法连接 Signal v3，请检查手机网络或在设置中测试信令服务。"
	}
}
