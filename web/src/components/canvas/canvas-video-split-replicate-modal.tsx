import { useEffect, useMemo, useState } from "react";
import { Alert, Button, Input, Segmented, Select, Switch, Tag } from "antd";
import { Clapperboard, Film, ShieldCheck, Sparkles } from "lucide-react";

import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import { resolveVideoPlotAnalysisModel } from "@/lib/canvas/canvas-video-plot-analysis";
import {
    buildSplitReplicateSegmentPrompt,
    inferSplitReplicateRatio,
    resolveFidelityLockAndReplace,
    type VideoSplitReplicateOptions,
    type VideoSplitReplicateWorkflowMode,
} from "@/lib/canvas/canvas-video-split-replicate";
import { modelCapabilityConfigFor, videoDurationAllowed } from "@/lib/model-capabilities";
import { hasDeclaredModelCapability, configuredModelDisplayName, modelCompatibilityError, type ModelRequirements } from "@/lib/model-selection";
import { selectableModelsByCapability, type AiConfig } from "@/stores/use-config-store";
import type { CanvasNodeData, CanvasVideoFidelityReferenceMode } from "@/types/canvas";

export { buildSplitReplicateSegmentPrompt, inferSplitReplicateRatio, type VideoSplitReplicateOptions };

type CanvasVideoSplitReplicateModalProps = {
    node: CanvasNodeData;
    open: boolean;
    config: AiConfig;
    imageNodes: CanvasNodeData[];
    submitting?: boolean;
    submittingStage?: string;
    onClose: () => void;
    onConfirm: (options: VideoSplitReplicateOptions) => Promise<void> | void;
};

const RATIO_OPTIONS = [
    { value: "9:16", label: "9:16 竖屏（短视频）" },
    { value: "16:9", label: "16:9 横屏" },
    { value: "1:1", label: "1:1 方形" },
    { value: "3:4", label: "3:4 竖版" },
    { value: "4:3", label: "4:3 横版" },
];

const FIDELITY_REFERENCE_MODE_OPTIONS: Array<{ value: CanvasVideoFidelityReferenceMode; label: string }> = [
    { value: "start_and_storyboard", label: "开场帧 + 九宫格动作推演图（推荐·完整还原动作与情节）" },
    { value: "start_frame", label: "仅原片开场帧起拍（纯文字驱动剧情，零分屏风险）" },
    { value: "start_and_references", label: "开场帧 + 1 张辅助参考图（仅换主体或画风）" },
    { value: "video_motion_ref", label: "原片动作参考（送分段原视频，不声明首帧约束）" },
];

