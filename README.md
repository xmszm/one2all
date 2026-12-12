<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="app/brand/dark.svg">
    <img src="app/brand/light.svg" width="100" height="100" alt="">
  </picture>
  <br>one2all
</h1>

用 Android 手机接回自己电脑上正在运行的终端。出门前在工作站启动构建，之后从手机查看输出、切换会话，或者只看一眼 CPU 和内存。**不传桌面画面，也不需要在电脑上预装 SSH 服务。**

[下载 Android APK（v0.6.2 · ARM64）](https://github.com/xmszm/one2all/releases/download/v0.6.2/io.github.xmszm.one2all-0.6.2-android-arm64.apk) · [安卓发布页及校验文件](https://github.com/xmszm/one2all/releases/tag/v0.6.2) · [电脑端与 Hub](https://github.com/xmszm/one2all/releases/tag/v0.6.0) · [自建 Hub](hub/README.md) · [安全说明](SECURITY.md) · [MIT](LICENSE)

<p align="center">
  <img width="31%" src="docs/images/devices.png" alt="设备列表与上次会话">
  <img width="31%" src="docs/images/terminal.png" alt="手机终端和常用按键">
  <img width="31%" src="docs/images/monitor.png" alt="工作站 CPU 趋势和资源详情">
</p>

界面由 MyGo 原生 UI 渲染，截图使用演示数据。当前安卓端为 **v0.6.2 预览版**，电脑端与 Hub 沿用 **v0.6.0**，APK 使用 one2all 独立发布签名，非商店发行版。

## 安卓升级

**v0.6.2 沿用 v0.5.2 的包名和签名，可从 v0.5.2、v0.6.0 或 v0.6.1 覆盖升级，不会覆盖 v0.5.1 或更早版本。** 以下迁移提醒仅适用于旧包。 新包名为 `io.github.xmszm.one2all`，与旧版同名同图标，可在系统应用信息中核对版本。请保留旧版；本机身份、配对、模型密钥和设置不会自动迁移。新应用需要重新配对电脑。自建 Hub 绑定旧手机指纹，切换管理员前请先确认旧身份仍可用。

如果手机出现高风险告警，请暂停安装，不要关闭安全检查，也不要卸载旧版。详情见 [安全说明](SECURITY.md)。

打开 **设置 → 版本更新** 可离线阅读说明或手动检查 GitHub Releases。启动时检查默认关闭，开启后每天最多自动检查一次。v0.5.1 已移除 v0.5.0 的应用内 APK 下载、安装功能及相应权限，改为点击后打开 GitHub 发布页。

**信令服务**：在设置中选「one2all」使用固定域名 `mqtt.xmszm.top:8883`（需域名所有者部署，非公共账号）；选「自定义」可使用 [flespi](docs/mqtt.md#flespi)、通用 MQTT 或临时 Hub。测试通过后，新邀请会默认使用所选地址。可随时切回原有设置，不改写旧设备的信令、配对或会话。没有内置的共享公网账号。自建可参考 [Mosquitto 通用部署及迁移](deploy/mqtt/README.md)。

**跨网常驻**：[配置 EMQX Cloud 或其他 MQTT TLS 服务](docs/mqtt.md)，无需另建 Hub。手机和电脑各用一个客户端账号，授权一次后可关闭配对窗口。旧的局域网节点不会被自动重启。

**临时共享**：[Linux 信令 Hub 一键安装](hub/README.md#linux-一键安装)，支持独立 HTTPS 域名或已有反向代理，无需 Docker。此版不再提供数据中继，公网可用性取决于两端的直连条件。

## 第一次连接

1. 在 Android 8.0 或更高版本的 ARM64 手机上安装 APK。手机和电脑连到同一个可信局域网。
2. 打开 **电脑 → 添加电脑 → 局域网**。按电脑系统选 **Windows** 或 **Mac / Linux**，点 **复制命令**。保持这个面板打开。
3. 在自己电脑的 **CMD / PowerShell** 或 **macOS / Linux 终端**粘贴运行。命令会从本仓库对应版本的 GitHub Release 下载脚本和电脑端，分别验证 SHA-256，不需要安装 Git、Go 或预先配置 `one2all` 命令。
4. 核对电脑显示的手机指纹与手机上的指纹完全一致，再输入 `yes`。配对成功后，点设备名称进入终端；点右侧 **监控** 查看负载；点终端顶部设备名切换会话。

> **只执行自己手机刚生成的命令。** 该命令包含 10 分钟有效的邀请，可能留在剪贴板和终端历史中，请勿转发。配对成功后，手机获得当前电脑用户的 Shell、命令执行和文件访问权限。邀请过期不会撤销已有授权。请使用普通用户，不要以管理员或 root 身份运行。

**电脑不能访问 GitHub？** 在其他设备下载对应的 [电脑端和 SHA256SUMS.txt](https://github.com/xmszm/one2all/releases/tag/v0.6.0)，核对哈希后复制到目标电脑，重命名为 `one2all.exe` 或 `one2all`，Unix 上执行 `chmod u+x one2all`。手机点 **仅复制 one2all 短命令**。如果没有配置 PATH，把开头的 `one2all` 改为 `.\one2all.exe`（PowerShell）或 `./one2all`（Unix）。局域网配对和连接本身不经过 GitHub，也不依赖 Hub。

## 能做什么

- **手动终端**：电脑端使用 PTY / ConPTY，手机绘制 VT 字符网格。支持中文输入、整句编辑、常用控制键、缩放和历史回看。手机断线不结束命名会话，重连时回放最近 256 KiB；电脑端进程重启后不能恢复原进程。
- **设备监控**：约每 2 秒更新 CPU、内存、网络、磁盘、运行时间和会话列表。以 SSH 主机指纹识别设备，重新配对同一主机可更新地址，不是自动发现新 IP。
- **可选的手机 Agent**：向你配置的模型询问“工作站上有哪些会话？”或“哪台机器在线？”。工具只支持连接检查、状态和会话摘要，不执行模型生成的任意命令。支持 OpenAI Responses、Anthropic Messages、Gemini 和兼容 Chat Completions；不配置模型也能使用终端。

## 连接方式

**MQTT 常驻模式**：第三方信令配对见[配置指南](docs/mqtt.md)。终端、监控和只读 Agent 共享同一身份和线路策略的 SSH 连接。可与已配对 LAN 使用同一节点的会话池。以下两种原有入口仍可单独使用。

| | 局域网 `link` | 跨网络 `join`（预览） |
|---|---|---|
| 网络要求 | 电脑能回连手机，手机能访问电脑 TCP 2222 | 双方能访问同一个 v2 信令 Hub 并建立 UDP 直连 |
| 连接路径 | 手机直接 SSH 到电脑 | Hub 只交换签名信令，SSH 走 P2P 直连 |
| 生命周期 | 后台运行，支持登录自启 | 前台共享，需保持电脑窗口打开，Ctrl+C 结束 |
| 配对 | 手机签收后保存公钥 | 双方确认指纹，仅本次共享，不修改局域网授权 |

优先已配对的局域网地址，跨网只使用 P2P，直连失败不走中继。旧 `join` 前台共享仍使用独立会话进程。v0.4.3 使用旧中继协议，不能与 v2 混用。请同时升级手机、电脑和 [Hub](hub/README.md)，重新生成跨网邀请。更换 Android 包名后需重新配对。

## 下载与管理

| 组件 | 平台 | Release 文件 |
|---|---|---|
| 手机端 | Android ARM64 | [io.github.xmszm.one2all-0.6.2-android-arm64.apk](https://github.com/xmszm/one2all/releases/tag/v0.6.2) |
| 电脑端 | Windows、Linux、macOS | `one2all-系统-架构`，Windows 带 `.exe`，macOS 的系统名为 `darwin` |
| Hub | Linux、Windows | `one2all-hub-系统-架构`，Windows 带 `.exe` |

电脑和 Hub 提供 `amd64`（Intel / AMD 64 位）与 `arm64`。Windows 与 Android 是主要验证平台；Linux 和 macOS 为交叉编译包，未完成全平台真机验证。登录自启采用 Windows 用户启动项、Linux XDG 桌面或 macOS LaunchAgent；无桌面 Linux 不适用。

安装脚本使用当前用户目录，不修改系统 PATH。当前版本可执行文件位置：

- Windows：`$env:LOCALAPPDATA\Programs\one2all\v0.6.0\one2all.exe`
- macOS / Linux：`~/.local/share/one2all/v0.6.0/one2all`

以下示例假设已把可执行文件所在目录加入 PATH，否则请使用完整路径。**管理现有节点时使用启动它的那份程序。**

```text
one2all info             查看配置目录和主机指纹
one2all key list         查看允许的手机公钥
one2all status           打印当前电脑资源数据
one2all mqtt status      查看本机 MQTT 授权
one2all mqtt off         撤销本机 MQTT 授权
one2all autostart off    取消 Windows 登录自启
one2all stop             结束后台节点及其会话
```

手机列表中移除设备不等于电脑撤权。撤权、卸载和故障处理见 [SECURITY.md](SECURITY.md)。

## 从源码构建

需要 Go 1.27.5 或更新版本。四个模块通过本地 `replace` 共享 `core`，请克隆完整仓库。以下为 Bash 示例：

```sh
git clone -b master https://github.com/xmszm/one2all.git
cd one2all
mkdir -p bin
go build -C node -o ../bin/one2all .
go build -C hub -o ../bin/one2all-hub .
for mod in core node hub app; do (cd "$mod" && go test ./... && go vet ./...) || exit 1; done
```

手机端使用 [MyGo](https://github.com/egoist/mygo) 原生 UI 和 [cvt](https://charm.land/cvt) 终端模拟器。安装 Android SDK、NDK 和 JDK 17+ 后：

```sh
cd app
go tool mygo doctor
go tool mygo vet .
cd ..
python scripts/package.py android
```

打包脚本需要 Python 3.10+，会同时添加 Android 深色桌面图标。直接运行 MyGo CLI 可构建仅含默认桌面图标的开发版。本地开发签名 APK 位于 `app/build/android/`，与 GitHub 的发布签名不相同，不能相互覆盖。若要发布自己的安装脚本、电脑端与手机端，请先看 [版本打包](docs/releasing.md)，不要把开发签名当成正式商店签名。

## 开源许可

one2all 项目代码采用 [MIT License](LICENSE)。第三方依赖保留各自许可证，发行包附 `THIRD_PARTY_NOTICES.txt`。[MyGo 项目技能](.agents/skills/SOURCE.mygo-skills.txt) 按 [原 MIT 许可](.agents/skills/LICENSE.mygo-skills) 分发。
