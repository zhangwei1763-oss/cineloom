CineLoom v1.4.2 · 支持自动更新时无感同步升级 Muse2API 至 v1.6.17
新增 Muse2API 内置代码安全自动同步：在线自动更新 CineLoom 后，启动 Muse2API 时会自动将本地旧版（如 v1.6.14）无感升级至 v1.6.17（适配 Muse Video 2 4–30 秒视频、24h 冷却换号、免密保活），完整保留原有账号数据（data）与 Python 虚拟环境（.venv）。
支持自动自愈：若误点上游更新覆盖了 CineLoom 专用角色感知生视频接口，下次启动自动恢复兼容版本。
