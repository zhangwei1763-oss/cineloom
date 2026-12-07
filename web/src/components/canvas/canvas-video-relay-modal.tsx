import { useEffect, useMemo, useRef, useState } from "react";
import { Alert, Button, Input, Select, Slider, Switch } from "antd";
import { Film, PlaySquare, Sparkles } from "lucide-react";

import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import { inferSplitReplicateRatio } from "@/lib/canvas/canvas-video-split-replicate";
import type { VideoRelayOptions } from "@/lib/canvas/canvas-video-relay";
import { configuredModelDisplayName, modelCompatibilityError, type ModelRequirements } from "@/lib/model-selection";
import { selectableModelsByCapability, type AiConfig } from "@/stores/use-config-store";
import type { CanvasNodeData } from "@/types/canvas";

type CanvasVideoRelayModalProps = {
    node: CanvasNodeData;
    open: boolean;
    config: AiConfig;
    imageNodes: CanvasNodeData[];
    submitting?: boolean;
    onClose: () => void;
    onConfirm: (options: VideoRelayOptions) => Promise<void> | void;
};

const RELAY_SECONDS_OPTIONS = [
    { value: 4, label: "4 秒" },
    { value: 5, label: "5 秒（推荐）" },
    { value: 6, label: "6 秒" },
    { value: 8, label: "8 秒" },
    { value: 10, label: "10 秒" },
];

