# 自建通用 MQTT 信令（单管理员，多台电脑）

这是可选方案。租用兼容的 [MQTT 5 服务](../../docs/mqtt.md)时不需要执行这些步骤。这里用 [Eclipse Mosquitto](https://hub.docker.com/_/eclipse-mosquitto/) 做私有 Broker，支持已有 v0.6.0 节点，不依赖 EMQX、HiveMQ 或 one2all Hub。只处理邀请和直连协商，不提供 SSH、文件或监控中继。

## 固定域名快速部署（仅域名所有者）

1. 将 `mqtt.xmszm.top` 的 `mqtt` 主机记录设为 A → 自有 Linux 服务器公网 IPv4，不走 HTTP CDN。只在正确配置 IPv6 时添加 AAAA。放行 TCP 8883。安装 Docker、Compose、OpenSSL，若无现成证书还需 Certbot 以及公网可达且空闲的 TCP 80 做 HTTP-01 验证。
2. 在可信的源码目录 `deploy/mqtt` 运行 `sudo sh setup.sh start`。它优先使用 `private/` 里的现有证书，其次读取 `/etc/letsencrypt/live/mqtt.xmszm.top/`。都没有时会先问你是否运行 Certbot。按提示分别设置 `phone`、`pc01` 密码，自动生成主题权限、拉取镜像、启动服务。再次执行不会覆盖已有账号密码。不要同时运行多个安装命令。只在管理员控制的目录执行，不要使用其他用户可写的源码或 `.env`。
3. 手机 v0.6.2 → **设置 → 信令服务 → one2all**，只填 `phone` 密码，测试并保存。电脑首次执行邀请后用 `pc01` 和电脑专用密码。此处仅预填域名、端口、用户名，不提供凭据或可用性承诺。

已有网站占用 80 时不要停站；使用现有证书管理方式，先运行下方的 `setup.sh cert` 传入对应文件，再执行 `start`。证书续期后需重新导入并重启信令，见下方维护说明。脚本不会修改 DNS 或防火墙，也不会替你配置自动续期。没有该域名控制权的用户，请选择下方自有域名方式或 [第三方托管](../../docs/mqtt.md#flespi)。

## 先确定一个长期不变的入口

在自己控制的 Linux 主机上准备 Docker Engine、Compose v2 或更高、OpenSSL、一个域名和匹配的受信 TLS 证书（完整链及对应的无口令 PEM 私钥）。DNS 直接指向服务器，或使用支持原始 MQTT TLS 的四层入口。不要将 HTTP 反向代理地址或普通 CDN 地址当作 MQTT 域名。公网只需给信令放行 TCP 8883，不开放 1883、2222 或 Docker 管理端口。不要把证书私钥、密码文件、邀请发到 GitHub。

以下命令从可信源码目录运行；在执行 sudo 之前检查文件，确保目录没有其他用户的写权限。脚本限制账号名为 `phone` 和 `pc` 加数字，按角色生成 ACL。一个部署只给一个管理员家庭或团队使用，不适合互不信任的多租户共用。主机应预留 UID/GID 1883 给容器，不适合启用 user namespace 映射且未调整权限的环境。

```sh
cd deploy/mqtt
sudo docker compose pull
sudo sh setup.sh cert /etc/letsencrypt/live/mqtt.example.com/fullchain.pem /etc/letsencrypt/live/mqtt.example.com/privkey.pem
sudo sh setup.sh user phone
sudo sh setup.sh user pc01
sudo docker compose up -d
sudo docker compose ps
```

将示例域名和路径替换为自己的。两条 `user` 命令分别交互输入不同的强密码，不把密码作为命令参数。优先使用主机上的 `mosquitto_passwd`（2.0 系列）；没有时用同一 Docker 镜像临时生成密码哈希。不要并发运行 `setup.sh`。如果需更改外部端口，在此目录创建 `.env` 写入 `MQTT_PORT=自选端口号`，并把最终端口一起填写到手机上。服务不保留离线会话或历史消息，私有配置保存在当前目录的 `private/` 下。

## 验证与使用

1. 在其他网络验证证书，替换示例域名：
   ```sh
   openssl s_client -connect mqtt.example.com:8883 -servername mqtt.example.com -verify_hostname mqtt.example.com -verify_return_error </dev/null
   ```
2. 手机 v0.6.1：**设置 → 信令服务 → 自定义 → MQTT 常驻**，填 `mqtt.example.com:8883`、`phone`、手机端密码，点「测试并保存」。只验证 TLS、登录和手机端一次性订阅，不发送邀请，也不验证电脑权限或打洞。v0.6.0 可以在「添加电脑 → MQTT」手动填写。
3. 「添加电脑」生成邀请，在自己电脑上核对域名，使用 `pc01` 的独立凭据并核对双方指纹。额外电脑用 `sudo sh setup.sh user pc02` 等，随后重启信令服务。若需要断网直连，另外做一次局域网配对。
4. 确认手机可以通过蜂窝网络重新建立直连。受运营商 NAT 或 UDP 限制时可能失败，不能把测试登录成功当作 P2P 成功。

## 维护和迁移

- 证书是**复制**到 `private/` 的。续期后再次执行 `setup.sh cert`，并执行 `sudo docker compose restart signal`。账号增删或改密后同样重启。`sudo docker compose logs --tail 40 signal` 查看错误。`sudo docker compose down` 停服，保留配置。
- `sudo sh setup.sh remove pc01` 删除电脑 MQTT 账号；在电脑上还要执行 `one2all mqtt off` 撤销绑定。仅停 Broker 不会断开既有 P2P 会话。单独的 LAN 授权另行撤销。
- **换主机不换入口**：新主机使用相同域名、端口、账号、密码、ACL、可信证书（可续签）。安全迁移 `private/` 并保留权限，先验证新主机再切 DNS。已有授权绑定的是地址和设备公钥，不依赖特定 Broker 厂商。新旧服务分流期间可能无法建立新连接；确认两端重新注册后再下线旧主机。临时邀请需要重新生成。
- **换域名、端口或协议**：自定义设置只用于新邀请，不修改原有绑定。请保持旧信令可用，逐台保存工作、在电脑撤销原 MQTT 绑定，再用新服务重新邀请。若尚未完成迁移就停掉旧服务，未迁移设备将无法通过旧信令重连。旧版 `join` 仅支持 one2all HTTPS Hub 临时共享，不是本 Broker 的接口。

配置参考：[Mosquitto 配置](https://mosquitto.org/man/mosquitto-conf-5.html) · [Docker 镜像与用户权限](https://github.com/eclipse-mosquitto/mosquitto/blob/master/docker/generic/README.md)。
