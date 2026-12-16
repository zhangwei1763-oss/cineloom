# IndexTTS 配音与时间线合成

1. 在「设置 → 本地服务」确认 IndexTTS 2.5 已启动、音色已导入且有使用许可。用 `model.catalog` 查模型（本机集成通常为 `local-indextts::indextts-voice-clone`），从音色库用该音色的 ID，不猜名称/ID、不取参考视频说话人的声音来克隆。按音频节点填 `prompt`（仅逐字净文案）、`audioVoice`（音色 ID）、`audioSpeed`（默认 `"1.12"`，本机范围 0.5–2.0）、`audioFormat`（`"wav"`）。本机 2.5 的 audioInstructions 填 JSON 字符串 `{"scene":"commerce","lang":"auto"}`，按卖点热情表达。用自然措辞、断句、标点和留白表达情绪；单个输入不超过 1500 字符。
2. 按句或连续语气单元出 WAV，等待并绑定到当前画布；读取视频和 WAV 的实际 `metadata.durationMs`，缺失则探测。以开袋、掰开、拉近等真实画面动作对齐句子，不用预估秒数冒充实际时长。仅裁首尾无效静音，保留约 150–300 ms 气口；过长优先缩句重配（可在合理语速范围微调），不可硬裁词尾。画面不足以容纳句子时重排入点或注明待修，不用黑场补时。画布音频拖连视频（支持版本）只用于试听，不依赖播放器倍速或连线导出。
3. 调用 `canvas.timeline.render`，传最新 `expectedRevision` 与 `snapshotTimeline`，避免写入用户现有剪辑。版本 2 的 `tracks` 分视频与旁白音轨；每个 `clip` 写 `id`、`kind`、`trackId`、当前画布已就绪的 `nodeId`、`startMs`、`sourceStartMs`、`durationMs`，单位都为毫秒。画面片段从 0 连续排放，设置 **`volume: 0`**（不要隐藏画面轨）；旁白按动作入点写 **`volume: 1`**，不得溢出画面或源文件。总 `durationMs` 与画面一致，输出例如 720×1280、30 fps，默认不烧字幕。只在用户要编辑版且同意写入时间线时采用持久化交付，不能用写入现有时间线替代快照。
4. 用 `task.wait` 等独立渲染成功，再创建或复用「第一人称带货 · 成片」视频节点并通过 `canvas.task.bind` 绑定后即完成交付；不移动/覆盖用户已有节点。
