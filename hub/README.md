# one2all Signal v3 · 免账号信令

普通用户不需要部署服务、注册、申请 Token 或填写管理员指纹。由运营者为所有用户部署一次。默认地址 `https://mqtt.xmszm.top`，实际连接 `wss://mqtt.xmszm.top/one2all/v3`（TCP 443）。`mqtt` 只是保留的子域名，不是协议。无需 Broker、数据库或 8883 端口。**这个地址预置于应用，不代表服务已经上线。**

## Render 免费部署（测试用）

[一键部署 Signal v3 到 Render](https://render.com/deploy?repo=https://github.com/xmszm/one2all)

1. 维护者登录 Render，选择 Hobby 工作区，核对仅创建一个 **Free Web Service**，不创建数据库、付费磁盘或其他服务。点击部署前检查费用预览。仓库根目录的 [render.yaml](../render.yaml) 默认新加坡区、单实例、关闭自动部署。若按钮无法识别仓库，使用 New → Blueprint 选择本仓库的 `master` 分支。此模板从源码编译，无需下载 Release 的 Hub 或重新安装手机端。
2. 部署为 Live 后，打开控制台分配的 `https://实际服务名.onrender.com/one2all/healthz`，预期 `one2all-signal-v3`。v0.8.0 起可查看响应头 `X-One2all-Version` 或执行 `one2all-hub version`，协议号不是程序版本。发布新版不会自动升级已有实例。先在手机「设置 → 信令服务 → 自定义」填 HTTPS 根地址，**不要带路径**，测试并保存。若只做临时验证，可不购买域名。想使用内置地址的用户建议在第 3 步完成后再配对，避免迁移。
3. 仅域名所有者需要做：在服务 **Settings → Custom Domains** 添加 `mqtt.xmszm.top`，在 DNS 控制台将子域 `mqtt` 的 CNAME 指向实际的 `xxx.onrender.com`（不带 `https://` 或路径，不与同名 A/AAAA 记录冲突）。在 Render 中验证域名，等待 TLS 签发，再验证 `https://mqtt.xmszm.top/one2all/healthz`。手机选「内置信令」即可。不要把免费的临时实例域名写进 APK；若删除实例，先移除对应 CNAME，防止悬空解析。

Render 边缘终止 TLS，平台内部按 `PORT` 转发到 `-render` 模式的 HTTP 监听。不要在普通服务器手动模拟该环境；普通服务器使用下方 TLS 或回环代理部署。不要配置多实例，寻址状态只存在单进程内。Render 可能重启服务，未开始握手的新版手机会尝试在原期限内恢复邀请，电脑会重新登记。

免费额度按工作区共享，每月 750 实例小时；连续 15 分钟无入站流量可休眠，首次唤醒约一分钟。冷启动可能超过客户端握手时限，请先打开健康检查，待返回后重试。出站带宽和构建分钟另计，绑定支付方式时超出额度可能收费；不接受费用时请核对工作区计费和限额。Hobby 包含的自定义域名数量有限。免费计划不适合作为有可用性承诺的生产服务。

**已有实例升级**：在 Render 控制台确认分支为 `master` 后，选择 Manual Deploy → Deploy latest commit。默认模板关闭自动部署。部署后检查 `/one2all/healthz` 的 `X-One2all-Version` 响应头。v0.8.4 起 Hub 和电脑同时更新后，电脑定期通过原有 WSS 连接确认注册仍有效。只回送一次性检查 ID，不接受额外载荷，不转发给手机。旧服务仍使用控制帧 Ping；不承诺免费实例永不休眠。服务重启会丢失内存登记，既有直连不依赖它，电脑自动重新登记。

官方说明：[免费限制](https://render.com/docs/free) · [WebSocket](https://render.com/docs/websocket) · [自定义域名](https://render.com/docs/custom-domains) · [子域 DNS](https://render.com/docs/configure-other-dns)。

## Linux 一键安装

适用于 Linux AMD64 / ARM64、systemd、curl、sha256sum。将域名的 A 记录指向自己的服务器；仅在 IPv6 正常时配置 AAAA。选择以下一种方式：

- 独立站点：TCP 443 对公网开放且空闲，DNS 直达此机。确认同意 [Let's Encrypt 条款](https://letsencrypt.org/repository/) 后使用 `--accept-tos`。使用 TLS-ALPN-01 自动申请、续期，证书保存在 `/var/lib/one2all-hub/certs`。
- 已有 HTTPS 网站或反向代理：把命令末尾改为 `--proxy`，仅监听 `127.0.0.1:8787`，由现有代理管理 TLS 和路由。不要停止已有网站。

下面命令适用于默认域名的维护者。自建请把 `--domain mqtt.xmszm.top` 替换为自己的域名。可以追加 `--check` 仅验证下载。脚本不会改 DNS、防火墙或现有网站，不覆盖已安装服务。请先审阅 [脚本源码](../scripts/install-hub.sh)，实际下载的是 Release 中填入二进制摘要的文件。

```sh
( set -eu; f=$(mktemp); trap 'rm -f "$f"' EXIT; curl -q -fsSL --proto '=https' --proto-redir '=https' https://github.com/xmszm/one2all/releases/download/v0.8.4/install-hub.sh -o "$f"; printf '%s  %s\n' '53bbc8ee97191337aa7cb433ea476c9986214cc117fa681bebe154fbe1cec7ff' "$f" | sha256sum -c -; sudo sh "$f" --domain mqtt.xmszm.top --accept-tos )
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

预期 `one2all-signal-v3`。v0.8.0 起可查看响应头 `X-One2all-Version` 或执行 `one2all-hub version`，协议号不是程序版本。发布新版不会自动升级已有实例。手机「设置 → 信令服务 → 自定义」填写 `https://你的域名`，测试并保存可验证真实 WSS v3 挑战；HTTP 健康检查不能代替 WebSocket 验证。真实直连还需在两端实际网络验证 UDP。手动运行可直接使用 `one2all-hub -listen 127.0.0.1:8787` 配合 HTTPS 代理，或用 `-cert` 和 `-key` 提供证书。**不要传 `-admin`**：该参数仅用于隔离运行旧版私有 v2，v2 与 v3 不共用登记或邀请。

- 更换主机但保留域名：在新主机部署相同协议并做好 TLS，切换 DNS；旧登记和未用邀请不迁移。节点重新登记后可用，已建立的直连不经过服务。
- 更换域名：电脑执行 `one2all signal use https://新域名`，手机保存相同默认地址，再长按对应电脑 → **改用当前信令**。双方保留原 v3 密钥。仅改手机默认服务不会自动迁移任何旧电脑。
- 重启服务会清空等待中的邀请和在线登记；不会撤销设备授权。卸载时先 `sudo systemctl disable --now one2all-hub`，再按需清理单元文件 `/etc/systemd/system/one2all-hub.service` 及程序 `/usr/local/lib/one2all/v0.8.4/one2all-hub`，运行 `sudo systemctl daemon-reload`。妥善保管证书私钥。

详见[协议与验收](../docs/mesh-preview.md)和[撤权说明](../SECURITY.md)。
