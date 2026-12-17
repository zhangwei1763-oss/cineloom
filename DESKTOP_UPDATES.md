# CineLoom 桌面更新发布

旧版未内置更新公钥，需先手动安装一次启用签名更新的完整版本。只替换程序，保留原数据目录。设置 → 通用 → 软件更新可控制启动及每小时检查、后台下载和完成提醒。后台不会自行重启。中断后可重试续传，下载完毕、任务结束后手动安装。Windows 更新不分发 data、local-plugins、services 或启动脚本；这些组件变更需另行发布完整包。

## 首次配置

在受信任的本机从仓库根目录执行一次，密钥文件放在仓库外并妥善保存。不要把私钥放入源码、构建参数、日志或聊天。

```sh
mkdir -m 700 "$HOME/.cineloom-signing"
(cd backend && go run ./cmd/update-release gen-key --private-key "$HOME/.cineloom-signing/private" --public-key "$HOME/.cineloom-signing/public")
```

在仓库 Settings → Secrets and variables → Actions 配置 **Variable** CINELOOM_UPDATER_PUBLIC_KEY 为 public 文件内容，**Secret** CINELOOM_UPDATER_PRIVATE_KEY 为 private 文件内容。仅允许可信维护者修改 windows 分支及工作流。公钥必须保持不变；更换时旧客户端需要手动安装新的可信版本。

## Windows

每次正式发布递增 VERSION，更新 UPDATE_NOTES.md、CHANGELOG.md 和应用内版本说明。在 windows 分支运行 Build Windows Portable Package。当前 Windows 构建默认从 desktop-update.pub 读取正式公钥。仓库原工作流只发布完整绿色包，需要在可信发布机下载并核验对应提交的绿色包、解压后使用 backend 下的 go run ./cmd/update-release cineloom windows-amd64 命令签名（参数顺序为解压目录、输出目录、版本号、完整提交 SHA、更新说明文件）。如需自动发布签名更新包，须先由有工作流写权限的维护者将 scripts/github-workflow-build-windows-portable.yml 同步到 .github/workflows/build-windows-portable.yml，设置上述变量并确认公钥一致。先上传版本化 ZIP，最后更新 updates-windows-amd64 下的 desktop-update.json。保留旧版本 ZIP 供正在下载的用户完成更新。不要将包含用户数据的绿色包作为更新包。

## macOS

在对应架构的干净发布机上构建。下面示例为 Apple Silicon，Intel 使用 darwin-amd64。更新签名不替代 Apple Developer ID 签名与公证；对外分发前应先完成平台签名和公证，再封装最终 app。

```sh
export BEEFTV_UPDATER_PUBLIC_KEY="$(cat "$HOME/.cineloom-signing/public")"
bash scripts/build-beeftv-release.sh
# 完成平台签名后：
(cd backend && BEEFTV_UPDATER_PRIVATE_KEY="$(cat "$HOME/.cineloom-signing/private")" go run ./cmd/update-release cineloom darwin-arm64 cmd/desktop/build/bin/CineLoom.app ../dist/signed-arm64 "$(cat ../VERSION)" "$(git rev-parse HEAD)" ../UPDATE_NOTES.md)
```

将对应目录的新版本 ZIP 先上传至 updates-darwin-arm64 或 updates-darwin-amd64 标签的 Release，再替换同一 Release 下的 desktop-update.json。先在隔离工作区验证从旧签名版到新签名版的下载、重启、工作区加载和回滚，再推广。
