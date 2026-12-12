# one2all Signal v3 · 免账号信令

普通用户不需要部署服务、注册、申请 Token 或填写管理员指纹。由运营者为所有用户部署一次。默认地址 `https://mqtt.xmszm.top`，实际连接 `wss://mqtt.xmszm.top/one2all/v3`（TCP 443）。`mqtt` 只是保留的子域名，不是协议。无需 Broker、数据库或 8883 端口。**这个地址预置于应用，不代表服务已经上线。**

## Linux 一键安装

适用于 Linux AMD64 / ARM64、systemd、curl、sha256sum。将域名的 A 记录指向自己的服务器；仅在 IPv6 正常时配置 AAAA。选择以下一种方式：

- 独立站点：TCP 443 对公网开放且空闲，DNS 直达此机。确认同意 [Let's Encrypt 条款](https://letsencrypt.org/repository/) 后使用 `--accept-tos`。使用 TLS-ALPN-01 自动申请、续期，证书保存在 `/var/lib/one2all-hub/certs`。
- 已有 HTTPS 网站或反向代理：把命令末尾改为 `--proxy`，仅监听 `127.0.0.1:8787`，由现有代理管理 TLS 和路由。不要停止已有网站。

下面命令适用于默认域名的维护者。自建请把 `--domain mqtt.xmszm.top` 替换为自己的域名。可以追加 `--check` 仅验证下载。脚本不会改 DNS、防火墙或现有网站，不覆盖已安装服务。请先审阅 [脚本源码](../scripts/install-hub.sh)，实际下载的是 Release 中填入二进制摘要的文件。

```sh
( set -eu; f=$(mktemp); trap 'rm -f "$f"' EXIT; curl -q -fsSL --proto '=https' --proto-redir '=https' https://github.com/xmszm/one2all/releases/download/v0.7.0/install-hub.sh -o "$f"; printf '%s  %s\n' '7ca2f3cdcb0afa2393a9f6d40c4ed287ac2ec9a57ab808b544b899e732d988f9' "$f" | sha256sum -c -; sudo sh "$f" --domain mqtt.xmszm.top --accept-tos )
```

已有代理示例（Caddy，替换域名）：

```caddyfile
mqtt.xmszm.top {
    reverse_proxy /one2all/v3 127.0.0.1:8787
    reverse_proxy /one2all/healthz 127.0.0.1:8787
}
```

保留 WebSocket Upgrade 和原始路径。不要对公网开放 8787、SSH 2222。此服务允许任何持有自己设备密钥的用户建立独立配对，**不是单人专用访问控制**。部署公开服务前请在入口配置连接数、源 IP 速率限制和监控，注意 NAT 下多人共用 IP。单实例内存寻址，不可随意放到多副本随机负载均衡后面。内置保护为全局每秒 60 次握手（突发 120）、1024 个并发连接、256 个等待邀请、每个登记最多 8 个待处理协商；不保证抵御流量攻击。

## 验证、维护和迁移

```sh
systemctl status one2all-hub
journalctl -u one2all-hub -n 40
curl -fsS https://mqtt.xmszm.top/one2all/healthz
```

预期 `one2all-signal-v3`。手机「设置 → 信令服务 → 自定义」填写 `https://你的域名`，测试并保存可验证真实 WSS v3 挑战；HTTP 健康检查不能代替 WebSocket 验证。真实直连还需在两端实际网络验证 UDP。手动运行可直接使用 `one2all-hub -listen 127.0.0.1:8787` 配合 HTTPS 代理，或用 `-cert` 和 `-key` 提供证书。**不要传 `-admin`**：该参数仅用于隔离运行旧版私有 v2，v2 与 v3 不共用登记或邀请。

- 更换主机但保留域名：在新主机部署相同协议并做好 TLS，切换 DNS；旧登记和未用邀请不迁移。节点重新登记后可用，已建立的直连不经过服务。
- 更换域名：电脑执行 `one2all signal use https://新域名`，手机保存相同默认地址，再长按对应电脑 → **改用当前信令**。双方保留原 v3 密钥。仅改手机默认服务不会自动迁移任何旧电脑。
- 重启服务会清空等待中的邀请和在线登记；不会撤销设备授权。卸载时先 `sudo systemctl disable --now one2all-hub`，再按需清理单元文件 `/etc/systemd/system/one2all-hub.service` 及程序 `/usr/local/lib/one2all/v0.7.0/one2all-hub`，运行 `sudo systemctl daemon-reload`。妥善保管证书私钥。

详见[协议与验收](../docs/mesh-preview.md)和[撤权说明](../SECURITY.md)。
