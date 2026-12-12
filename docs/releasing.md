# 发布流程

`master` 是默认分支。每个公开版本使用一个带注释的 `vX.Y.Z` 标签，并将可下载文件附在对应的 GitHub Release；不把构建目录、调试截图、私钥或签名库放进 Git。

1. 在 `app/mygo.json` 和三个 `scripts/install*` 模板、`CHANGELOG.md` 首段中更新版本，同时检查 README、Hub 文档与更新日志。分叉项目还要替换 `app/install.go` 和模板中的仓库地址。
2. 使用 Python 3.10+、Go 1.27.5 和 Android 工具链。在项目根目录执行 `python scripts/package.py nodes`。它交叉编译电脑端和 Hub，填充三个安装器中的二进制 SHA-256，再更新 `app/release_gen.go` 中的电脑端安装器哈希和 APK 内置的本版说明。记得同步 `hub/README.md` 命令中的安装脚本 SHA-256。**源文件是模板，不要把未经填充的模板当作安装包。**
3. 运行四模块 `go test ./...`、`go vet ./...` 及 `app` 的 `go tool mygo vet .`。从 `app` 运行 `go tool mygo doctor`。执行 `python scripts/package.py android`，生成 APK、第三方声明和 `SHA256SUMS.txt`。使用空的 `dist/vX.Y.Z/` 起步；核对只包含本版文件。
4. 提交源码和生成的 `app/release_gen.go`。创建并推送标签，先创建草稿 Release，上传校验清单、声明、三份脚本、APK、六个电脑端和四个 Hub 包。核对资产哈希再发布。不要覆盖已发布的二进制文件；签名、编译器、源码或包发生变化时发新版本。
5. 发布后执行 `python scripts/package.py index preview`（正式版改用 `index stable`），提交并推送 `updates/android.json`。该文件只用于 GitHub API 限流或网络错误时的备用检查，必须与公开 Release 的标签、预览状态和 APK 哈希一致。
6. 从公开下载链接重新验证校验值。使用非特权测试账号测试安装、拒绝授权、配对和撤权，不得对现有用户会话做破坏性验证。

当前 Android 预览版沿用开发包名和本地 debug 签名以便覆盖开发版。正式分发前应为商店版配置独立包名、长期保管的签名证书和迁移方案。不同密钥签出的 APK 不能直接覆盖；卸载会丢失手机身份。切勿把签名密钥或口令提交到仓库。

## D2 图标

原始黑白两版位于 `app/brand/`。只在修改图形时需要安装 Pillow、PyMuPDF 并运行 `python scripts/icons.py`，将生成的三个 PNG 一起提交。`python scripts/package.py android` 会将 `app/android-res/` 的夜间资源放进 MyGo Android 宿主项目；从全新克隆直接执行 `go tool mygo build` 不包含该额外夜间资源。桌面图标是否随系统变化由启动器决定，与应用内外观设置无关。

## 仅 Android 修订

只改手机端时，更新 `app/mygo.json` 和 `CHANGELOG.md`，不用重发电脑节点。将上一个已发布版本的 `install.sh` 和 `install.ps1` 放在 `dist/v0.5.0/`，先核对其与原 Release 的 SHA-256 相符，再运行 `python scripts/package.py android-metadata v0.5.0` 和 `python scripts/package.py android`。发布前核对最终 APK 权限、应用 ID、递增版本号及签名是否与旧版一致，确认没有请求应用安装权限。仅在 Release 公开后才更新备用索引。
