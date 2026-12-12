# one2all Hub · 纯信令 v2（v0.6.0）

本页仅适用于自建 Hub 临时共享。第三方 MQTT 常驻授权见[单独的配置指南](../docs/mqtt.md)，无需安装 Hub。

一台管理员手机、多个电脑节点。手机和电脑主动连同一个 HTTPS/WSS 地址，不占用系统 VPN。Hub 在内存中维护邀请和当前在线连接；重启会清除邀请和在线登记，不会主动关闭已建立的 P2P 数据通道。已经批准且仍在运行的 `join` 进程会尝试重连。没有账号、云端设备备份或手机密钥恢复服务。

## 准备

- 手机：打开 **电脑 → 添加电脑 → 跨网络 → 复制手机指纹**。这是管理员公钥的 `SHA256:` 指纹，**不是**电脑指纹、邀请命令或私钥。无需先启动 Hub。
- 服务端：一台自己管理的服务器和一个指向它的域名，公网只需为 HTTPS/WSS 提供 443（证书签发另按所用方式配置）。**不要转发电脑 SSH 端口 2222 或直接公开 8787**。三端时钟需准确。
- 使用同一份代码构建三端。v0.4.3 的 Hub 使用旧中继协议，请勿混用。Linux amd64 在项目根目录运行 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -C hub -o ../one2all-hub-linux-amd64 .`。

## Linux 一键安装

适用于 x86_64 / ARM64、有 systemd 的 Linux。需要 `curl`、`sha256sum` 和 sudo 权限。将域名和指纹替换为自己的实际值。以下命令先下载固定版本的脚本，在普通用户下核对摘要，通过后才以 sudo 安装。脚本再次校验 Hub 二进制，使用 systemd 的动态非特权用户，拒绝覆盖已有服务，不修改防火墙、其他站点或反代配置。请勿使用源码中的未填充模板。

**独立域名**：域名 A/AAAA 必须直指该服务器、TCP 443 空闲且可从公网访问。`--accept-tos` 表示同意 [Let's Encrypt 服务条款](https://letsencrypt.org/repository/)，首次 HTTPS 连接触发 TLS-ALPN-01 申请，证书保存在 `/var/lib/one2all-hub/certs` 并自动续期。

```sh
( set -eu; f=$(mktemp); trap 'rm -f "$f"' EXIT; curl -q -fsSL --proto '=https' --proto-redir '=https' https://github.com/xmszm/one2all/releases/download/v0.6.0/install-hub.sh -o "$f"; printf '%s  %s\n' '0d897bb30e40d26369b9a5b51949e2e334cd54c22a3f0b215e9ae09259f765f5' "$f" | sha256sum -c -; sudo sh "$f" --domain hub.example.com --admin 'SHA256:替换为完整的手机指纹' --accept-tos )
```

**已有 HTTPS 网站**：把最后的 `--accept-tos` 改成 `--proxy`，只监听 `127.0.0.1:8787`，再按下方示例配置 WebSocket 反向代理。仅想验证参数和下载时追加 `--check`，不会安装服务。安装成功后手机使用 `https://你的域名`，不要附加路径。脚本检查本机健康状态，外网可达性仍需单独验证。

```sh
systemctl status one2all-hub
journalctl -u one2all-hub -n 40
```

卸载时先执行 `sudo systemctl disable --now one2all-hub`，然后移除本脚本安装的 `/etc/systemd/system/one2all-hub.service` 和 `/usr/local/lib/one2all/v0.6.0/one2all-hub`，执行 `sudo systemctl daemon-reload`。证书目录含私钥，请妥善保管。停止信令不会断开已建立的直连；要终止共享，在电脑退出 `join`。

## 手动启动（Linux x64，已有 Caddy）

以非管理员用户运行。在已上传二进制文件的目录中执行，将单引号中的内容替换为手机复制的完整指纹，保留 `SHA256:` 前缀。

```sh
chmod u+x ./one2all-hub-linux-amd64
./one2all-hub-linux-amd64 -listen 127.0.0.1:8787 -admin 'SHA256:替换为手机指纹'
```

在同一台机器的 Caddy 配置中增加独立站点，替换示例域名。先校验配置再重载，勿覆盖已有站点。

```caddyfile
hub.example.com {
    reverse_proxy /one2all/v2 127.0.0.1:8787
}
```

其他反向代理也可，需支持 WebSocket Upgrade、保留路径 `/one2all/v2`、允许长连接，读写空闲超时建议不少于 11 分钟。不要记录消息体。生产环境还应在代理层配置连接和请求速率限制。也可以不用代理，给 Hub 同时指定 `-listen :8443 -cert <证书链文件> -key <私钥文件>`，使用客户端系统信任的证书，地址需显式带端口。程序只允许回环地址不带 TLS 启动。

## 配对与验证

1. 在手机填写 `https://hub.example.com`（不带路径），点 **生成在线邀请**，复制命令。10 分钟内有效，仅限一次，等待期间保持面板打开，勿公开命令或把它粘到日志中。
2. 根据电脑终端选择安装命令；已经安装 v0.6.0 的电脑可直接执行 `one2all join o2n2:…`。确保调用的不是 PATH 中的老版本。无需停止旧局域网节点。
3. 核对 Hub 和手机指纹。确认愿意向这部手机授予当前用户的终端、命令和文件权限后，在电脑输入 `yes`。再核对手机显示的电脑指纹，点 **批准加入**。不要批准陌生机器。
4. 保持 `join` 窗口打开。用手机流量或不同 Wi-Fi 验证：设备 → 监控 → 监控线路应为 **P2P 直连**。新建一个独立的测试终端确认可用，不要在已有工作的会话里发送测试输入。
5. 结束在线共享：在运行 `join` 的电脑窗口按 Ctrl+C。当前实现不会为在线邀请写入 `authorized_keys` 或启动项。再次启动在线共享要重新邀请。移除手机列表中的设备只是清除本机记录，**不会**撤销以前已授予的局域网权限。关闭在线共享也不会停止独立的局域网节点。

## 边界与故障排查

- 已配对设备按 SSH 主机指纹合并，保留名称、置顶和最近使用时间。原有 LAN 连接不用重新配对；新生成的 LAN 命令是 `o2a2:`，需搭配新版电脑端使用。旧版命令未包含有效期和签收回执，不再接受。备用六位码仅在显式 `node -pair` 时开启。
- 已有局域网地址时，先尝试直接连接，不需要信令或 STUN。跨网邀请不会给原有局域网节点添加权限。要在 Hub 离线时走局域网，需已有可达的局域网配对记录。
- 新建跨网连接只交换短时签名 SDP，使用 Cloudflare STUN 发现映射；服务器可见双方候选地址、设备名和公钥，不接收终端、文件或监控流量。ICE 直连失败时不会改走 TURN 或 WebSocket 数据流。地址或身份校验失败请核对指纹，切勿绕过验证。
- 现有终端只重连其原进程的会话池。要改用局域网常驻节点，先断开手机上的在线终端，再重新打开；两者不共享 Shell。
