import { App, Button, Input, InputNumber, Select } from "antd";
import { nanoid } from "nanoid";
import { useState } from "react";
import { AppModal } from "@/components/ui/product/app-modal";
import { executeWorkspaceOperation } from "@/services/api/operations";
import { hasUnconfirmedCanvasEdits, openLocalCanvasProject, refreshLocalCanvasProjectIfChanged, syncLocalCanvasProjectToBackend } from "@/services/local-workspace-repository";
import { canvasDocumentBase, flushCanvasStorePersistence } from "@/stores/canvas/use-canvas-store";
import { useEffectiveConfig } from "@/stores/use-config-store";
import type { CanvasNodeData } from "@/types/canvas";

export type DeriveMode = "shots" | "grid" | "facts";
const titles = { shots: "自动拆镜", grid: "宫格拆图", facts: "视频反推 · 多格式" };
const formats = [
    ["storyboard_table", "分镜表"],
    ["video_prompt", "视频提示词"],
    ["frame_and_video", "首帧与视频"],
    ["style_dna", "风格与运镜"],
    ["fact_json", "事实 JSON"],
].map(([value, label]) => ({ value, label }));
type Facts = { mediaMeta?: { truncated?: boolean; analyzedSec?: number }; shots?: unknown[]; styleDNA?: { visualStyle?: string } };
type Compiled = { text?: string; framePrompt?: string; videoPrompt?: string };

async function syncSource(canvasId: string, node: CanvasNodeData) {
    await flushCanvasStorePersistence();
    await syncLocalCanvasProjectToBackend(canvasId);
    const project = openLocalCanvasProject(canvasId);
    if (!project || project.summaryOnly || hasUnconfirmedCanvasEdits(canvasId)) throw new Error("请等待画布保存后重试");
    const source = project.nodes.find((item) => item.id === node.id);
    if (!source || source.type !== node.type || source.metadata?.storageKey !== node.metadata?.storageKey || source.metadata?.content !== node.metadata?.content) throw new Error("素材已变更，请重新选择节点");
    return Math.max(0, canvasDocumentBase(canvasId)?.revision ?? 0, project.revision ?? 0);
}

