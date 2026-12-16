# 发布流程

`master` 是默认分支。每个公开版本使用一个带注释的 `vX.Y.Z` 标签，并将可下载文件附在对应的 GitHub Release；不把构建目录、调试截图、私钥或签名库放进 Git。

先运行 `python scripts/package.py next`，使用输出的唯一下一版本。版本按百进制顺延，`0.8.9 → 0.8.10`、`0.8.99 → 0.9.0`、`0.99.99 → 1.0.0`；Android versionCode 为 `主版本 × 10000 + 次版本 × 100 + 修订号`。预览版也占用一个编号，不覆盖已发布标签。构建会对照两份公开索引拒绝跳号。Pages 的短路径是安装入口修订号，不是程序版本。

1. 在 `core/version/version.go`、`app/mygo.json` 和三个 `scripts/install*` 模板、`CHANGELOG.md` 首段中更新版本，同时检查 README、Hub 文档与更新日志。分叉项目还要替换 `app/install.go` 的 Release 和 Pages 地址，以及模板中的仓库地址。
2. 使用 Python 3.10+、Go 1.27.5 和 Android 工具链。在项目根目录执行 `python scripts/package.py nodes`。它交叉编译电脑端和 Hub，填充三个安装器中的二进制 SHA-256，并把两个已填充的电脑安装器复制到 `bootstrap/`。检查 SHA-256 后先提交并推送 `bootstrap/`，按下文发布新版短入口，再运行 `python scripts/package.py android-metadata vX.Y.Z`，生成 `app/release_gen.go`。脚本固定 `bootstrap/` 所在的完整提交并逐字节比对；同时检查当前 Pages 包装脚本是否原样嵌入对应的安装器。记得同步 `hub/README.md` 命令中的安装脚本 SHA-256。**源文件是模板，不要把未经填充的模板当作安装包。**
3. 运行四模块 `go test ./...`、`go vet ./...` 及 `app` 的 `go tool mygo vet .`。从 `app` 运行 `go tool mygo doctor`。执行 `python scripts/package.py android-release`，生成 APK、第三方声明和 `SHA256SUMS.txt`。使用空的 `dist/vX.Y.Z/` 起步；核对只包含本版文件。
4. 提交源码和生成的 `app/release_gen.go`。创建并推送标签，先创建草稿 Release，上传校验清单、声明、三份脚本、APK、六个电脑端和四个 Hub 包。核对资产哈希再发布。不要覆盖已发布的二进制文件；签名、编译器、源码或包发生变化时发新版本。
5. 发布后执行 `python scripts/package.py index preview`（正式版改用 `index stable`），提交并推送 `updates/android-one2all.json`、`updates/nodes.json` 和同内容的 `pages/updates/`，再执行 `git subtree push --prefix=pages origin gh-pages` 并核对两个公开索引。这些索引用于 GitHub API 限流、响应慢或网络错误时的备用检查，必须与公开 Release 的标签、预览状态和 APK 哈希一致。
6. 从公开下载链接重新验证校验值。使用非特权测试账号测试安装、拒绝授权、配对和撤权，不得对现有用户会话做破坏性验证。

Android 源码在 `app/mygo.json` 的 `android.identifier` 固定为 `io.github.xmszm.one2all`。根级 `identifier` 不决定此时的 Android 包名。隔离实验包使用 `io.github.xmszm.one2all.meshpreview`。

已发布的 v0.5.1 及更早版本使用 `com.example.app`。不同包名不能覆盖安装，即使证书相同，也不会共享手机私钥、已配对设备、Hub 管理员身份或设置。v0.5.2 起发布文件名为 `io.github.xmszm.one2all-X.Y.Z-android-arm64.apk`，以免旧包通过 GitHub API 把它误认为覆盖更新。旧版备用索引 `updates/android.json` 保持不变。不要卸载旧版来解决告警，也不要将签名密钥或口令提交到仓库。

## Android 发布签名

- `python scripts/package.py android` 仅用于本地开发签名验证，产物在 `app/build/android/` 和 `dist/local/vX.Y.Z/`。不要上传这些文件。
- `android-release` 需要 `ONE2ALL_KEYSTORE`（仓库外密钥库文件路径，别名 `one2all`）及 `MYGO_ANDROID_KEYSTORE_PASSWORD`。密钥口令不同时另设 `MYGO_ANDROID_KEY_PASSWORD`。用本地凭据管理器临时注入，禁止在命令参数、构建日志或配置文件中写明文口令。脚本在临时目录中配置 MyGo 构建，签名 APK 输出到 `dist/vX.Y.Z/`。
- 备份密钥库和恢复所需的口令，分开加密保管。仅复制 Windows 用户绑定的加密口令文件不能保证在另一台机器恢复。发布前用 `apksigner verify --print-certs` 核对 [证书指纹](../SECURITY.md#android-更新)。

## D2 图标

原始黑白两版位于 `app/brand/`。只在修改图形时需要安装 Pillow、PyMuPDF 并运行 `python scripts/icons.py`，将生成的三个 PNG 一起提交。`python scripts/package.py android` 会将 `app/android-res/` 的夜间资源放进 MyGo Android 宿主项目；从全新克隆直接执行 `go tool mygo build` 不包含该额外夜间资源。桌面图标是否随系统变化由启动器决定，与应用内外观设置无关。

## 首次安装短入口

- 仅在更换安装器或包装逻辑时，选择从未使用过的正整数或单个小写字母目录 `N`（9 后采用 a、b 等以保持命令长度不变），运行 `python scripts/quick_install.py N` 并更新 `scripts/package.py` 的 `quick_revision`。保留历史路径不变，不要手改生成的 `pages/N/`。Unix 文件用完整子 Shell 包裹并从 `/dev/tty` 读确认；PowerShell 文件按纯文本提供，返回接受本地参数的脚本块。不要把邀请放进 URL。
- 提交 `pages/` 后执行 `git subtree push --prefix=pages origin gh-pages`。项目 GitHub Pages 仅从 `gh-pages` 根目录发布这一子树，开启 HTTPS，保留 `.nojekyll`。默认开发分支仍是 `master`。不要发布整个仓库、存放密钥或添加第三方统计。
- 用 HTTPS 下载 `https://xmszm.github.io/one2all/N/` 下的 `s.sh` 和 `w.txt`，必须直接返回 200 且与仓库逐字节相同。发布 APK 前测试真实交互终端、下载失败、拒绝授权、程序哈希不符和有效参数传递。Pages 可变，不能替代双重校验。

## 各端同步版本

从 v0.8.0 起，即使只改手机端，也要同步更新电脑、Hub 和安装脚本，运行全平台发布流程。`android-metadata` 拒绝跨版本安装器。发布前核对 APK 包名、版本、同一发布签名和安装权限用途，Windows 和 Linux 实际执行 `one2all version` 与 `one2all-hub version`。仅在全部资产公开且通过校验后更新索引。公网实例和已经安装的程序需要独立升级，不能仅凭 Git 标签判定运行版本。
