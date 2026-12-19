CineLoom v1.4.0 · 本机 Codex 第三方中转站兼容、Windows 自动更新与 Muse2API 端口自愈
修复本机 Codex 配置第三方中转站（如极影等）时因 /models 返回网页或缺少鉴权导致一键接入和对话报 502 的问题，改为优先读取本机 Codex config.toml 当前选中的模型并在网关查询失败时自动降级。
支持 Windows 端 Codex 更新后自动发现最新有效路径并平滑重启本机桥（v8）。
支持 Muse2API 浏览器调试端口（19220）被占用时自动切换空闲端口。
软件首页新增「订阅会员请点击链接」快捷入口（https://pawpair.fun/）。
