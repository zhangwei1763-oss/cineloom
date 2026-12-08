# CineLoom 本机模型与技能

## Muse2API

- `services/muse2api/` 是本机 Muse2API 的源码快照，基于 [czg86389-hub/muse2api @ 59c413a](https://github.com/czg86389-hub/muse2api/tree/59c413a85eecfb2e35da5d0895db20503dae73df)，保留独立的 [MIT LICENSE](../services/muse2api/LICENSE)。本地改动包括 CineLoom 使用的角色区分参考图接口、视频素材选择和已生成视频取回。
- 在 `services/muse2api/` 单独建 Python 虚拟环境并安装 `requirements.txt`；本机曾使用的依赖版本记录在 `requirements.local.lock`。在 CineLoom 的「设置 → 本机服务」中把 Muse2API 服务目录设为该绝对路径，Python 路径设为新环境的解释器。开发时也可在启动应用前设置 `CINELOOM_MUSE2API_DIR`。默认 CineLoom 渠道使用本机端口 `18620`，不要为同步源码而公开该端口。
- CineLoom 的启动管理和模型适配见 [localservices](../backend/internal/localservices/) 和 [Muse 声明式插件](../plugin-packages/beeftv-plugin-muse-local/)；账号在各自机器上配置，不从仓库导入真实凭证。

## 一键接入 Codex / Gemini

在 CineLoom 的「模型配置 → 模型服务」使用 **一键接入本机 Codex** 或 **一键接入本机 Gemini**。当前一键启动用于 macOS，需要本机已有对应 CLI 并登录。Gemini 使用本机 Antigravity（`agy`）；原视频分析需要在「默认多模态模型」选择本机 Antigravity 的 Gemini 模型。两个本机桥都不从 GitHub 读取账号或 API Key。

- [设置按钮](../web/src/pages/settings/channel-settings-pane.tsx) 和 [桌面端 API](../backend/internal/handler/local_services.go)
- [本机桥安装与启动](../backend/internal/localservices/bridge_start.go)、[Codex 桥源码](../backend/internal/localservices/bridgeassets/codex/) 和 [Antigravity 桥源码](../backend/internal/localservices/bridgeassets/antigravity/)

## 本地开发技能

技能源码在 [packages/cineloom-skills](../packages/cineloom-skills/)。可把每个技能目录内的 `SKILL.md` 及其配套 `references/`、`scripts/` 压成 ZIP（`SKILL.md` 在 ZIP 根目录），从 CineLoom「技能 → 我的技能」私有安装。测试源码随项目保存，不需要放进安装包。

| 技能 | 入口 |
| --- | --- |
| 抖音带货技能（第一人称展示商品） | [douyin-pov-commerce](../packages/cineloom-skills/douyin-pov-commerce/)（随 CineLoom 内置、默认添加） |
| 电商视频复刻 | [ecommerce-video-replica](../packages/cineloom-skills/ecommerce-video-replica/) |
| 剧情带货裂变 | [drama-commerce-variation](../packages/cineloom-skills/drama-commerce-variation/) |
| 剧情带货创意 | [drama-commerce-idea](../packages/cineloom-skills/drama-commerce-idea/)（已同步内置至 [skills.json](../backend/internal/skills/seed/skills.json)，亦提供可直接导入的 ZIP） |
| CineLoom 画布排版 | [cineloom-canvas-layout](../packages/cineloom-skills/cineloom-canvas-layout/) |
| TikTok UGC 批量带货视频 | [tiktok-ugc-batch](../packages/cineloom-skills/tiktok-ugc-batch/) |
| 爆款视频复刻 | [应用内置技能定义](../backend/internal/skills/seed/skills.json)，随 CineLoom 初始化，无需重复安装 |

在新版 CineLoom 的「技能」搜索 **第一人称展示商品**，在画布选中参考视频、商品图和确认过的卖点，调用 **抖音带货技能（第一人称展示商品）**。先核对分镜与新旁白，再用宫格第 1 格约束开场、同时用本机 IndexTTS 配音，最后在独立时间线快照中压掉视频原声并合成。已有旧版不想升级可按上面的方式从源包导入 ZIP；不要同时保留 ZIP 私有副本和同名内置副本。

修改该技能后，从仓库根目录运行：

```sh
bun scripts/sync-agent-skill.mjs --packages-only
bun scripts/sync-agent-skill.mjs --check
(cd packages/cineloom-skills/douyin-pov-commerce && zip -X -r /tmp/douyin-pov-commerce.zip SKILL.md references)
```

内置市场读取编译时嵌入的种子；同步源包后需要用新版后端/桌面应用启动才能看到。命令不修改正在运行的工作区。

不上传本地 `.env`、真实账号、Cookie、浏览器配置、会话数据、工作区数据库、生成媒体和虚拟环境。
