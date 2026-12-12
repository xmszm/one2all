# 通用 MQTT 信令（v0.6.0 起）

**自建**：[Mosquitto + Docker Compose 及迁移](../deploy/mqtt/README.md)。**托管**：下面用 EMQX Cloud 举例。两者都需要支持 MQTT 5.0、系统信任的 TLS、QoS 1、用户名密码和对应的发布订阅权限。

**手机端 v0.6.1**：设置 → 信令服务 → 自定义 → MQTT 常驻，测试并保存。切回「原有设置」会恢复局域网优先和之前保存的地址。自定义默认项只影响新邀请，旧电脑仍需要原信令服务在线才能重新协商。同一地址和用户名使用同一份密钥库凭据，改密会影响该账号后续重连。

选用托管服务时，只需一个私有 MQTT 5.0 部署，不需要另起 one2all Hub、申请域名、设置端口映射或安装 VPN。不要用无需认证的公共测试 Broker。下列配置适用于个人独立部署，不是所有用户共用一个 MQTT 密码的公共服务。

## flespi

不需要服务器、域名或 Certbot。手机 v0.6.2 预填 `mqtt.flespi.io:8883`。这与 `mqtt.xmszm.top` 是互斥的连接选项，不要自行 CNAME 到托管域名；服务商证书通常只适用于它自己的域名。比如 [EMQX Serverless 明确不支持 CNAME](https://docs.emqx.com/zh/cloud/latest/deployments/port_guide_serverless.html)。

1. 登录 [flespi 控制台](https://flespi.io/)，在同一个账户下创建两个 **ACL Token**，分别命名 `phone` 和 `pc01` 便于识别。不要用 Master Token 或将 Key 贴入用户名。记录每个 Token 的数字 ID、完整 Key 和过期时间。
2. 只配置 MQTT 权限，下面表格的 `phone` / `pc01` 对应两枚 Token。手机发布 `one2all/v1/+/+/pc`、订阅 `one2all/v1/+/+/phone`；电脑反向。额外电脑使用独立 Token。不要授予账户管理权限。
3. 手机：**设置 → 信令服务 → 自定义 → flespi**，输入手机 Token 的数字 ID、完整 Token Key，测试并保存，然后「添加电脑 → 生成在线邀请」。电脑：执行邀请命令并确认地址为 `mqtt.flespi.io:8883`；提示用户名时输入**电脑 Token 的数字 ID**，密码输入**电脑 Token 的完整 Key**（不是名称 `pc01`）。核对双方指纹并确认授权。无需新电脑端，v0.6.0 即可。
4. 测试只验证手机登录和订阅。若登录失败，核对 Token 是否过期、ID/Key 是否属于同一枚 ACL Token，以及 TCP 8883 是否可达；若能登录但不能配对，核对两个 Token 所属账户和收发权限。此预设按官方文档实现，未用真实账户完成公网验证。

参考：[MQTT 认证格式](https://flespi.com/kb/flespi-api-basics) · [ACL Token 指南](https://flespi.com/kb/tokens-access-keys-to-flespi-platform) · [免费限制](https://flespi.com/kb/how-flespi-pricing-works)。

## 1. 创建 EMQX 信令服务

1. 在 [EMQX Cloud](https://www.emqx.com/zh/cloud) 注册并进入控制台，创建项目 → 新建部署 → **Serverless**。测试时把消费限额设为 **0**。按[官方计费规则](https://docs.emqx.com/zh/cloud/latest/price/pricing.html)，每月有 100 万连接分钟、1 GB 流量；任一额度耗尽会停服。持续 30 天没有活跃客户端也可能停服。以控制台实际套餐为准。
2. 在部署概览复制 **MQTT TLS 域名**，默认端口 `8883`。不是控制台网址、WebSocket 8084、HTTP URL 或 IP 别名。需要系统信任的 TLS 证书和正确的设备时间。不要关闭证书校验。
3. 在 **访问控制 → 客户端认证** 添加 `phone` 和 `pc01` 两个不同用户名，分别生成独立强密码。每台新电脑另建账号，例如 `pc02`。这些是 MQTT 客户端凭据，不能填云平台登录密码或管理 API 密钥。
4. 在 **访问控制 → 客户端授权 → 用户名** 添加以下规则，允许 QoS 1。主题中的两个 `+` 是 MQTT 单层通配符，原样填写。每台新电脑按 `pc01` 配置。

| 用户名 | 动作 | 主题 | 权限 |
|---|---|---|---|
| `phone` | 发布 | `one2all/v1/+/+/pc` | 允许 |
| `phone` | 订阅 | `one2all/v1/+/+/phone` | 允许 |
| `pc01` | 发布 | `one2all/v1/+/+/phone` | 允许 |
| `pc01` | 订阅 | `one2all/v1/+/+/pc` | 允许 |

最后开启白名单模式。若 Serverless 无切换按钮，按[官方授权说明](https://docs.emqx.com/zh/cloud/latest/deployments/default_authz.html)在「全部用户」下加 `#` → 发布和订阅 → 不允许作为兜底。只在 one2all 专用部署这么做，避免影响其他应用。无需创建具体主题、保留消息、规则引擎、HTTP API 或数据集成。服务端可见账号、来源地址、随机主题及通信时间；它不需要手机或电脑私钥。

参考：[创建 Serverless](https://docs.emqx.com/zh/cloud/latest/create/serverless.html) · [TLS 接入](https://docs.emqx.com/zh/cloud/latest/deployments/port_guide_serverless.html)。其他兼容 MQTT 5、QoS 1、TLS 和独立客户端授权的 Broker 可按相同方式试用，未逐家验证。

## 2. 首次授权

- 先保存旧节点中的工作。若 v0.5.x 节点已在运行，本版会拒绝接管；确认能中断工作后，用**原启动程序**执行 `autostart off` 和 `stop`。`stop` 会结束其中的会话。旧的 `join` 窗口是另一进程，需另外处理。不要删除原主机密钥。
- 手机 v0.6.0 及以上 → **电脑 → 添加电脑 → MQTT**，填域名、`phone` 和手机专用密码，点 **生成在线邀请**。成功后系统密钥库存储密码，同一域名和用户名可留空复用。邀请仅 10 分钟有效，保持面板打开，勿转发或截图。
- 选 Windows 或 Mac / Linux → **复制邀请命令**。在目标电脑普通用户的交互式终端粘贴。Windows 使用 CMD、Windows PowerShell 5.1 或 PowerShell 7；Unix 需要 `curl`、`sh` 和 `sha256sum` 或 `shasum`。若系统策略禁止执行脚本，请改用手动下载、校验和短命令，不要关闭安全策略。
- 已有本版可执行文件可点 **仅复制 one2all 短命令**。格式为 `one2all pair 域名:8883/一次性随机标识`。未加 PATH 时，把命令开头换成程序实际路径。首次安装命令仍包括下载和 SHA-256 校验，并非裸 `curl | sh`。脚本不会把邀请拼进 GitHub 地址。
- 电脑核对部署域名，输入 `pc01` 和**电脑专用密码**（不回显）。核对手机指纹，确认访问范围后输入 `yes`。是否在登录后启动单独询问，回车不修改。手机核对电脑指纹后点 **批准加入**。仅持有邀请或云账号不能直接登录 SSH。
- 新版常驻节点后台运行，配对完成后可关掉配对窗口。首次注册可能需要数秒。MQTT 不会自动写入局域网 `authorized_keys`。需要断网也能用 LAN 时，请在同一可信 Wi-Fi 下另外执行一次「局域网」配对；同主机指纹会合并。手机先试已配对 LAN，再尝试 P2P。SSH 身份不符立即停止。旧的「跨网络」入口仍为自建 HTTPS Hub 的临时 `join`，不要在那里填 MQTT 地址。

## 3. 日常管理与复测

安装脚本不改 PATH。Windows PowerShell 可用 `& "$env:LOCALAPPDATA\Programs\one2all\v0.6.0\one2all.exe" mqtt status`，Unix 可用 `~/.local/share/one2all/v0.6.0/one2all mqtt status`。下表省略程序路径。

| 命令 | 作用 |
|---|---|
| `one2all mqtt status` | 查看本地长期授权的手机指纹和部署，不代表当前连接质量 |
| `one2all mqtt off` | 移除长期授权和本机 MQTT 凭据；常驻节点约 2 秒内关闭对应 P2P 连接，不影响独立 LAN 授权 |
| `one2all autostart off` | 关闭后续登录自启，不断开当前会话 |
| `one2all stop` | 停止节点及其中的会话，不删除授权 |

一台电脑当前只允许一个长期 MQTT 管理员。配对最后一步若断网或手机无法保存密钥，先在电脑检查 `mqtt status`，必要时 `mqtt off` 后重新邀请。手机移除设备不等于电脑端撤权；丢失手机时同时处理 LAN 公钥，并在云端禁用对应 MQTT 账号。手机保存的 MQTT 账号供同项目多台电脑复用，移除单台电脑不删除该账号。

测试时先在 Wi-Fi 下查看监控，再切手机到 4G/5G，看能否恢复同名会话、线路显示是否变为 P2P。手机上显示的是已验证的 SSH 在线状态和往返延迟，不是 MQTT 控制台的在线状态。UDP 受限时可能只能使用已配对 LAN；不开放 2222 到公网，不启用 TURN。信令使用 MQTT TLS；Cloudflare STUN 仅用于发现公网候选，不是 MQTT 代理或中继。安装包分发走 GitHub。

本版已在隔离 TLS MQTT Broker 上验证双向配对、拒绝、重连、错误密码及不受信证书拒绝，并在关闭 Broker 后校验了 P2P 数据；尚未用用户自己的 EMQX 和蜂窝网络进行现场验收。
