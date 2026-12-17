# CineLoom 桌面更新发布

旧版未内置更新公钥，需先手动安装一次启用签名更新的完整版本。只替换程序，保留原数据目录。设置 → 通用 → 软件更新可控制启动及每小时检查、后台下载和完成提醒。后台不会自行重启。中断后可重试续传，下载完毕、任务结束后手动安装。Windows 更新不分发 data、local-plugins、services 或启动脚本；这些组件变更需另行发布完整包。

## 首次配置

已有正式密钥时禁止重新生成。仅首次部署没有任何已发布客户端时，在受信任的本机从仓库根目录执行一次，密钥文件放在仓库外并妥善保存。不要把私钥放入源码、构建参数、日志或聊天。

```sh
mkdir -m 700 "$HOME/.cineloom-signing"
(cd backend && go run ./cmd/update-release gen-key --private-key "$HOME/.cineloom-signing/private" --public-key "$HOME/.cineloom-signing/public")
```

在仓库 Settings → Secrets and variables → Actions 配置 **Variable** CINELOOM_UPDATER_PUBLIC_KEY 为 public 文件内容，**Secret** CINELOOM_UPDATER_PRIVATE_KEY 为 private 文件内容。仅允许可信维护者修改 windows 分支及工作流。公钥必须保持不变；更换时旧客户端需要手动安装新的可信版本。

## 上线前（一次性）

- 使用具有工作流写入权限的维护者账号，将审核后的发布改动合入 main。保护 main、v* 标签、工作流和签名密钥。仓库 desktop-update.pub 必须与 Actions 公钥一致。不要将本地测试数据、服务账号或私有插件提交。
- 确认 main 包括 .github/workflows/release-desktop.yml、scripts/publish-desktop.py、scripts/test_publish_desktop.py、Windows 构建脚本及启动器。同步 windows 分支的 build-windows-portable.yml 为只产出测试包的版本，避免旧工作流覆盖正式下载入口。
- 先使用测试标签实测双平台。macOS 当前是本地 ad hoc 签名，更新清单的 Ed25519 签名不等同于 Apple 公证或 Windows Authenticode。

## 每次发布

1. 在 main 更新 VERSION（例如 v1.3.0-beta.1 或 v1.3.0）、UPDATE_NOTES.md、CHANGELOG.md。测试版序号递增，正式版必须比上次正式版本高。审核提交，勿直接提交整个本机目录。
2. 在合入后的干净 main 执行（工作流必须已经合入）：

```sh
set -eu
git switch main
git pull --ff-only
test -z "$(git status --porcelain)"
version="$(tr -d '[:space:]' < VERSION)"
git tag -a "$version" -m "CineLoom $version"
git push origin "refs/tags/$version"
```

3. Actions → CineLoom desktop release：等待 Windows x64 和 macOS ARM64 均通过构建、测试、签名和验签。只推源码不发布。构建失败不更新清单；发布任务可用原构建产物重试，不得强制移动标签或用相同版本替换不同内容。
4. 发布脚本核验完整包与更新包的主程序、内嵌公钥及下载地址，先上传更新包、完整包和源文件包，核对远端摘要，再替换两个平台的 desktop-update.json。正式版随后刷新 windows-latest；测试版不更新该入口。若仅镜像刷新失败，清单可能已生效，请检查两个通道后重试发布任务。
5. 在两个平台用旧客户端实际检查、下载、安装、重启。验证旧画布及素材、模型配置、音色、自定义技能及本地服务路径；确认生成和导出期间不能安装。确认通过后再从经过验收的代码产生正式版本。测试版使用 updates-beta-<平台> 和独立 cineloom-beta 子目录，需与正式版解压到不同目录；不得共用外部服务的可写数据做破坏性测试。

## 失败处理与边界

- 新助手在旧程序退出后锁定工作区，生成 backups/upgrade-*/open_ai_canvas.db（含已提交 WAL），在副本执行新版迁移并校验，通过后回写。迁移失败不覆盖原库；创建新进程失败时，重新取得锁后恢复数据库和程序。无法重新加锁或恢复时保留现场，勿反复安装。进程已成功创建后崩溃不属于自动回滚范围。
- 手动覆盖安装或从旧助手首次升级，旧助手不能执行新流程；新版桌面启动时对需要迁移的已有数据库额外保存 backups/schema-*/before.db。首次升级前请退出程序并另存整个数据目录。数据库快照不包含外部素材和服务目录；保留充足磁盘空间，确认升级稳定后再清理旧快照。
- 两个独立的 GitHub 清单无法原子替换。脚本捕获清单上传错误时尝试恢复先前内容。运行器断电、强制取消或恢复报错时，手工核对两个平台最新清单，必要时恢复上一份已验证的签名清单。已升级用户应发布更高版本的修复包，切勿直接降级数据库。
- 在仓库根目录执行 python3 scripts/test_publish_desktop.py 离线演练。两个平台的 CI 产物分别解压至 artifacts/windows-amd64 和 artifacts/darwin-arm64 后，使用 Python 3.11+ 运行 python3 scripts/publish-desktop.py 进行本地只读校验（需与标签同一提交）。不指定 --publish 不写入 GitHub。
