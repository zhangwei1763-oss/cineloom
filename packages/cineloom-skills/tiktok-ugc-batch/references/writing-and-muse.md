# UGC 编剧与 Muse 提示词参考

## 脚本写作指令

为提供的产品写 25–35 秒 TikTok Shop UGC，像朋友在家随手拍。围绕产品名、目标人群、痛点、可展示卖点/场景、确认过的优惠与 CTA。用实际使用来证明一句卖点，少形容词和套话。开场 0–3 秒直接给问题或反差，不先自我介绍；中间先拍动作再给一个可见变化；结尾可说 “If you want to see the details, tap the cart.”，不编造折扣或购买经历。真实体验与数据只有用户提供且确认时才能写。

默认 30 秒动作分配（仅样例，四段里可以有多个视觉节拍）：

| 时间轴 | 画面描述 | 口播文案示例（按产品改写） |
|---|---|---|
| 00:00–00:07 | 0–3s 放大痛点或直接展示反常识动作；自然交代场景 | “This is the one thing that kept getting in my way.” |
| 00:07–00:15 | 切手部近景，给一个完整的拿起／打开／使用过程 | “Here’s how it works. I put it here, then…” |
| 00:15–00:22 | 同角度展示能观察到的变化，避免虚假对照 | “Now I can see everything without moving it around.” |
| 00:22–00:30 | 切回用户场景，产品自然留在构图里 | “If this is your setup too, the details are in the cart.” |

写完每版重新用自然语速读一遍，剪短塞不下的台词，而非要求模型加速。手部特写可用画外音，自拍口播在正脸可见时再做对口型。默认避免生成画面字幕和特价贴纸；用户明确要字幕时用后期单独叠加，商品包装文字按源图保留。

## Muse prompt 骨架

每段按模型实际参数单设画幅和秒数。画面说明可用简洁英文，口播逐字保留目标语言，切勿把示例占位符送入模型。

- **References** — First frame starts exactly from the single reference image; product photos define packaging, color, lettering, proportions and grip. If a storyboard grid is attached, use its panels in order only as beats; never show a grid in the output. Name only references actually passed.
- **Time / action** — 0–2s [one visible movement]; 2–5s [one precise use action]; 5–8s [result/reaction or natural cut]. Replace timing with actual segment length. State stable lighting, product and wardrobe.
- **Camera and sound** — vertical 9:16 smartphone, subtle handheld motion and home daylight; one distinct speaking voice, clean room tone and believable incidental sounds.
- **Dialogue** — [voice/language/on-camera or VO] says exactly “…” at a conversational pace, with a short natural beat. No extra line, voice-over, graphics or auto-generated captions unless specified.

### 三种风格片段

1. **手持开箱 / 日常随拍**：Handheld smartphone selfie in a lived-in apartment, soft morning window light, casual clothes, natural skin texture and slight camera drift. Hold the product at a believable scale. Lower the camera toward the hands as the box opens. Friendly, spontaneous delivery; no studio lighting.
2. **痛点 → 解决**：Vertical smartphone clip in an everyday home setup. Open on the person actually struggling with the specific problem. Keep the setting and conditions unchanged while they demonstrate the product in one readable motion. End on a small, believable reaction and a visible result, not an exaggerated before/after effect.
3. **产品特写 + 使用**：Close-up of hands using the product on a wooden kitchen counter or desk in afternoon window light. Show the detail that proves the use case. Let the packaging remain legible when it faces camera, and do not change its shape, scale, or label. Natural grip, touch and room tone; no CGI shine or studio gloss.