export function CanvasVideoSplitReplicateModal({
    node,
    open,
    config,
    imageNodes,
    submitting = false,
    submittingStage = "",
    onClose,
    onConfirm,
}: CanvasVideoSplitReplicateModalProps) {
    const inferredRatio = useMemo(
        () => inferSplitReplicateRatio(
            node.metadata?.naturalWidth || node.width,
            node.metadata?.naturalHeight || node.height,
        ),
        [node.height, node.metadata?.naturalHeight, node.metadata?.naturalWidth, node.width],
    );

    const [workflowMode, setWorkflowMode] = useState<VideoSplitReplicateWorkflowMode>("fidelity");
    const [mode, setMode] = useState<"scenes" | "fixed">("scenes");
    const [manualSeconds, setSegmentSeconds] = useState<number>(0);
    const [maxSegments, setMaxSegments] = useState<number>(10);
    const [ratio, setRatio] = useState<string>(inferredRatio);
    const [fidelityReferenceMode, setFidelityReferenceMode] = useState<CanvasVideoFidelityReferenceMode>("start_and_storyboard");
    const [referenceImageNodeId, setReferenceImageNodeId] = useState<string>("");
    const [replaceSubject, setReplaceSubject] = useState<boolean>(false);
    const [replaceStyle, setReplaceStyle] = useState<boolean>(false);
    const [sharedVisualBible, setSharedVisualBible] = useState<string>("");
    const [representativeShotIndex, setRepresentativeShotIndex] = useState<number>(1);
    const [generateAudio, setGenerateAudio] = useState<boolean>(true);
    const [includeTranscript, setIncludeTranscript] = useState<boolean>(true);
    const [analyzePlot, setAnalyzePlot] = useState<boolean>(true);
    const [userInstruction, setUserInstruction] = useState<string>("");
    const [submitError, setSubmitError] = useState<string>("");

    const textModelOptions = useMemo(() => {
        const models = selectableModelsByCapability(config, "text");
        return models.map((id) => {
            const name = configuredModelDisplayName(config, id);
            return {
                value: id,
                label: name && name !== id ? `${name} (${id})` : id,
            };
        });
    }, [config]);
    const defaultPlotModel = useMemo(() => resolveVideoPlotAnalysisModel(config), [config]);
    const [plotAnalysisModel, setPlotAnalysisModel] = useState<string>(defaultPlotModel);

    const isFidelity = workflowMode === "fidelity";
    const usesSourceVideoRef = !isFidelity || fidelityReferenceMode === "video_motion_ref";
    const imageInputCount = isFidelity
        ? fidelityReferenceMode === "start_and_storyboard"
            ? (referenceImageNodeId ? 3 : 2)
            : fidelityReferenceMode === "start_frame"
                ? 1
                : fidelityReferenceMode === "start_and_references"
                    ? (referenceImageNodeId ? 2 : 1)
                    : (referenceImageNodeId ? 1 : 0)
        : (referenceImageNodeId ? 1 : 0);

    const requirements = useMemo<ModelRequirements>(() => ({
        capability: "video",
        input: {
            textCount: 0,
            imageCount: imageInputCount,
            videoCount: usesSourceVideoRef ? 1 : 0,
            audioCount: 0,
            characterCount: 0,
        },
        options: {
            size: ratio,
            videoGenerateAudio: generateAudio,
        },
    }), [generateAudio, imageInputCount, ratio, usesSourceVideoRef]);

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
        const preferred = (config.videoModel || "").trim();
        const preferredEntry = videoModelOptions.find((item) => item.value === preferred);
        if (preferredEntry?.compatible) return preferredEntry.value;
        const firstCompatible = videoModelOptions.find((item) => item.compatible);
        if (firstCompatible) return firstCompatible.value;
        return preferredEntry?.value || videoModelOptions[0]?.value || preferred || "muse-video";
    }, [config.videoModel, videoModelOptions]);

    const [model, setModel] = useState<string>(defaultModel);

    useEffect(() => {
        if (!open) return;
        setModel(defaultModel);
        setPlotAnalysisModel(defaultPlotModel);
        setRatio(inferredRatio);
        setSubmitError("");
    }, [defaultModel, defaultPlotModel, inferredRatio, open]);

    const supportedSeconds = useMemo(() => {
        const profile = modelCapabilityConfigFor(config, model).video;
        if (!profile || !hasDeclaredModelCapability(config, model, "video") || profile.durationSupported === false) {
            return [4, 5, 6, 7, 8];
        }
        return Array.from({ length: 27 }, (_, i) => i + 4).filter(sec => videoDurationAllowed(profile, sec));
    }, [config, model]);
    const chosenSeconds = supportedSeconds.includes(manualSeconds) ? manualSeconds : 0;
    const segmentSeconds = chosenSeconds || supportedSeconds.at(-1) || 8;
    const selectedModelError = useMemo(() => {
        const chosen = model.trim() || defaultModel;
        if (!chosen) return "请先选择视频模型";
        if (!supportedSeconds.length) return "当前模型没有适用的 4–30 秒整数档位";
        return modelCompatibilityError(config, chosen, { ...requirements, videoSeconds: String(segmentSeconds),
            options: { ...requirements.options, videoSeconds: segmentSeconds } });
    }, [config, defaultModel, model, requirements, segmentSeconds, supportedSeconds]);

    const durationMs = node.metadata?.durationMs || 0;
    const durationSec = durationMs > 0 ? Math.max(1, Math.ceil(durationMs / 1000)) : null;
    const durationExceededError = durationMs > maxSegments * segmentSeconds * 1000
        ? `原视频约 ${durationSec} 秒，当前「最多 ${maxSegments} 段 × 每段上限 ${segmentSeconds} 秒」最多覆盖 ${maxSegments * segmentSeconds} 秒；请调大段数上限或先剪辑裁短。`
        : "";

    const lockSummary = useMemo(
        () => resolveFidelityLockAndReplace({
            replaceSubject,
            replaceStyle,
            hasHelperImage: Boolean(referenceImageNodeId),
        }),
        [referenceImageNodeId, replaceStyle, replaceSubject],
    );

    const imageOptions = useMemo(() => [
        { value: "", label: isFidelity ? "不绑定辅助参考图（仅用原片干净开场帧）" : "不绑定额外参考图（仅参考原片分段）" },
        ...imageNodes.map((img, idx) => ({
            value: img.id,
            label: img.title?.trim() || `画布图片 ${idx + 1}`,
        })),
    ], [imageNodes, isFidelity]);

    const triggerSubmit = async (autoGenerate: boolean, representativeOnly = false) => {
        if (submitting) return;
        if (durationExceededError) return;
        if (autoGenerate && selectedModelError) return;
        setSubmitError("");
        try {
            await onConfirm({
                workflowMode,
                mode,
                segmentSeconds,
                supportedSeconds: supportedSeconds.filter(sec => sec <= segmentSeconds),
                maxSegments,
                model: model.trim() || defaultModel,
                ratio,
                fidelityReferenceMode: isFidelity ? fidelityReferenceMode : "video_motion_ref",
                referenceImageNodeId: (isFidelity && fidelityReferenceMode === "start_frame")
                    ? undefined
                    : (referenceImageNodeId || undefined),
                replaceSubject: isFidelity ? replaceSubject : Boolean(referenceImageNodeId),
                replaceStyle: isFidelity ? replaceStyle : Boolean(referenceImageNodeId),
                sharedVisualBible: isFidelity ? sharedVisualBible.trim() : "",
                representativeShotIndex: isFidelity ? representativeShotIndex : 1,
                generateAudio,
                includeTranscript,
                analyzePlot: analyzePlot && Boolean(plotAnalysisModel.trim() || defaultPlotModel),
                plotAnalysisModel: plotAnalysisModel.trim() || defaultPlotModel || undefined,
                userInstruction: userInstruction.trim(),
                autoGenerate,
                representativeOnly,
            });
        } catch (error) {
            setSubmitError(error instanceof Error && error.message.trim() ? error.message.trim() : "拆段复刻失败，请稍后重试");
        }
    };

    return (
        <AppModal
            open={open}
            centered
            width={620}
            title={(
                <div className="flex items-center gap-2">
                    <Clapperboard className="size-4 text-[var(--canvas-accent)]" />
                    <span>拆段复刻（镜头保真 / 快速拆段）</span>
                </div>
            )}
            onCancel={submitting ? undefined : onClose}
            maskClosable={!submitting}
            closable={!submitting}
            footer={null}
        >
            <div className="space-y-3.5 py-1 text-sm">
                <div className="flex items-center justify-between gap-3 rounded-xl border border-[var(--canvas-border)] bg-[var(--canvas-surface-subtle)] px-3.5 py-2.5">
                    <div className="min-w-0 text-xs">
                        <div className="flex items-center gap-1.5 font-medium text-[var(--canvas-text)]">
                            <Film className="size-3.5 shrink-0" />
                            <span className="truncate">源视频：{node.title || "当前视频"}{durationSec ? `（约 ${durationSec} 秒）` : ""}</span>
                        </div>
                        <div className="mt-0.5 text-[11px] text-[var(--canvas-muted)]">
                            {isFidelity
                                ? "自动生成开场帧 + 3×3 九宫格动作推演图，精准拆解角色对白归属、逐角色动作与运镜，先验 1 个代表镜再推后续镜。"
                                : "直接按分段原片作为参考视频快速建图，适合批量快测。"}
                        </div>
                    </div>
                    <Segmented
                        size="small"
                        disabled={submitting}
                        value={workflowMode}
                        onChange={(val) => setWorkflowMode(val as VideoSplitReplicateWorkflowMode)}
                        options={[
                            { value: "fidelity", label: "保真复刻（推荐）" },
                            { value: "fast", label: "快速拆段" },
                        ]}
                    />
                </div>

                {durationExceededError ? (
                    <Alert type="error" showIcon message={durationExceededError} />
                ) : null}

                {selectedModelError ? (
                    <Alert
                        type="warning"
                        showIcon
                        message="当前所选模型与当前参考模式/音频配置不完全兼容"
                        description={`${selectedModelError}（可切换模型，或先仅创建复刻节点再在画布调整）`}
                    />
                ) : null}

                {isFidelity ? (
                    <div className="space-y-2.5 rounded-xl border border-[var(--canvas-border)] bg-[var(--canvas-surface-subtle)]/50 px-3.5 py-2.5">
                        <div className="flex items-center justify-between gap-2">
                            <span className="flex items-center gap-1.5 text-xs font-medium text-[var(--canvas-text)]">
                                <ShieldCheck className="size-3.5 text-[var(--canvas-accent)]" />
                                保真策略：明确「锁什么」与「换什么」
                            </span>
                            <span className="text-[11px] text-[var(--canvas-muted)]">Muse 为软参考，不承诺硬首帧</span>
                        </div>
                        <label className="block space-y-1">
                            <span className="block text-[11px] font-medium text-[var(--canvas-muted)]">参考模式（禁止同时混送强起始图与原视频）</span>
                            <Select
                                size="small"
                                className="w-full"
                                value={fidelityReferenceMode}
                                disabled={submitting}
                                onChange={(val) => setFidelityReferenceMode(val)}
                                options={FIDELITY_REFERENCE_MODE_OPTIONS}
                            />
                        </label>
                        <div className="grid grid-cols-2 gap-3 pt-0.5">
                            <div className="flex items-center justify-between rounded-lg border border-[var(--canvas-border)] px-2.5 py-1.5">
                                <span className="text-xs text-[var(--canvas-text)]">仅替换主体人物/产品</span>
                                <Switch size="small" checked={replaceSubject} disabled={submitting} onChange={setReplaceSubject} />
                            </div>
                            <div className="flex items-center justify-between rounded-lg border border-[var(--canvas-border)] px-2.5 py-1.5">
                                <span className="text-xs text-[var(--canvas-text)]">仅替换画风与影调</span>
                                <Switch size="small" checked={replaceStyle} disabled={submitting} onChange={setReplaceStyle} />
                            </div>
                        </div>
                        <div className="flex flex-wrap items-center gap-1 text-[11px]">
                            <span className="text-[var(--canvas-muted)]">锁定：</span>
                            {lockSummary.lockedItems.map((item) => (
                                <Tag key={item} color="blue" className="m-0 text-[11px]">{item}</Tag>
                            ))}
                            {lockSummary.replacedItems.length > 0 ? (
                                <>
                                    <span className="ml-1 text-[var(--canvas-muted)]">替换：</span>
                                    {lockSummary.replacedItems.map((item) => (
                                        <Tag key={item} color="orange" className="m-0 text-[11px]">{item}</Tag>
                                    ))}
                                </>
                            ) : null}
                        </div>
                    </div>
                ) : null}

                <div className="grid grid-cols-2 gap-3">
                    <label className="space-y-1.5">
                        <span className="block text-xs font-medium text-[var(--canvas-muted)]">拆段方式</span>
                        <Select
                            className="w-full"
                            value={mode}
                            disabled={submitting}
                            onChange={(val) => setMode(val)}
                            options={[
                                { value: "scenes", label: "智能按切镜合并（区分硬切与拆段）" },
                                { value: "fixed", label: "按固定秒数切分" },
                            ]}
                        />
                    </label>
                    <label className="space-y-1.5">
                        <span className="block text-xs font-medium text-[var(--canvas-muted)]">目标每段时长</span>
                        <Select
                            className="w-full"
                            value={chosenSeconds}
                            disabled={submitting}
                            onChange={(val) => setSegmentSeconds(val)}
                            options={[
                                { value: 0, label: `智能分段（最长 ${supportedSeconds.at(-1) ?? "—"} 秒）` },
                                ...supportedSeconds.map(value => ({ value, label: `每段最多 ${value} 秒` })),
                            ]}
                        />
                    </label>
                </div>

                <div className="grid grid-cols-2 gap-3">
                    <label className="space-y-1.5">
                        <span className="block text-xs font-medium text-[var(--canvas-muted)]">复刻视频模型</span>
                        <Select
                            className="w-full"
                            value={model}
                            disabled={submitting}
                            onChange={(val) => setModel(val)}
                            options={videoModelOptions.length ? videoModelOptions : [{ value: defaultModel, label: defaultModel, compatible: true }]}
                        />
                    </label>
                    <label className="space-y-1.5">
                        <span className="block text-xs font-medium text-[var(--canvas-muted)]">目标画幅</span>
                        <Select
                            className="w-full"
                            value={ratio}
                            disabled={submitting}
                            onChange={(val) => setRatio(val)}
                            options={RATIO_OPTIONS}
                        />
                    </label>
                </div>

                <div className="grid grid-cols-2 gap-3">
                    <label className="space-y-1.5">
                        <span className="block text-xs font-medium text-[var(--canvas-muted)]">
                            {isFidelity ? "辅助参考图（换主体/换画风时可选）" : "角色 / 产品 / 风格参考图（可选）"}
                        </span>
                        <Select
                            className="w-full"
                            value={referenceImageNodeId}
                            disabled={submitting || (isFidelity && fidelityReferenceMode === "start_frame")}
                            onChange={(val) => setReferenceImageNodeId(val)}
                            options={imageOptions}
                        />
                    </label>
                    <label className="space-y-1.5">
                        <span className="block text-xs font-medium text-[var(--canvas-muted)]">
                            {isFidelity ? "先验代表镜序号 / 段数上限" : "段数上限"}
                        </span>
                        <div className="flex gap-2">
                            {isFidelity ? (
                                <Select
                                    className="w-28 shrink-0"
                                    value={representativeShotIndex}
                                    disabled={submitting}
                                    onChange={(val) => setRepresentativeShotIndex(val)}
                                    options={Array.from({ length: Math.min(maxSegments, 8) }, (_, i) => ({
                                        value: i + 1,
                                        label: `第 ${i + 1} 镜`,
                                    }))}
                                />
                            ) : null}
                            <Select
                                className="min-w-0 flex-1"
                                value={maxSegments}
                                disabled={submitting}
                                onChange={(val) => setMaxSegments(val)}
                                options={[4, 6, 8, 10, 12].map(value => ({
                                    value, label: `最多 ${value} 段（覆盖 ≤${value * segmentSeconds}s）`,
                                }))}
                            />
                        </div>
                    </label>
                </div>

                {isFidelity ? (
                    <label className="block space-y-1">
                        <span className="block text-xs font-medium text-[var(--canvas-muted)]">共享视觉设定（跨镜锁死，防止每镜各自跑偏）</span>
                        <Input
                            disabled={submitting}
                            value={sharedVisualBible}
                            onChange={(e) => setSharedVisualBible(e.target.value)}
                            placeholder="例如：冷调日光青石院落，实拍电影质感，35mm 自然景深，不加字幕和特效"
                        />
                    </label>
                ) : null}

                <div className="space-y-2 rounded-xl border border-[var(--canvas-border)] px-3.5 py-2">
                    <div className="flex items-center justify-between gap-3">
                        <div className="min-w-0">
                            <span className="block text-xs text-[var(--canvas-text)]">AI 多模态导演级拆解（九宫格动作 + 逐句对白归属 + 运镜 + 形象档案）</span>
                            <span className="block text-[11px] text-[var(--canvas-muted)]">按 3×3 九宫格（1→9）逐格拆解每个角色的精准动作、明确每句台词是谁说的、起幅/运镜/落幅，并提取关键形象参考帧</span>
                        </div>
                        <Switch size="small" checked={analyzePlot} disabled={submitting} onChange={setAnalyzePlot} />
                    </div>
                    {analyzePlot ? (
                        <div className="flex items-center justify-between gap-3 border-t border-[var(--canvas-border)] pt-2">
                            <span className="shrink-0 text-[11px] text-[var(--canvas-muted)]">剧情理解模型</span>
                            <Select
                                size="small"
                                className="min-w-0 flex-1"
                                value={plotAnalysisModel || undefined}
                                disabled={submitting}
                                placeholder="未配置视觉/文本模型时将自动跳过"
                                onChange={(val) => setPlotAnalysisModel(val)}
                                options={textModelOptions.length
                                    ? textModelOptions
                                    : defaultPlotModel
                                        ? [{ value: defaultPlotModel, label: defaultPlotModel }]
                                        : []}
                            />
                        </div>
                    ) : null}
                    <div className="flex items-center justify-between gap-3 border-t border-[var(--canvas-border)] pt-2">
                        <span className="text-xs text-[var(--canvas-text)]">自动提取并对齐原台词（本地免费 Whisper）</span>
                        <Switch size="small" checked={includeTranscript} disabled={submitting} onChange={setIncludeTranscript} />
                    </div>
                    <div className="flex items-center justify-between gap-3 border-t border-[var(--canvas-border)] pt-2">
                        <span className="text-xs text-[var(--canvas-text)]">模型原生有声生成（关闭则静音出片便于叠原音轨）</span>
                        <Switch size="small" checked={generateAudio} disabled={submitting} onChange={setGenerateAudio} />
                    </div>
                </div>

                <label className="block space-y-1">
                    <span className="block text-xs font-medium text-[var(--canvas-muted)]">全局复刻 / 改写要求（可选）</span>
                    <Input.TextArea
                        rows={2}
                        disabled={submitting}
                        value={userInstruction}
                        onChange={(e) => setUserInstruction(e.target.value)}
                        placeholder={isFidelity
                            ? "例如：第1镜“接下来我就不客气了”由猫说出、第2镜由女侠说出；保留原布景与灯光，动作贴合原片"
                            : "例如：将主角替换为穿米色风衣的年轻女性，把场景改到明亮的咖啡馆"}
                    />
                </label>

                {submitting && submittingStage ? (
                    <Alert type="info" showIcon message={submittingStage} />
                ) : null}

                {submitError ? (
                    <Alert type="error" showIcon message="拆段复刻失败" description={submitError} />
                ) : null}

                <div className="flex items-center justify-end gap-2 pt-1">
                    <Button disabled={submitting} onClick={onClose}>取消</Button>
                    <Button
                        loading={submitting}
                        disabled={Boolean(durationExceededError)}
                        onClick={() => void triggerSubmit(false, false)}
                    >
                        {isFidelity ? "仅拆段并创建保真节点" : "拆段并创建复刻节点（先改台词）"}
                    </Button>
                    {isFidelity ? (
                        <Button
                            type="primary"
                            icon={<Sparkles className="size-3.5" />}
                            loading={submitting}
                            disabled={Boolean(durationExceededError || selectedModelError)}
                            onClick={() => void triggerSubmit(true, true)}
                        >
                            生成代表镜（第 {representativeShotIndex} 镜）
                        </Button>
                    ) : (
                        <Button
                            type="primary"
                            icon={<Sparkles className="size-3.5" />}
                            loading={submitting}
                            disabled={Boolean(durationExceededError || selectedModelError)}
                            onClick={() => void triggerSubmit(true, false)}
                        >
                            拆段并立即排队生成
                        </Button>
                    )}
                </div>
            </div>
        </AppModal>
    );
}
