type Options = {
    lang?: string;
    scene?: string;
    target?: number;
    match?: boolean;
    mode?: string;
    vector?: number[];
    reference?: string;
    description?: string;
    dictionary?: string;
};

const emotions = ["开心", "愤怒", "悲伤", "恐惧", "厌恶", "低落", "惊讶", "平静"];

export function IndexVoiceControls({ value, voices, change }: { value: string; voices: { id: string; name: string }[]; change: (text: string) => void }) {
    let o: Options = {};
    if (value) {
        try {
            const obj = JSON.parse(value);
            if (obj && typeof obj === "object" && !Array.isArray(obj)) o = obj;
            else o = { mode: "text", description: value };
        } catch {
            o = { mode: "text", description: value };
        }
    }
    const update = (patch: Options) => change(JSON.stringify({ ...o, ...patch }));
    const field = "w-full rounded-lg border border-current/20 bg-transparent px-2 py-1.5 text-sm";
    const vec = emotions.map((_, i) => Number(o.vector?.[i]) || 0);
    return (
        <section data-canvas-keyboard-scope className="space-y-3 text-xs" onKeyDown={(e) => e.stopPropagation()}>
            <strong>IndexTTS 2.5 · 本机配音</strong>
            <div className="grid grid-cols-2 gap-2">
                <label>
                    语言
                    <select className={field} value={o.lang || "auto"} onChange={(e) => update({ lang: e.target.value })}>
                        {Object.entries({ auto: "自动识别", ZH: "中文", EN: "英语", JA: "日语", ES: "西班牙语", AR: "阿拉伯语" }).map(([id, label]) => (
                            <option key={id} value={id}>
                                {label}
                            </option>
                        ))}
                    </select>
                </label>
                <label>
                    场景
                    <select
                        className={field}
                        value={o.scene || "manual"}
                        onChange={(e) => {
                            const scene = e.target.value;
                            update({ scene, match: scene === "replica", target: 0, mode: scene === "drama" ? "vector" : "default", vector: scene === "drama" ? [0, 0, 0, 0, 0, 0, 0, 0.7] : undefined });
                        }}
                    >
                        {Object.entries({ manual: "自定义", commerce: "电商带货", history: "古风解说", drama: "剧情短剧", replica: "视频复刻" }).map(([id, label]) => (
                            <option key={id} value={id}>
                                {label}
                            </option>
                        ))}
                    </select>
                </label>
            </div>
            {o.scene === "commerce" || o.scene === "history" ? <p>默认 1× 时按场景采用{o.scene === "commerce" ? "热情 · 1.12×" : "沉稳 · 0.9×"}；其他语速优先。</p> : null}
            <label className="flex items-center gap-2">
                <input type="checkbox" checked={!!o.match} onChange={(e) => update({ match: e.target.checked, target: 0 })} />
                匹配关联视频时长
            </label>
            {o.match ? (
                <p>连接一个视频片段，提交时读取时长。</p>
            ) : (
                <label className="block">
                    目标时长（秒）
                    <input className={field} type="number" min={0.2} max={600} step={0.1} placeholder={o.scene === "replica" ? "必填，或关联视频" : "留空按语速生成"} value={o.target || ""} onChange={(e) => update({ target: Number(e.target.value) })} />
                    {o.scene === "replica" && !(o.target && o.target >= 0.2) ? (
                        <p className="mt-1 mb-0 text-[11px] text-amber-500">视频复刻模式需填写目标时长（≥ 0.2 秒），或勾选上方「匹配关联视频时长」并连线一个视频节点。</p>
                    ) : null}
                </label>
            )}
            <label className="block">
                情绪来源
                <select className={field} value={o.mode || "default"} onChange={(e) => update({ mode: e.target.value })}>
                    <option value="default" disabled={o.scene === "drama"}>
                        跟随场景或音色
                    </option>
                    <option value="reference">参考音频</option>
                    <option value="vector">八维调节</option>
                    <option value="text">文字描述 · QwenEmotion</option>
                </select>
            </label>
            {o.mode === "reference" && (
                <div>
                    <select aria-label="情绪参考音频" className={field} value={o.reference || ""} onChange={(e) => update({ reference: e.target.value })}>
                        <option value="">通过上方音色库导入或选择</option>
                        {voices.map((v) => (
                            <option key={v.id} value={v.id}>
                                {v.name}
                            </option>
                        ))}
                    </select>
                    {!o.reference ? (
                        <p className="mt-1 mb-0 text-[11px] text-amber-500">请选择一个本地情绪参考音频，否则提交将校验失败。</p>
                    ) : null}
                </div>
            )}
            {o.mode === "vector" &&
                emotions.map((label, i) => (
                    <label key={label} className="flex items-center gap-2">
                        {label}
                        <input
                            className="min-w-0 flex-1"
                            type="range"
                            min={0}
                            max={1}
                            step={0.05}
                            value={vec[i]}
                            onChange={(e) => {
                                vec[i] = Number(e.target.value);
                                update({ vector: vec });
                            }}
                        />
                        {vec[i].toFixed(2)}
                    </label>
                ))}
            {o.mode === "text" && (
                <div>
                    <textarea className={field} aria-label="情绪描述" maxLength={300} placeholder="如：先惊讶，随后释然。首次使用加载情绪模型。" value={o.description || ""} onChange={(e) => update({ description: e.target.value })} />
                    {!o.description?.trim() ? (
                        <p className="mt-1 mb-0 text-[11px] text-amber-500">已选择文字描述模式，请填写情绪描述（或改回「跟随场景或音色」），否则提交将校验失败。</p>
                    ) : null}
                </div>
            )}
            <details>
                <summary className="cursor-pointer">节点发音词典</summary>
                <textarea aria-label="发音词典" className={field} maxLength={1800} rows={4} value={o.dictionary || ""} placeholder={"每行一条，例如\n行=HANG2\n重=CHONG2"} onChange={(e) => update({ dictionary: e.target.value })} />
            </details>
        </section>
    );
}
