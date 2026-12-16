<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="app/brand/dark.svg">
    <img src="app/brand/light.svg" width="100" height="100" alt="">
  </picture>
  <br>one2all
</h1>

用 Android 手机接回自己电脑上正在运行的终端。出门前在工作站启动构建，之后从手机查看输出、切换会话，或者只看一眼 CPU 和内存。**不传桌面画面，也不需要在电脑上预装 SSH 服务。**

[下载 Android APK（v0.8.8 · ARM64）](https://github.com/xmszm/one2all/releases/download/v0.8.8/io.github.xmszm.one2all-0.8.8-android-arm64.apk) · [安卓发布页及校验文件](https://github.com/xmszm/one2all/releases/tag/v0.8.8) · [电脑端与 Hub](https://github.com/xmszm/one2all/releases/tag/v0.8.8) · [自建 Hub](hub/README.md) · [安全说明](SECURITY.md) · [MIT](LICENSE)

<p align="center">
  <img width="31%" src="docs/images/devices.png" alt="设备列表与上次会话">
  <img width="31%" src="docs/images/terminal.png" alt="手机终端和常用按键">
  <img width="31%" src="docs/images/monitor.png" alt="工作站 CPU 趋势和资源详情">
</p>

界面由 MyGo 原生 UI 渲染，截图使用演示数据。手机端、电脑节点、Hub 和安装脚本统一为 **v0.8.8 预览版**，APK 使用 one2all 独立发布签名，非商店发行版。

## 安卓升级

**v0.8.8 沿用 v0.5.2 起的包名和签名，可从 v0.6.x、v0.7.0～v0.8.7 覆盖升级，不覆盖 v0.5.1 及更早的旧包。** 旧局域网记录保留。此前使用 MQTT 的电脑需在旧版执行 `one2all mqtt off` 并撤销服务商凭据，保存工作、用旧程序关闭自启和停止旧节点，再用 v0.8.8 重新邀请。新程序不读取旧账号，也不自动删除旧配置或停止原进程。

如果手机出现高风险告警，请暂停安装，不要关闭安全检查，也不要卸载旧版。详情见 [安全说明](SECURITY.md)。

从 v0.7.3 或更早的同包名版本首次升级，请在上方下载 APK 覆盖安装。自 v0.8.0 起，进入 **设置 → 版本更新** 即检查，只显示可用新版本的变化，不再跳转网页。点「下载更新」下载至应用私有缓存，核验通过后点「安装更新」，由 Android 系统提示安装。系统可能要求授权此来源；请先核实来源和风险提示，不要关闭安全检查。启动时检查默认关闭，开启后每天最多自动检查一次，不自动下载。默认接收预览版。

**GitHub 下载慢？** v0.8.4 起可在更新页面打开「下载加速」。默认关闭，开启后优先从第三方 [gh-proxy.com](https://gh-proxy.com/docs/github-accelerator) 获取公开安装包，网络错误时尝试 GitHub；不会用它获取可信摘要、执行脚本或传递配对数据。镜像不保证可用或更快。下载中断可重试，应用私有缓存中的未完成部分保留约一天，按版本文件的 SHA-256 识别。电脑更新支持 `one2all update --accelerated`，同次下载可以续传。首装引导和旧客户端仍走原来的渠道。

**跨网使用 Signal v3**：免账号，不需要用户名、密码、Token 或填写 IP。可以在「设置 → 连接设置 → 默认 → 测试连接」验证实际 WebSocket 握手，不会创建邀请或授权设备。也可以用局域网或[自建 Signal v3](hub/README.md)。设置 → 连接设置可切换自定义 HTTPS 地址；普通用户无需改设置。没有数据中继。

**免费试用信令**：[一键部署到 Render Free](https://render.com/deploy?repo=https://github.com/xmszm/one2all) · [配置与免费限制](hub/README.md#render-免费部署测试用)。维护者部署一次即可，普通用户无需 Render 账号。免费服务可能休眠，冷启动请先访问健康检查。

## 第一次连接

1. 在 Android 8.0 或更高版本的 ARM64 手机上安装 APK。「电脑 → 添加电脑」默认跨网络，点击「生成在线邀请」。只需要同一 Wi-Fi 时可选「局域网」，不依赖信令。
2. 新电脑选 **Windows** 或 **Mac / Linux** → **复制一键安装并配对**。在普通用户的 CMD / PowerShell（76 字符）或 Linux / macOS 交互终端（65 字符）粘贴。长度按内置跨网邀请计算。无需预装 one2all、Git、Go 或 SSH。命令运行 GitHub Pages 的[版本化脚本](pages/a/)，检测架构并校验程序 SHA-256。若要先校验脚本本身，选 **复制双重校验命令**。
3. **电脑已安装**：直接执行 `one2all <六位短码>`（不用输入尖括号，也不需要写 `pair`），或在手机点「复制短命令」。核对手机指纹后输入 `yes` 授权并登录自启，或输入 `manual` 不新增自启。内置信令还可用 `one2all pair` 交互输入自己手机的短码，提交即授权并设置登录自启。不要使用别人发来的短码。自定义信令请复制带地址的完整命令；旧版 `o2p3:` 邀请仍需双端确认。
4. 配对完成后电脑可后台运行，以后从手机点电脑直接连接。已有 v3 授权无需重新配对。跨网打洞受网络策略影响，不提供中继。

> **只执行自己手机刚生成的命令。** 跨网短码最多 5 分钟、一次握手有效；独立局域网邀请最多 10 分钟。命令可能留在剪贴板和终端历史中，请勿转发。关闭面板取消等待，切换应用后将尝试恢复尚未握手的原短码，不会自动替换已复制命令；进程被系统回收、已开始握手后断线或过期须重新生成。配对允许手机以当前电脑用户身份使用 Shell、命令和文件。请勿以管理员或 root 身份运行。短码握手为未经独立审计的实验性功能，详见 [安全说明](SECURITY.md)。

**Windows 提示旧节点正在运行？** v0.8.1 起跨网配对会核对本机身份、端口、当前用户、进程路径和看门狗关系。对于由旧版 `one2all.exe` 按默认设置启动的早期节点，会显示旧路径并要求输入 `upgrade`。请先保存工作：切换会终止旧终端，无法迁移运行中的任务。回车取消，不会停止旧进程。确认切换后仍须完成配对授权，取得有效授权后才实际切换。保留主机密钥和已有局域网授权；匹配的默认登录启动项在成功后指向新版。未知服务、非默认参数及旧 MQTT 节点不自动接管。若命令仍指向旧目录，用 `Get-Command one2all` 查看路径并改用新版完整路径。

**电脑不能访问 GitHub？** 在其他设备下载对应的 [电脑端和 SHA256SUMS.txt](https://github.com/xmszm/one2all/releases/tag/v0.8.8)，核对哈希后复制到目标电脑，重命名为 `one2all.exe` 或 `one2all`，Unix 上执行 `chmod u+x one2all`。手机点 **复制短命令**。如果没有配置 PATH，把开头的 `one2all` 改为 `.\one2all.exe`（PowerShell）或 `./one2all`（Unix）。局域网配对和连接本身不经过 GitHub，也不依赖 Hub。

**从手机更新电脑**：设备卡片显示后台节点上报的实际版本，不是 PATH 中某个程序的版本。第一次请先在电脑保存工作、停止旧版，执行 `one2all update`，按提示用新版路径运行 `one2all start`。旧版遇到 `.previous` 备份时请先另存备份，不要删除密钥或重新配对。自 v0.8.5 起，管理员手机可在「监控 → 电脑端 one2all → 检查更新」核对目标版本并确认升级（含预览版）。确认后电脑独立从官方仓库下载并验证，退出页面不代表取消。升级会短暂断开，重新收到新版本的监控才算完成。前台运行、独立 LAN 授权和未受看门狗管理的启动方式仍需电脑操作。

**升级时保留终端**：手机和后台节点都升级到 v0.8.6 或更新版本后，在「监控」确认出现「升级时保留终端会话」。之后从这里更新电脑端，独立看门狗继续托管 PTY / ConPTY，保留进程、工作目录、环境和最近输出。网络会短暂断开，手机开启自动重连后可接回原会话。SFTP 和临时执行的命令结束前不会切换版本。新版节点未能通过启动确认时尝试恢复旧版；托管进程在全部保留会话自然结束且节点空闲后再更新。

**首次迁移例外**：v0.8.5 及更早节点中的旧终端无法交给独立进程。请等任务完成、保存工作并退出终端后再升级；仅关闭手机页面不等于退出任务。不要为了更新正在托管任务的节点执行 `one2all stop`。手动停止、电脑重启、托管进程本身崩溃均不能保留原进程。命令行 `one2all update` 仍是停机更新入口。

**QUIC 直连**：v0.8.8 起，手机与后台节点都升级后，新建的 v3 跨网连接优先尝试 IPv4 ICE + QUIC。无需更换信令服务或重新配对，也不要求设备拥有独享公网地址。显示 `P2P · QUIC` 或 `P2P · WebRTC` 表示实际所选协议。新旧版本混用仍可走 WebRTC。已有健康连接保持原线路；局域网优先策略不变。两条跨网线路都依赖可用的 UDP 直连路径，不能保证所有网络都打通。

**如何读延迟？** 设备卡片显示最近 3 次 SSH 往返的中位数。监控中还可查看这组的峰值，P2P 有数据时另列 QUIC 平滑往返或 WebRTC 的最近一次 ICE 往返；采样时刻不同。后者持续偏高时可对比 Wi-Fi 和移动数据；只有 SSH 偏高时检查丢包重传、大量终端输出或传输任务。两者都不包括信令建连时间。

**怎么确认跨网是否连通？** 点设备右侧「监控 → 测试 P2P 直连」。测试单独走信令协商和 SSH 握手，不发送命令、不打开终端、不复用局域网连接池。想确认蜂窝网络下的打洞效果，请关闭手机 Wi-Fi 后测试。同一 Wi-Fi 测试即使通过，ICE 仍可能选用局域网内的直连地址。

**已配对但不能使用终端？** 不要重复配对或撤销授权。点设备右侧「监控」查看原因。电脑未上线时检查节点运行状态及双方信令地址；信令超时时先同步手机和电脑系统时间，再在设置中测试信令。请确认实际运行的节点也已更新。已完成协商但直连失败时，检查两端网络是否允许 UDP，或在可信 Wi-Fi 另行添加局域网授权。指纹改变或授权校验失败时停止重连并核实身份。仅有设备记录、已保存授权或 HTTPS 可达，都不等于 SSH 已连通。

**排查信令**：健康检查返回 `one2all-signal-v3` 仅表示 HTTP 可用，仍需测试 WebSocket。首次唤醒可能需要约一分钟；新邀请发出前会对 502、503、504 有限重试。出现复制按钮说明邀请已登记。复制后若提示配对中断，请检查电脑终端提示，保持手机面板开启，重新生成并复制新邀请；批准后如未收到确认，先在电脑执行 `one2all signal status`，不要直接重复授权。反馈时只提供报错文字，勿分享邀请命令。

## 能做什么

- **手动终端**：电脑端使用 PTY / ConPTY，手机绘制 VT 字符网格。支持中文输入、整句编辑、常用控制键、缩放和历史回看。手机断线不结束命名会话，重连时回放最近 256 KiB；独立会话宿主存活时可跨节点重启恢复，电脑关机后不保留。
- **设备监控**：约每 2 秒更新 CPU、内存、网络、磁盘、运行时间和会话列表。以 SSH 主机指纹识别设备，重新配对同一主机可更新地址，不是自动发现新 IP。
- **可选的手机 Agent**：向你配置的模型询问“工作站上有哪些会话？”或“哪台机器在线？”。工具只支持连接检查、状态和会话摘要，不执行模型生成的任意命令。支持 OpenAI Responses、Anthropic Messages、Gemini 和兼容 Chat Completions；不配置模型也能使用终端。

## 连接方式

| | 局域网 `link` | 跨网络 `pair` |
|---|---|---|
| 网络要求 | 能互相访问的可信局域网 | 首次配对使用同一 Signal v3 服务；已配对可在同一 IPv4 局域网直接连接 |
| 业务路径 | LAN SSH | 同网优先 LAN SSH；跨网优先 ICE + QUIC 上的 SSH，兼容 WebRTC |
| 授权 | 手机签收后在电脑记住公钥 | 电脑核对手机指纹并确认、独立寻址密钥，单台电脑一个跨网管理员 |
| 生命周期 | 后台运行 | 与局域网共用同一个常驻进程，手机断开后可重连 |

同一电脑按主机指纹合并记录。自 v0.8.3 起，手机和默认配置的电脑节点都升级后，已有 Signal v3 授权自动支持局域网直连，不用重新配对。先尝试已有独立局域网地址，再使用设备对密钥验证局域网发现响应，找不到或 TCP 不可达时才尝试公网信令和 P2P。成功发现时不需要公网信令在线。仅限可信的私有 IPv4 同网段，需允许局域网 UDP 广播和 UDP/TCP 2222；访客隔离、VPN 或系统策略可能限制发现。不要将端口映射到公网。`one2all signal off` 同时撤销该授权下的自动局域网直连和 P2P，独立 `link` 授权不变。终端、监控、只读 Agent 复用 SSH 连接。旧版 HTTPS v2 的临时 `join` 仅为兼容保留，与 v3 分开运行。详见[协议及测试](docs/mesh-preview.md)。

## 下载与管理

| 组件 | 平台 | Release 文件 |
|---|---|---|
| 手机端 | Android ARM64 | [io.github.xmszm.one2all-0.8.8-android-arm64.apk](https://github.com/xmszm/one2all/releases/tag/v0.8.8) |
| 电脑端 | Windows、Linux、macOS | `one2all-系统-架构`，Windows 带 `.exe`，macOS 的系统名为 `darwin` |
| Hub | Linux、Windows | `one2all-hub-系统-架构`，Windows 带 `.exe` |

电脑和 Hub 提供 `amd64`（Intel / AMD 64 位）与 `arm64`。Windows 与 Android 是主要验证平台；Linux 和 macOS 为交叉编译包，未完成全平台真机验证。登录自启采用 Windows 用户启动项、Linux XDG 桌面或 macOS LaunchAgent；无桌面 Linux 不适用。

安装脚本使用当前用户目录，不修改系统 PATH。当前版本可执行文件位置：

- Windows：`$env:LOCALAPPDATA\Programs\one2all\v0.8.8\one2all.exe`
- macOS / Linux：`~/.local/share/one2all/v0.8.8/one2all`

以下示例假设已把可执行文件所在目录加入 PATH，否则请使用完整路径。**管理现有节点时使用启动它的那份程序。**

```text
one2all version          查看当前执行的程序版本
one2all update --check   只检查 GitHub 最新电脑端（含预览版）
one2all update           直接下载校验并更新（含预览版），不强制结束会话
one2all update --accelerated   仅本次优先通过第三方下载公开节点包
one2all info             查看配置目录和主机指纹
one2all key list         查看允许的手机公钥
one2all status           打印当前电脑资源数据
one2all signal status    查看本机跨网授权和连接配置
one2all signal off       撤销本机跨网授权，不影响独立局域网授权
one2all signal use default   恢复默认连接设置
one2all signal use https://signal.example.com    更换 v3 信令，手机上也要长按对应设备更换
one2all autostart off    取消登录自启
one2all stop             结束后台节点及其会话
```

电脑端 `update` 从 v0.8.0 开始提供。v0.8.7 起主动运行即同意更新，无需再输入 `yes`，只查询请用 `--check`。安装包直连中断会尝试同仓库的 GitHub API 资产接口。网络失败后重复执行可复用本机缓存的部分文件，按官方摘要校验完整安装包。`--accelerated` 才会使用第三方。检测到节点或看门狗运行时会拒绝替换，请先保存任务。旧版没有此命令，需手动下载新版。版本化目录保留旧包并将新程序安装在同级新版本目录，请按输出切换路径和自启；其他路径保留 `.previous` 备份（已有时使用带版本后缀的备份）。不会自动替换已运行的程序。监控详情中「电脑端版本」来自实际运行的新节点；旧节点可能不报告。Hub 可用 `one2all-hub version` 查询。

手机列表中移除设备不等于电脑撤权。撤权、卸载和故障处理见 [SECURITY.md](SECURITY.md)。

## 直连实验（独立工具）

[one2all Lab](lab/README.md) 可对比 WebRTC、ICE + QUIC、ICE + KCP 的 IPv4 直连。仅测试随机数据回显，不会打开电脑终端、修改正式设备或改变当前应用的连接方式。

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
