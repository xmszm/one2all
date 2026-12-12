# one2all：不额外安装组网客户端的可行性

> 本文为早期可行性研究，含中继的设计已被[纯信令方案](mesh-preview.md)取代。

研究基线：`v0.4.3`。本次只做独立实验，未改动 APK、电脑节点、Hub 或生产依赖。

## 结论

如果目标是从手机使用已授权电脑的终端、监控和会话，应用内的点对点连接就够了。优先验证 Pion WebRTC DataChannel + 当前 Hub 的信令和中继，不需要让手机上的所有应用共享虚拟网段。若必须接入外部 EasyTier 网络或需要虚拟 IP 语义，再考虑 EasyTier。

「不额外安装」指只运行 one2all 客户端和节点，不装独立 VPN、驱动或代理，不要求管理员权限。没有预先运行的可达服务时，家中电脑不能在完全没有任何接收端的情况下被远程连接。已有的 v0.4.3 两端不包含以下实验代码。

## 实验范围

Windows amd64、Android 17 arm64 真机，Go 1.27.5，`CGO_ENABLED=0`。两端各运行一次性测试进程。USB/ADB 只传递临时的配对与信令数据；下表数据取自随后使用真实局域网传输的实验，不含最初回环和 USB 预检。没有安装新 APK、申请 VPN 权限、创建系统网卡、开放公网端口或使用现有 SSH 凭据。手机临时程序和 USB 预检的端口映射已清除。

- 每次新建 Ed25519 身份，两端校验对端公钥。两条 SSH 连接各传入 256 KiB 随机字节并比对返回值，仅支持测试回显，不提供终端、命令或文件接口。
- EasyTier 采用 Go 宿主、嵌入式 WASM、SecureMode、随机共享密钥和虚拟 TCP Listen/Dial。限制底层 TCP 到指定测试端点，临时端口租用仅在回环；禁用自动 P2P 和 STUN，拒绝底层 UDP。验证的是用户态虚拟网络，不是 EasyTier 的 NAT 穿透。
- Pion 采用限定到当前 Wi-Fi 的 UDP4 host candidates、禁用 mDNS，不配置 STUN/TURN。两个独立有序可靠 DataChannel 各承载一条 SSH 字节流，分块写入、合并读取。没有使用 ADB 数据转发。

| 观察值 | EasyTier Go | Pion WebRTC |
|---|---:|---:|
| Android 独立实验程序（非 APK 增量） | 19,136,806 B | 11,206,950 B |
| 两次手机进程 VmHWM | 208,972 / 209,780 KiB | 17,620 / 17,164 KiB |
| 手机进程启动到两路回显校验完成 | 6.33 / 2.31 秒 | 0.89 / 0.72 秒 |
| 两次双路数据校验 | 均通过 | 均通过 |

这不是同等条件的性能基准。EasyTier 走 TCP 并串行初始化连接，手机侧设了 Go 软内存限制，Windows 侧第一轮也有该限制；Pion 走 UDP 且并行建连。时间不是 SSH 交互延迟，内存是进程峰值而非长期驻留量。两者均在 ADB shell 身份运行，不代表 Android 普通应用沙箱能取得相同的网卡信息，不代表能在移动网络打洞，也不代表现有 VPN 不会影响路由。

## 与当前代码的衔接

1. `app/ssh.go` 的 `handshake` 与 `node/server.go` 的 `handleConn` 已接受 `net.Conn`。保留 SSH 主机指纹和已批准手机的公钥认证。只给已配对双方交换限时、身份绑定的信令；不允许对任意主机或网段做代理。
2. `core/online` 和 `hub/main.go` 现有 WSS 通道能中继 SSH，但没有 WebRTC 信令服务。补充双方验证过的会话描述和候选地址交换。跨网一般仍需要双方可达的协调点，STUN 不替代身份认证和信令。优先已知局域网，跨网尝试直连，网络不可达时才回退现有中继；认证异常必须停止。
3. `node/online.go` 当前另建会话池，`app/conn.go` 因而锁定原线路。先保证同一已授权节点、同一会话池和同一会话标识，再做重连；不得以同名新 shell 冒充恢复。在线授权应明确告知用户、能查看和撤销，不能因已有 LAN 配对自动扩大权限。
4. 下一轮用独立测试 APK 验证 Android 沙箱、现有 VPN 场景、Wi-Fi 与蜂窝切换、受限 NAT 和中继兜底。再测能耗、空闲连接、休眠恢复、丢包、大输出背压与多设备隔离，不能只测回显。

## 依赖与限制

- [EasyTier Go 源码及 API](https://github.com/EasyTier/EasyTier/tree/92523c8597e3f85f2c4e09a579b6ee6218975e3c/easytier-go)：`Dial`/`Listen` 面向应用内 IPv4 覆盖网络，不必经过本机 SOCKS5。不同于单独启动 [无 TUN 模式](https://doc.easytier.cn/guide/network/no-root.html) 的命令行客户端。嵌入的 [WASM 构建记录](https://github.com/EasyTier/EasyTier/blob/92523c8597e3f85f2c4e09a579b6ee6218975e3c/easytier-go/internal/artifact/provenance.go) 与源码版本分开，已核对 SHA-256。当前 [Go 子模块许可](https://github.com/EasyTier/EasyTier/blob/92523c8597e3f85f2c4e09a579b6ee6218975e3c/easytier-go/LICENSE) 为 LGPL-3.0，发行前需核对再分发、对应源码及替换/重链接义务。其 [网卡快照](https://github.com/EasyTier/EasyTier/blob/92523c8597e3f85f2c4e09a579b6ee6218975e3c/easytier-go/platform/environment.go) 在创建实例时固定，切网需专门验证。
- [Pion WebRTC v4.2.29](https://github.com/pion/webrtc/tree/v4.2.29) 为 MIT。`pion/transport/v5 v5.1.5` 间接依赖 `wlynxg/anet v0.0.5`，原样 Android 链接报 `invalid reference to net.zoneCache`。实验在临时模块用 Go 标准库 `net.Interfaces` 和 `Interface.Addrs` 适配了两个接口，没有修改 Go 工具链或关闭链接检查。正式集成前需确认 Android 网络权限和接口发现策略，必要时使用系统 `ConnectivityManager` 获取本应用可用的网络信息。
