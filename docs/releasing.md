# 发布流程

`master` 是默认分支。每个公开版本使用一个带注释的 `vX.Y.Z` 标签，并将可下载文件附在对应的 GitHub Release；不把构建目录、调试截图、私钥或签名库放进 Git。

先运行 `python scripts/package.py next`，使用输出的唯一下一版本。版本按百进制顺延，`0.8.9 → 0.8.10`、`0.8.99 → 0.9.0`、`0.99.99 → 1.0.0`；Android versionCode 为 `主版本 × 10000 + 次版本 × 100 + 修订号`。历史预览版也占用一个编号，不覆盖已发布标签。构建会对照两份公开索引拒绝跳号。Pages 的短路径是安装入口修订号，不是程序版本。

## GitHub Actions 自动发版

`.github/workflows/release.yml` 在推送 `vX.Y.Z` 标签时自动完成构建、签名和发布；`workflow_dispatch` 只做构建校验，不发布。所有公开版本均为正式版（`prerelease=false`），不再发布预览版。

发布前在本地准备源码提交：

1. 在 `core/version/version.go`、`app/mygo.json`、三个 `scripts/install*` 模板和 `CHANGELOG.md` 首段中更新版本，同时检查 README、Hub 文档与更新日志；把 `scripts/package.py` 的 `quick_revision` 改为下一个未使用的小写字母或整数，并运行 `python scripts/quick_install.py <新修订号>` 生成新的 `pages/<修订号>/`。
2. 运行 `python scripts/package.py nodes`，提交 `bootstrap/` 与 `pages/<修订号>/` 的安装器更新。
3. 运行 `python scripts/package.py android-metadata vX.Y.Z`，提交生成的 `app/release_gen.go`。
4. 推送 `master`，创建并推送 `vX.Y.Z` 标签。

工作流会在 `ubuntu-latest` 上测试四个模块，重新构建六个电脑端与四个 Hub 包，校验 `bootstrap/` 与 `app/release_gen.go` 和提交内容一致，用仓库 Secret 中的 Android 发布密钥库签名 APK，然后生成并 Ed25519 签名 `update-manifest.json`，创建正式 GitHub Release 上传全部资产，最后运行 `python scripts/package.py index stable` 提交 `updates/` 与 `pages/updates/` 并推送 `gh-pages` 子树。

需要的仓库 Secrets：

- `ONE2ALL_KEYSTORE_BASE64`：Android 发布密钥库文件的 Base64；
- `MYGO_ANDROID_KEYSTORE_PASSWORD`：密钥库口令（如与密钥口令不同再设 `MYGO_ANDROID_KEY_PASSWORD`）；
- `ONE2ALL_UPDATE_PRIVATE_KEY`：更新清单签名私钥（Ed25519 32 字节种子，Base64）。

电脑端可执行文件不做系统代码签名（Windows SmartScreen 可能提示未知发布者），Android APK 继续使用既有发布签名密钥。

## 更新清单元数据

`core/distribution/manifest.go` 内置 Ed25519 公钥，`core/cmd/updmanifest` 负责计算释放资产大小与 SHA-256 并签名，生成 `update-manifest.json` 和 `update-manifest.json.sig`。清单同时发布在 Release 资产、`updates/` 和 `pages/updates/`。

`node` 的 `one2all update` 与手机应用的检查更新都只读取校验通过的签名清单：`core/distribution.FetchManifest` 依次尝试 raw、Pages 与最新 Release 资产地址，验签失败或字段非法时拒绝更新。`updates/nodes.json` 与 `updates/android-one2all.json` 继续作为兼容索引用于发布顺序校验和旧版本回退。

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