export function CanvasVideoRelayModal({
    node,
    open,
    config,
    imageNodes,
    submitting = false,
    onClose,
    onConfirm,
}: CanvasVideoRelayModalProps) {
    const durationMs = Math.max(0, node.metadata?.durationMs || 0);
    const defaultTailMs = durationMs > 200 ? durationMs - 80 : 0;
    const inferredRatio = useMemo(
        () => node.metadata?.size || inferSplitReplicateRatio(
            node.metadata?.naturalWidth || node.width,
            node.metadata?.naturalHeight || node.height,
        ),
        [node.height, node.metadata?.naturalHeight, node.metadata?.naturalWidth, node.metadata?.size, node.width],
    );

    const videoRef = useRef<HTMLVideoElement | null>(null);
    const [useCustomTailTime, setUseCustomTailTime] = useState(false);
    const [tailTimeMs, setTailTimeMs] = useState<number>(defaultTailMs);
    const [seconds, setSeconds] = useState<number>(5);
    const [ratio, setRatio] = useState<string>(inferredRatio);
    const [generateAudio, setGenerateAudio] = useState<boolean>(node.metadata?.generateAudio !== "false");
    const [helperImageNodeId, setHelperImageNodeId] = useState<string>("");
    const [sharedVisualBible, setSharedVisualBible] = useState<string>(
        node.metadata?.videoFidelityMeta?.sharedVisualBible || "",
    );
    const defaultHappenedBefore =
        node.metadata?.videoFidelityMeta?.plotSummary?.actionProgression
        || node.metadata?.videoFidelityMeta?.plotSummary?.sceneSummary
        || (node.metadata?.prompt || "").slice(0, 120);
    const defaultStartPose = node.metadata?.videoFidelityMeta?.plotSummary?.endState || "";
    const [happenedBefore, setHappenedBefore] = useState<string>(defaultHappenedBefore);
    const [startPoseAndDirection, setStartPoseAndDirection] = useState<string>(defaultStartPose);
    const [actionGoal, setActionGoal] = useState<string>("");
    const [endState, setEndState] = useState<string>("");
    const [dialogue, setDialogue] = useState<string>("");
    const [submitError, setSubmitError] = useState<string>("");

    const requirements = useMemo<ModelRequirements>(() => ({
        capability: "video",
        input: {
            textCount: 0,
            imageCount: helperImageNodeId ? 2 : 1,
            videoCount: 0,
            audioCount: 0,
            characterCount: 0,
        },
        videoSeconds: String(seconds),
        options: {
            size: ratio,
            videoSeconds: seconds,
            videoGenerateAudio: generateAudio,
        },
    }), [generateAudio, helperImageNodeId, ratio, seconds]);

    const videoModelOptions = useMemo(() => {
        const models = selectableModelsByCapability(config, "video");
        return models.map((id) => {
            const name = configuredModelDisplayName(config, id);
            const compatErr = modelCompatibilityError(config, id, requirements);
            const baseLabel = name && name !== id ? `${name} (${id})` : id;
            return {
                value: id,
                compatible: !compatErr,
                label: compatErr ? `${baseLabel} · 不完全兼容` : baseLabel,
            };
        });
    }, [config, requirements]);

    const defaultModel = useMemo(() => {
        const preferred = (node.metadata?.model || config.videoModel || "").trim();
        const preferredEntry = videoModelOptions.find((item) => item.value === preferred);
        if (preferredEntry?.compatible) return preferredEntry.value;
        const firstCompatible = videoModelOptions.find((item) => item.compatible);
        return firstCompatible?.value || preferredEntry?.value || videoModelOptions[0]?.value || preferred || "muse-video";
    }, [config.videoModel, node.metadata?.model, videoModelOptions]);

    const [model, setModel] = useState<string>(defaultModel);

    useEffect(() => {
        if (!open) return;
        setModel(defaultModel);
        setRatio(inferredRatio);
        setTailTimeMs(defaultTailMs);
        setUseCustomTailTime(false);
        setSharedVisualBible(node.metadata?.videoFidelityMeta?.sharedVisualBible || "");
        setHappenedBefore(defaultHappenedBefore);
        setStartPoseAndDirection(defaultStartPose);
        setSubmitError("");
    }, [defaultHappenedBefore, defaultModel, defaultStartPose, defaultTailMs, inferredRatio, node.metadata?.videoFidelityMeta?.sharedVisualBible, open]);

    useEffect(() => {
        const el = videoRef.current;
        if (!el || !open || !useCustomTailTime) return;
        if (Number.isFinite(tailTimeMs)) {
            el.currentTime = Math.max(0, tailTimeMs / 1000);
        }
    }, [open, tailTimeMs, useCustomTailTime]);

    const selectedModelError = useMemo(() => {
        const chosen = model.trim() || defaultModel;
        if (!chosen) return "请先选择视频模型";
        return modelCompatibilityError(config, chosen, requirements);
    }, [config, defaultModel, model, requirements]);

    const imageOptions = useMemo(() => [
        { value: "", label: "仅用抽取的真实尾帧起拍（推荐·更稳）" },
        ...imageNodes.map((img, idx) => ({
            value: img.id,
            label: img.title?.trim() || `画布图片 ${idx + 1}`,
        })),
    ], [imageNodes]);

    const submit = async (autoGenerate: boolean) => {
        if (submitting) return;
        if (autoGenerate && selectedModelError) return;
        setSubmitError("");
        try {
            await onConfirm({
                model: model.trim() || defaultModel,
                ratio,
                seconds,
                generateAudio,
                tailFrameTimeMs: useCustomTailTime ? Math.round(tailTimeMs) : undefined,
                sharedVisualBible: sharedVisualBible.trim(),
                happenedBefore: happenedBefore.trim(),
                startPoseAndDirection: startPoseAndDirection.trim(),
                actionGoal: actionGoal.trim(),
                endState: endState.trim(),
                dialogue: dialogue.trim() || undefined,
                helperImageNodeId: helperImageNodeId || undefined,
                autoGenerate,
            });
        } catch (error) {
            setSubmitError(error instanceof Error && error.message.trim() ? error.message.trim() : "抽尾帧续拍失败，请稍后重试");
        }
    };

    const previewUrl = node.metadata?.content || "";

    return (
        <AppModal
            open={open}
            centered
            width={640}
            title={(
                <div className="flex items-center gap-2">
                    <PlaySquare className="size-4 text-[var(--canvas-accent)]" />
                    <span>从此段继续拍（真尾帧接力）</span>
                </div>
            )}
            onCancel={submitting ? undefined : onClose}
            maskClosable={!submitting}
            closable={!submitting}
            footer={null}
        >
            <div className="space-y-3.5 py-1 text-sm">
                <div className="flex gap-3 rounded-xl border border-[var(--canvas-border)] bg-[var(--canvas-surface-subtle)] p-3">
                    {previewUrl ? (
                        <video
                            ref={videoRef}
                            src={previewUrl}
                            controls
                            muted
                            playsInline
                            className="h-28 w-40 shrink-0 rounded-lg bg-black object-contain"
                        />
                    ) : null}
                    <div className="min-w-0 flex-1 space-y-2 text-xs">
                        <div className="flex items-center gap-1.5 font-medium text-[var(--canvas-text)]">
                            <Film className="size-3.5 shrink-0" />
                            <span className="truncate">上段成片：{node.title || "当前视频"}</span>
                        </div>
                        <div className="flex items-center justify-between gap-2">
                            <span className="text-[11px] text-[var(--canvas-muted)]">
                                末尾若有黑场/拖影，可向前微调选干净帧（同步记录上段裁切出点）
                            </span>
                            <Switch
                                size="small"
                                checked={useCustomTailTime}
                                disabled={submitting || durationMs <= 0}
                                onChange={setUseCustomTailTime}
                            />
                        </div>
                        {useCustomTailTime && durationMs > 0 ? (
                            <div className="space-y-1">
                                <Slider
                                    min={0}
                                    max={durationMs}
                                    step={50}
                                    value={tailTimeMs}
                                    disabled={submitting}
                                    onChange={(val) => setTailTimeMs(val)}
                                />
                                <div className="text-[11px] text-[var(--canvas-muted)]">
                                    选取接力画面：{(tailTimeMs / 1000).toFixed(2)}s / {(durationMs / 1000).toFixed(2)}s（时间线将把上段出点裁到同一画面）
                                </div>
                            </div>
                        ) : (
                            <div className="text-[11px] text-[var(--canvas-muted)]">
                                默认自动从已落盘视频的真实最后一帧抽图作为下一段起始输入。
                            </div>
                        )}
                    </div>
                </div>

                {selectedModelError ? (
                    <Alert type="warning" showIcon message="所选模型与当前参数不完全兼容" description={selectedModelError} />
                ) : null}

                <div className="grid grid-cols-3 gap-2.5">
                    <label className="space-y-1">
                        <span className="block text-xs font-medium text-[var(--canvas-muted)]">续拍模型</span>
                        <Select
                            className="w-full"
                            value={model}
                            disabled={submitting}
                            onChange={setModel}
                            options={videoModelOptions.length ? videoModelOptions : [{ value: defaultModel, label: defaultModel, compatible: true }]}
                        />
                    </label>
                    <label className="space-y-1">
                        <span className="block text-xs font-medium text-[var(--canvas-muted)]">续拍时长</span>
                        <Select className="w-full" value={seconds} disabled={submitting} onChange={setSeconds} options={RELAY_SECONDS_OPTIONS} />
                    </label>
                    <label className="space-y-1">
                        <span className="block text-xs font-medium text-[var(--canvas-muted)]">辅助参考图（可选）</span>
                        <Select className="w-full" value={helperImageNodeId} disabled={submitting} onChange={setHelperImageNodeId} options={imageOptions} />
                    </label>
                </div>

                <label className="block space-y-1">
                    <span className="block text-xs font-medium text-[var(--canvas-muted)]">共享视觉设定（自动继承上段）</span>
                    <Input
                        disabled={submitting}
                        value={sharedVisualBible}
                        onChange={(e) => setSharedVisualBible(e.target.value)}
                        placeholder="场景、光影、人物服装与镜头质感保持一致"
                    />
                </label>

                <div className="grid grid-cols-2 gap-2.5">
                    <label className="space-y-1">
                        <span className="block text-xs font-medium text-[var(--canvas-muted)]">已发生什么（避免重复起势）</span>
                        <Input.TextArea
                            rows={2}
                            disabled={submitting}
                            value={happenedBefore}
                            onChange={(e) => setHappenedBefore(e.target.value)}
                            placeholder="例如：女侠已取出牛皮纸包并展开"
                        />
                    </label>
                    <label className="space-y-1">
                        <span className="block text-xs font-medium text-[var(--canvas-muted)]">从哪一姿势与方向开始（对齐尾帧）</span>
                        <Input.TextArea
                            rows={2}
                            disabled={submitting}
                            value={startPoseAndDirection}
                            onChange={(e) => setStartPoseAndDirection(e.target.value)}
                            placeholder="例如：猫低头看向纸包，身体朝右，前爪落回石台"
                        />
                    </label>
                </div>

                <div className="grid grid-cols-2 gap-2.5">
                    <label className="space-y-1">
                        <span className="block text-xs font-medium text-[var(--canvas-muted)]">本段只完成什么（单动作推进）</span>
                        <Input.TextArea
                            rows={2}
                            disabled={submitting}
                            value={actionGoal}
                            onChange={(e) => setActionGoal(e.target.value)}
                            placeholder="例如：猫谨慎迈出一步轻嗅小鱼干，女侠嘴角微扬"
                        />
                    </label>
                    <label className="space-y-1">
                        <span className="block text-xs font-medium text-[var(--canvas-muted)]">本段停在哪（方便再接下段）</span>
                        <Input.TextArea
                            rows={2}
                            disabled={submitting}
                            value={endState}
                            onChange={(e) => setEndState(e.target.value)}
                            placeholder="例如：猫叼起一条小鱼干抬头看镜头，停在平稳中景"
                        />
                    </label>
                </div>

                <div className="flex items-center justify-between gap-3 rounded-xl border border-[var(--canvas-border)] px-3 py-2">
                    <Input
                        size="small"
                        className="flex-1"
                        disabled={submitting}
                        value={dialogue}
                        onChange={(e) => setDialogue(e.target.value)}
                        placeholder="本段台词（可选，留空表示无对白）"
                    />
                    <div className="flex shrink-0 items-center gap-2 text-xs">
                        <span className="text-[var(--canvas-muted)]">原生有声</span>
                        <Switch size="small" checked={generateAudio} disabled={submitting} onChange={setGenerateAudio} />
                    </div>
                </div>

                {submitError ? (
                    <Alert type="error" showIcon message="抽尾帧续拍失败" description={submitError} />
                ) : null}

                <div className="flex items-center justify-end gap-2 pt-1">
                    <Button disabled={submitting} onClick={onClose}>取消</Button>
                    <Button loading={submitting} onClick={() => void submit(false)}>
                        抽尾帧并创建续拍节点
                    </Button>
                    <Button
                        type="primary"
                        icon={<Sparkles className="size-3.5" />}
                        loading={submitting}
                        disabled={Boolean(selectedModelError)}
                        onClick={() => void submit(true)}
                    >
                        抽尾帧并立即生成本段
                    </Button>
                </div>
            </div>
        </AppModal>
    );
}
