# one2all · 纯信令实验版（v2）

Hub 只做配对、在线登记、心跳和限时的连接参数交换。手机和电脑直接建立 WebRTC DataChannel，之后才在其上建立 SSH。**没有 Hub 字节流、TURN 或中继兜底**。v0.4.3 已发布包使用不同的 v1 协议，不能混用；旧 LAN 配对仍按原协议工作。此前实验中的 SSH 中继升级方案已移除。

## 怎么测试

1. 进入 `app/` 运行 `go tool mygo doctor` 确认 Android 环境，在仓库根目录运行 `python scripts/mesh-preview.py`。`dist/mesh-preview/` 下生成 Android ARM64 开发签名 APK、当前电脑平台的 `one2all` 与 `one2all-hub`、许可证说明、校验清单。Android 实验版 `io.github.xmszm.one2all.meshpreview` 与正式版隔离，不读取正式版密钥和设备列表。独立包不能覆盖安装正式包，应用内更新仅适用于正式包名相同的 APK。
2. 在实验版「添加电脑 → 跨网络」复制管理员手机指纹，按 [Hub 文档](../hub/README.md) 部署匹配的 HTTPS/WSS 服务，路径 `/one2all/v2`。不需要开放电脑 SSH 端口到公网。手机只填 HTTPS 根地址。
3. 生成邀请，保持面板打开。使用同版本电脑程序执行 `one2all join o2n2:…`。使用「已安装」可复制短命令；若 Windows PATH 里有旧程序，在实验版目录使用 `.\one2all.exe` 替换命令开头的 `one2all`。不要公开命令。核对两侧指纹和地址，确认权限后在电脑输入 `yes`，再在手机批准。只在本人授权设备上操作，不使用管理员或 root 权限。
4. 已知且已配对的局域网地址优先，不联系 Hub。若局域网不可达且有 v2 授权，则通过信令协商 P2P。网络失败后至多再试一次原有局域网地址；均不可达就提示失败。认证或指纹异常直接停止，绝不换线路绕过。仅有在线邀请的设备不会自动获得 LAN 登录授权。
5. 在监控页或终端标题确认实际线路。`局域网直连` 和 `P2P 直连` 是两种直连传输。手机切换网络后，新连接会重新选路；已有终端重连仍锁定原进程，避免误进入同名 Shell。若要切到另一进程，先断开手机上的原终端，再重新打开。按 Ctrl+C 停止前台 `join`，不会停止独立的局域网节点。

## 安全边界和验证

- Hub 验证双方身份，单次信令仅允许一对有界的 offer / answer，节点和手机还会各自验证 Ed25519 签名、临时注册随机数、会话 ID 和有效期。签名覆盖 SDP 及 DTLS 指纹，应答绑定原始请求。新邀请使用 `o2n2:`。旧 `dial` 角色已删除，v1 连接不会降级兼容。
- Hub 可见设备名、候选地址和协商信息。双方使用 [Cloudflare STUN](https://developers.cloudflare.com/realtime/turn/) 获得公网映射。STUN 不是数据转发服务；若运营商或防火墙阻止 UDP 直连，仍可能无法跨网。只允许 host/srflx 候选，不配置 TURN。Android 适配器 `app/compat/anet` 读取默认路由的本地地址，不修改系统 VPN。
- `go test -C hub -run 'TestDirectSurvivesSignalShutdown|TestNoOldDial' -v .` 在本地回环、禁用公网 STUN 的条件下验证双路配对直连，关闭 Hub 并等待所有信令连接退出后再传输及比对随机数据。`go test -C app -run TestSignalFailureRetriesPairedLANOnly .` 验证局域网恢复、无路可用和旧授权隔离。
- 上一轮 Android 真机通过的是旧实验流程，不能作为本版公网或真机验收。仍需测 v2 APK、蜂窝网络打洞、现有 VPN、休眠恢复和长期耗电。
