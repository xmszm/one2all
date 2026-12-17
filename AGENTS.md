# one2all 开发约定

## 使用 MyGo 前必读

- 改任何 MyGo 代码前，先读 `.agents/skills/mygo-usage/SKILL.md`，再按任务读对应的 skill：
  - 选组件、布局、主题：`.agents/skills/mygo-components/SKILL.md`
  - 手机端（Android/iOS、`ui/mobile`、打包签名）：`.agents/skills/mygo-mobile/SKILL.md`
  - 官方插件（terminal、automation 等）：`.agents/skills/mygo-plugins/SKILL.md`
  - 自定义绘制（手机端字符网格）：`.agents/skills/mygo-drawing/SKILL.md`
  - 托盘、通知、开机自启、安装包：`.agents/skills/mygo-desktop/SKILL.md`
  - 动效：`.agents/skills/mygo-motion/SKILL.md`
- 这些 skill 来自 transmit-bug/mygo-skills，按 MyGo `1.0.0-beta.4` 写的（见 `.agents/skills/SOURCE.mygo-skills.txt`）。**以 `go.mod` 实际依赖的版本为准**：用 `go list -m -f '{{.Dir}}' github.com/egoist/mygo` 找到模块目录，查它自带的 `docs/` 和 `go doc`。skill 和模块文档冲突时，以模块文档为准。
- 如果项目里出现 MyGo CLI 生成的 `.agents/skills/mygo-maintenance`，它跟着模块升级，和上面的 skill 重叠时以它为准。
- 不要凭印象写 MyGo API。不确定就查 `$MYGO/docs` 或 `go doc github.com/egoist/mygo/...`。

## MyGo 1.0 写法（最容易用错）

- 只用 1.0 的 retained API：view 是 `func()`，**只运行一次**；状态用 `ui.NewSignal` / `ui.NewMemo` / `ui.NewStore`；结构变化用 `ui.Show` / `ui.For` / `ui.Dynamic`；样式用 `style` 包（`s.Width(s.Fill)` 等）。
- **不要用旧写法** `func view(c *ui.Context)` + `ui.Column(c)` 每帧重建。网上很多示例（如 yldst-dev/mygo-master）还是旧 API，不能照抄。
- 不要在 view 函数体、`Effect`、binding 或 goroutine 里写 signal；后台结果通过 `win.Update` 或 `ui.NewAsync` 回到主线程。
- 改完运行 `go tool mygo vet .` 和 `go test ./...`。

## 本项目的约束

- 组网只做信令和端到端直连：优先局域网，跨网用 P2P；失败时只重试已授权的局域网地址或提示不可用。禁止用 Hub、TURN 或其他中继转发业务数据。

- **terminal 插件（libghostty-vt）只提供 macOS / Linux / Windows 的库，不能用在 Android/iOS 端。**
  - 电脑节点：用 SSH + PTY/ConPTY 保留会话并传送终端数据，手机端使用 cvt 解析。
  - 手机端：自己用 MyGo 原生 UI 画字符网格，不要引入 terminal 插件。
- 电脑节点和手机 App 共用 `core/` 里的协议、配对和 P2P 代码，不要两边各写一份。
- SSHYard 是 AGPL 协议，只能参考思路，不要复制代码。Kero（MIT）可以参考和复用，但要保留版权声明。

## 环境

- MyGo 要求 **Go 1.27.5 或更高版本**。
- Android 构建需要 Android SDK、NDK 和 JDK 17 及以上版本。先运行 `go tool mygo doctor` 检查。

## 发布

- 品牌和应用显示名始终使用全小写 `one2all`。旧版数据目录名和已有环境变量保持兼容。

- 默认分支为 `master`。使用 GitHub Releases 分发版本包，勿提交构建目录、密钥或真实配对命令。
- 推送 `vX.Y.Z` 标签由 `.github/workflows/release.yml` 自动构建、签名并发布正式版（不使用 prerelease），并更新 `updates/`、`pages/updates/` 与 `gh-pages`；电脑端可执行文件不做系统代码签名。
- 更新清单 `update-manifest.json` 由 `core/cmd/updmanifest` 用 `ONE2ALL_UPDATE_PRIVATE_KEY` 进行 Ed25519 签名，公钥在 `core/distribution/manifest.go`；私钥、Android 发布密钥库与口令只保留在仓库外和 GitHub Actions Secrets（`ONE2ALL_KEYSTORE_BASE64`、`MYGO_ANDROID_KEYSTORE_PASSWORD`、`ONE2ALL_UPDATE_PRIVATE_KEY`），不要提交或更换。

- 从 v0.8.0 起，手机、电脑、Hub 和安装脚本的发布版本保持一致；发布前核对 `core/version/version.go`、`app/mygo.json`、安装器和两份更新索引。每次版本变更还要更新 `scripts/package.py` 的 `quick_revision` 并生成对应 `pages/<修订>/`，以及提交由 `python scripts/package.py nodes` 和 `android-metadata` 生成的 `bootstrap/`、`app/release_gen.go`。

- **版本号每 100 进一位**：从 v0.8.5 开始每次发布顺延一个版本，不按功能大小跳号。`v0.8.9 → v0.8.10`、`v0.8.99 → v0.9.0`、`v0.99.99 → v1.0.0`。次版本、修订号取 0～99，不补零；历史预览版同样计数。修改前运行 `python scripts/package.py next` 查看下一版。
