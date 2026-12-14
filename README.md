<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="app/brand/dark.svg">
    <img src="app/brand/light.svg" width="100" height="100" alt="">
  </picture>
  <br>one2all
</h1>

用 Android 手机接回自己电脑上正在运行的终端。出门前在工作站启动构建，之后从手机查看输出、切换会话，或者只看一眼 CPU 和内存。**不传桌面画面，也不需要在电脑上预装 SSH 服务。**

[下载 Android APK（v0.7.3 · ARM64）](https://github.com/xmszm/one2all/releases/download/v0.7.3/io.github.xmszm.one2all-0.7.3-android-arm64.apk) · [安卓发布页及校验文件](https://github.com/xmszm/one2all/releases/tag/v0.7.3) · [电脑端与 Hub](https://github.com/xmszm/one2all/releases/tag/v0.7.0) · [自建 Hub](hub/README.md) · [安全说明](SECURITY.md) · [MIT](LICENSE)

<p align="center">
  <img width="31%" src="docs/images/devices.png" alt="设备列表与上次会话">
  <img width="31%" src="docs/images/terminal.png" alt="手机终端和常用按键">
  <img width="31%" src="docs/images/monitor.png" alt="工作站 CPU 趋势和资源详情">
</p>

界面由 MyGo 原生 UI 渲染，截图使用演示数据。手机端为 **v0.7.3 预览版**，电脑端和 Hub 沿用 **v0.7.0**，APK 使用 one2all 独立发布签名，非商店发行版。

## 安卓升级

**v0.7.3 沿用 v0.5.2 起的包名和签名，可从 v0.6.x、v0.7.0～v0.7.2 覆盖升级，不覆盖 v0.5.1 及更早的旧包。** 旧局域网记录保留。此前使用 MQTT 的电脑需在旧版执行 `one2all mqtt off` 并撤销服务商凭据，保存工作、用旧程序关闭自启和停止旧节点，再用 v0.7.0 重新邀请。新程序不读取旧账号，也不自动删除旧配置或停止原进程。

如果手机出现高风险告警，请暂停安装，不要关闭安全检查，也不要卸载旧版。详情见 [安全说明](SECURITY.md)。

打开 **设置 → 版本更新** 可离线阅读说明或手动检查 GitHub Releases。启动时检查默认关闭，开启后每天最多自动检查一次。v0.5.1 已移除 v0.5.0 的应用内 APK 下载、安装功能及相应权限，改为点击后打开 GitHub 发布页。

**跨网使用 Signal v3**：免账号，不需要用户名、密码、Token 或填写 IP。`mqtt.xmszm.top` 仅是保留的域名，协议是 WSS 443。可以在「设置 → 信令服务 → 内置信令 → 测试内置信令」验证实际 WebSocket 握手，不会创建邀请或授权设备。也可以用局域网或[自建 Signal v3](hub/README.md)。设置 → 信令服务可切换自定义 HTTPS 地址；普通用户无需改设置。没有数据中继。

**免费试用信令**：[一键部署到 Render Free](https://render.com/deploy?repo=https://github.com/xmszm/one2all) · [配置与免费限制](hub/README.md#render-免费部署测试用)。维护者部署一次即可，普通用户无需 Render 账号。免费服务可能休眠，冷启动请先访问健康检查。

## 第一次连接

1. 在 Android 8.0 或更高版本的 ARM64 手机上安装 APK。「电脑 → 添加电脑」默认跨网络，点击「生成在线邀请」。只需要同一 Wi-Fi 时可选「局域网」，不依赖信令。
2. 新电脑选 **Windows** 或 **Mac / Linux** → **复制一键安装并配对**。在普通用户的 PowerShell（`irm` 开头，82 字符）或 Linux / macOS 交互终端（`curl` 开头，81 字符）粘贴。长度按内置跨网邀请计算，局域网和自定义信令邀请会更长。无需预装 one2all、Git、Go 或 SSH。命令会运行 GitHub Pages 的[版本化引导脚本](pages/1/)，由脚本检测架构并校验电脑程序的 SHA-256。**使用 CMD 或想先验证脚本本身，请选「复制双重校验命令」**。已经能直接运行 `one2all` 时，可选 **复制短命令**，内置跨网邀请仅 40 字符。
3. 电脑核对手机公钥指纹和权限，输入 `yes`，按提示选择是否登录自启。跨网邀请还需在手机核对电脑指纹后批准。配对完成后可关闭配对窗口，电脑后台运行。下次手机点击电脑连接，无需重复配对。未部署或网络受限时不保证跨网直连。

> **只执行自己手机刚生成的命令。** 该命令包含 10 分钟有效的邀请，可能留在剪贴板和终端历史中，请勿转发。配对成功后，手机获得当前电脑用户的 Shell、命令执行和文件访问权限。邀请过期不会撤销已有授权。请使用普通用户，不要以管理员或 root 身份运行。

**电脑不能访问 GitHub？** 在其他设备下载对应的 [电脑端和 SHA256SUMS.txt](https://github.com/xmszm/one2all/releases/tag/v0.7.0)，核对哈希后复制到目标电脑，重命名为 `one2all.exe` 或 `one2all`，Unix 上执行 `chmod u+x one2all`。手机点 **复制短命令**。如果没有配置 PATH，把开头的 `one2all` 改为 `.\one2all.exe`（PowerShell）或 `./one2all`（Unix）。局域网配对和连接本身不经过 GitHub，也不依赖 Hub。

**排查信令**：健康检查返回 `one2all-signal-v3` 仅表示 HTTP 可用，仍需测试 WebSocket。首次唤醒可能需要约一分钟；新邀请发出前会对 502、503、504 有限重试。出现复制按钮说明邀请已登记。复制后若提示配对中断，请检查电脑终端提示，保持手机面板开启，重新生成并复制新邀请；批准后如未收到确认，先在电脑执行 `one2all signal status`，不要直接重复授权。反馈时只提供报错文字，勿分享邀请命令。

## 能做什么

- **手动终端**：电脑端使用 PTY / ConPTY，手机绘制 VT 字符网格。支持中文输入、整句编辑、常用控制键、缩放和历史回看。手机断线不结束命名会话，重连时回放最近 256 KiB；电脑端进程重启后不能恢复原进程。
- **设备监控**：约每 2 秒更新 CPU、内存、网络、磁盘、运行时间和会话列表。以 SSH 主机指纹识别设备，重新配对同一主机可更新地址，不是自动发现新 IP。
- **可选的手机 Agent**：向你配置的模型询问“工作站上有哪些会话？”或“哪台机器在线？”。工具只支持连接检查、状态和会话摘要，不执行模型生成的任意命令。支持 OpenAI Responses、Anthropic Messages、Gemini 和兼容 Chat Completions；不配置模型也能使用终端。

## 连接方式

| | 局域网 `link` | 跨网络 `pair` |
|---|---|---|
| 网络要求 | 能互相访问的可信局域网 | 同一 Signal v3 服务与 UDP 直连能力 |
| 业务路径 | LAN SSH | WebRTC 直连上的 SSH |
| 授权 | 手机签收后在电脑记住公钥 | 双向指纹确认、独立寻址密钥，单台电脑一个跨网管理员 |
| 生命周期 | 后台运行 | 与局域网共用同一个常驻进程，手机断开后可重连 |

同一电脑按主机指纹合并记录。LAN 与跨网分别授权；要使用两条线路，需在同一可信局域网额外做一次 LAN 配对。优先使用已有 LAN 地址，不可达时再通过信令尝试 P2P。终端、监控、只读 Agent 复用 SSH 连接。旧版 HTTPS v2 的临时 `join` 仅为兼容保留，与 v3 分开运行。详见[协议及测试](docs/mesh-preview.md)。

## 下载与管理

| 组件 | 平台 | Release 文件 |
|---|---|---|
| 手机端 | Android ARM64 | [io.github.xmszm.one2all-0.7.3-android-arm64.apk](https://github.com/xmszm/one2all/releases/tag/v0.7.3) |
| 电脑端 | Windows、Linux、macOS | `one2all-系统-架构`，Windows 带 `.exe`，macOS 的系统名为 `darwin` |
| Hub | Linux、Windows | `one2all-hub-系统-架构`，Windows 带 `.exe` |

电脑和 Hub 提供 `amd64`（Intel / AMD 64 位）与 `arm64`。Windows 与 Android 是主要验证平台；Linux 和 macOS 为交叉编译包，未完成全平台真机验证。登录自启采用 Windows 用户启动项、Linux XDG 桌面或 macOS LaunchAgent；无桌面 Linux 不适用。

安装脚本使用当前用户目录，不修改系统 PATH。当前版本可执行文件位置：

- Windows：`$env:LOCALAPPDATA\Programs\one2all\v0.7.0\one2all.exe`
- macOS / Linux：`~/.local/share/one2all/v0.7.0/one2all`

以下示例假设已把可执行文件所在目录加入 PATH，否则请使用完整路径。**管理现有节点时使用启动它的那份程序。**

```text
one2all info             查看配置目录和主机指纹
one2all key list         查看允许的手机公钥
one2all status           打印当前电脑资源数据
one2all signal status    查看本机跨网授权和信令地址
one2all signal off       撤销本机跨网授权，不影响独立局域网授权
one2all signal use https://signal.example.com    更换 v3 信令，手机上也要长按对应设备更换
one2all autostart off    取消登录自启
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