export function CanvasDerivePanel({ projectId: canvasId, node, mode, close }: { projectId: string; node: CanvasNodeData; mode: DeriveMode; close: () => void }) {
    const { message } = App.useApp();
    const config = useEffectiveConfig();
    const [rows, setRows] = useState(3);
    const [columns, setColumns] = useState(3);
    const [maxShots, setMaxShots] = useState(12);
    const [busy, setBusy] = useState(false);
    const [outputMode, setOutput] = useState("storyboard_table");
    const review = node.metadata?.nativeReview;
    const attached = review?.resourceId && node.metadata?.storageKey === "resource:"+review.resourceId && review.factIR?.shots?.length ? review : undefined;
    const [facts, setFacts] = useState<Facts | undefined>(() => !/^local-antigravity::/i.test(config.mediaReviewModel || "") && /astra|codex/i.test(config.mediaReviewModel || "") ? attached?.factIR : undefined);
    const [raw, setRaw] = useState("");
    const [result, setResult] = useState("");
    const [error, setError] = useState("");
    const targetModel = config.videoModel || "generic";
    const localGemini = /^local-antigravity::/i.test(config.mediaReviewModel || "");
    const nativeOnly = localGemini || /astra|codex/i.test(config.mediaReviewModel || "");
    const isFacts = mode === "facts";
    const [operationId] = useState(() => "derive:" + nanoid());
    async function run() {
        if (busy) return;
        setBusy(true);
        setError("");
        try {
            const nodeId = node.id;
            if (!isFacts) {
                const expectedRevision = await syncSource(canvasId, node);
                const op = mode === "grid" ? "canvas.image.split_grid" : "canvas.video.split_shots";
                const options = mode === "grid" ? { rows, columns } : { maxShots };
                const response = await executeWorkspaceOperation<{ revision: number; shotCount?: number; cells?: unknown[] }>(op, {
                    opId: [operationId, rows, columns, maxShots, expectedRevision].join(":"),
                    params: { canvasId, nodeId, expectedRevision, ...options },
                });
                close();
                try {
                    await refreshLocalCanvasProjectIfChanged(canvasId);
                    if ((openLocalCanvasProject(canvasId)?.revision ?? 0) < response.result.revision) throw new Error();
                    message.success(mode === "grid" ? `已拆出 ${response.result.cells?.length} 张图片` : `已拆出 ${response.result.shotCount} 个镜头及分镜表`);
                } catch {
                    message.warning("结果已保存，请刷新画布查看，不要重复提交");
                }
                return;
            }
            let factIR = facts;
            if (!factIR && raw.trim()) {
                const input = JSON.parse(raw);
                factIR = input?.factIR ?? input;
                if (!(Array.isArray(factIR?.shots) && factIR.shots.length) && !factIR?.styleDNA?.visualStyle) throw new Error("请提供包含 shots 或 styleDNA 的事实 JSON");
            }
            let compiled: Compiled;
            if (factIR) {
                const response = await executeWorkspaceOperation<Compiled>("media.compile_facts", { params: { canvasId, factIR, outputMode, targetModel, ...(attached && facts === attached.factIR ? { includeAudio: attached.audioReviewed } : {}) } });
                compiled = response.result;
            } else {
                if (nativeOnly) throw new Error("请先导入原片分析结果");
                await syncSource(canvasId, node);
                const response = await executeWorkspaceOperation<{ factIR: Facts; compiled: Compiled }>("media.analyze_facts", { params: { canvasId, nodeId, outputMode, targetModel } });
                factIR = response.result.factIR;
                compiled = response.result.compiled;
            }
            setFacts(factIR);
            setResult(compiled.text || [compiled.framePrompt, compiled.videoPrompt].filter(Boolean).join("\n\n"));
        } catch (e) {
            setError(e instanceof SyntaxError ? "JSON 格式有误，请检查后重试" : e instanceof Error ? e.message : "操作未完成");
        } finally {
            setBusy(false);
        }
    }
    return (
        <AppModal open scrollBody title={titles[mode]} width={isFacts ? 680 : 460} footer={null} onCancel={close} closable={!busy} keyboard={!busy} maskClosable={!busy}>
            <div data-canvas-keyboard-scope className="flex flex-col gap-4">
                <strong className="truncate">{node.title}</strong>
                {mode === "grid" && (
                    <>
                        <p>本地等分原图，按从左到右、从上到下排列，保留原图。</p>
                        <div className="flex gap-4">
                            <label>
                                行 <InputNumber min={1} max={5} precision={0} value={rows} disabled={busy} onChange={(v) => setRows(v ?? 3)} />
                            </label>
                            <label>
                                列 <InputNumber min={1} max={5} precision={0} value={columns} disabled={busy} onChange={(v) => setColumns(v ?? 3)} />
                            </label>
                        </div>
                    </>
                )}
                {mode === "shots" && (
                    <>
                        <p>本地检测切点，生成视频片段、关键帧和分镜表。此操作不调用生成模型。</p>
                        <label>
                            最多镜头数 <InputNumber min={2} max={20} precision={0} value={maxShots} disabled={busy} onChange={(n) => setMaxShots(n ?? 12)} />
                        </label>
                    </>
                )}
                {isFacts && (
                    <>
                        <p>
                            {facts
                                ? (facts === attached?.factIR ? "已载入 Codex 分析 · "+(attached.audioReviewed ? "已审查音轨" : "音轨未核实") : "已取得事实，切换格式后只做本地转换。")
                                : localGemini
                                  ? "本机 Gemini 使用原片通道。请粘贴已有的原片分析事实 JSON，面板不会改用分片模型。"
                                : nativeOnly
                                  ? "在 Codex 中审查原片并回写后，重新打开此面板即可载入。也可手动导入 JSON。"
                                  : "留空时调用已配置的多模态模型分析前 60 秒，可能消耗额度。也可直接导入已有事实 JSON。"}
                        </p>
                        {!facts && <Input.TextArea rows={3} disabled={busy} aria-label="事实 JSON" value={raw} placeholder={'{"shots":[{"index":1,"startSec":0,"endSec":3,"action":"展示商品"}]}'} onChange={(e) => setRaw(e.target.value)} />}
                        {facts?.mediaMeta?.truncated && <p>仅分析前 {facts.mediaMeta.analyzedSec} 秒，未覆盖完整原片。</p>}
                        <Select
                            aria-label="输出格式"
                            disabled={busy}
                            options={formats}
                            value={outputMode}
                            onChange={(v) => {
                                setOutput(v);
                                setResult("");
                            }}
                        />
                        {result && <Input.TextArea readOnly value={result} autoSize={{ minRows: 5, maxRows: 14 }} aria-label="反推结果" />}
                    </>
                )}
                {error && (
                    <p role="alert" className="text-red-500">
                        {error}
                    </p>
                )}
                <div className="flex justify-end gap-2">
                    {result && (
                        <Button
                            onClick={() =>
                                navigator.clipboard.writeText(result).then(
                                    () => message.success("已复制"),
                                    () => message.warning("请手动复制"),
                                )
                            }
                        >
                            复制结果
                        </Button>
                    )}
                    <Button disabled={busy} onClick={close}>
                        关闭
                    </Button>
                    <Button type="primary" loading={busy} disabled={(mode === "grid" && rows * columns < 2) || (isFacts && nativeOnly && !facts && !raw.trim())} onClick={run}>
                        {isFacts ? (facts || raw.trim() ? "本地转换" : "分析原片") : titles[mode]}
                    </Button>
                </div>
            </div>
        </AppModal>
    );
}
