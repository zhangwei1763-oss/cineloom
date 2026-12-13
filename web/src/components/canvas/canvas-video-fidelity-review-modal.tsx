import { Button, Tag } from "antd";
import { CheckCircle2, PlaySquare, RefreshCw, ShieldCheck } from "lucide-react";

import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import type { CanvasNodeData } from "@/types/canvas";

type CanvasVideoFidelityReviewModalProps = {
    node: CanvasNodeData;
    allNodes: CanvasNodeData[];
    open: boolean;
    onClose: () => void;
    onRedoShot: (node: CanvasNodeData) => void;
    onApproveAndContinue: (node: CanvasNodeData) => void;
    onContinueRelay: (node: CanvasNodeData) => void;
};

const REFERENCE_MODE_LABEL: Record<string, string> = {
    start_frame: "保真开场（单起始帧·软参考）",
    start_and_references: "保真开场 + 辅助参考图",
    reference_only: "仅参考图（无首帧约束）",
    video_motion_ref: "原片动作参考（不启用首帧）",
};

const REVIEW_STATE_BADGE: Record<string, { color: string; label: string }> = {
    pending: { color: "default", label: "待验收" },
    approved: { color: "green", label: "已通过" },
    needs_review: { color: "orange", label: "上段已重做·需要复核" },
};

export function CanvasVideoFidelityReviewModal({
    node,
    allNodes,
    open,
    onClose,
    onRedoShot,
    onApproveAndContinue,
    onContinueRelay,
}: CanvasVideoFidelityReviewModalProps) {
    const meta = node.metadata?.videoFidelityMeta;
    const sourceSegment = meta?.sourceSegmentNodeId
        ? allNodes.find((item) => item.id === meta.sourceSegmentNodeId)
        : meta?.predecessorNodeId
            ? allNodes.find((item) => item.id === meta.predecessorNodeId)
            : undefined;
    const sentImages = (meta?.sentImageNodeIds || [])
        .map((id) => allNodes.find((item) => item.id === id))
        .filter((item): item is CanvasNodeData => Boolean(item));
    const reviewInfo = REVIEW_STATE_BADGE[meta?.reviewState || "pending"] || REVIEW_STATE_BADGE.pending;
    const hasResultVideo = Boolean(node.metadata?.content);

    return (
        <AppModal
            open={open}
            centered
            width={780}
            title={(
                <div className="flex items-center gap-2">
                    <ShieldCheck className="size-4 text-[var(--canvas-accent)]" />
                    <span>镜头保真验收：{node.title || "复刻镜头"}</span>
                    <Tag color={reviewInfo.color} className="m-0">{reviewInfo.label}</Tag>
                    {meta?.representative ? <Tag color="gold" className="m-0">代表镜</Tag> : null}
                </div>
            )}
            onCancel={onClose}
            footer={null}
        >
            <div className="space-y-4 py-1 text-sm">
                <div className="grid grid-cols-2 gap-3">
                    <div className="rounded-xl border border-[var(--canvas-border)] bg-[var(--canvas-surface-subtle)] p-2.5">
                        <div className="mb-1.5 flex items-center justify-between text-xs text-[var(--canvas-muted)]">
                            <span>{meta?.workflowMode === "relay" ? "上段成片（接力前驱）" : "原片子段"}</span>
                            {meta?.sourceRangeMs ? (
                                <span>
                                    {(meta.sourceRangeMs.startMs / 1000).toFixed(1)}s–{(meta.sourceRangeMs.endMs / 1000).toFixed(1)}s
                                </span>
                            ) : null}
                        </div>
                        {sourceSegment?.metadata?.content ? (
                            <video
                                src={sourceSegment.metadata.content}
                                controls
                                playsInline
                                className="h-56 w-full rounded-lg bg-black object-contain"
                            />
                        ) : (
                            <div className="flex h-56 items-center justify-center rounded-lg border border-dashed border-[var(--canvas-border)] text-xs text-[var(--canvas-muted)]">
                                暂无原片对照视频
                            </div>
                        )}
                    </div>
                    <div className="rounded-xl border border-[var(--canvas-border)] bg-[var(--canvas-surface-subtle)] p-2.5">
                        <div className="mb-1.5 flex items-center justify-between text-xs text-[var(--canvas-muted)]">
                            <span>本镜生成结果</span>
                            <span>
                                {node.metadata?.durationMs
                                    ? `实测 ${(node.metadata.durationMs / 1000).toFixed(1)}s`
                                    : `目标 ${node.metadata?.seconds || "5"}s`}
                            </span>
                        </div>
                        {hasResultVideo ? (
                            <video
                                src={node.metadata?.content}
                                controls
                                playsInline
                                className="h-56 w-full rounded-lg bg-black object-contain"
                            />
                        ) : (
                            <div className="flex h-56 items-center justify-center rounded-lg border border-dashed border-[var(--canvas-border)] text-xs text-[var(--canvas-muted)]">
                                本镜尚未生成完成（可点击下方按钮发起生成）
                            </div>
                        )}
                    </div>
                </div>

                <div className="space-y-2 rounded-xl border border-[var(--canvas-border)] bg-[var(--canvas-surface-subtle)]/50 p-3 text-xs">
                    <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium text-[var(--canvas-muted)]">参考模式：</span>
                        <Tag color="geekblue" className="m-0">
                            {REFERENCE_MODE_LABEL[meta?.referenceMode || "start_frame"] || meta?.referenceMode}
                        </Tag>
                        {meta?.boundaryKind ? (
                            <Tag className="m-0">
                                {meta.boundaryKind === "scene_cut" ? "硬切机位" : meta.boundaryKind === "duration_split" ? "连续拆段" : "开场第一镜"}
                            </Tag>
                        ) : null}
                        {meta?.upstreamTrimOutMs ? (
                            <Tag color="purple" className="m-0">
                                上段出点裁至 {(meta.upstreamTrimOutMs / 1000).toFixed(2)}s
                            </Tag>
                        ) : null}
                    </div>
                    <div className="flex flex-wrap items-center gap-1.5">
                        <span className="font-medium text-[var(--canvas-muted)]">锁了什么：</span>
                        {(meta?.lockedItems || []).length > 0 ? (
                            (meta?.lockedItems || []).map((item) => (
                                <Tag key={item} color="blue" className="m-0">{item}</Tag>
                            ))
                        ) : (
                            <span className="text-[var(--canvas-muted)]">未指定</span>
                        )}
                    </div>
                    <div className="flex flex-wrap items-center gap-1.5">
                        <span className="font-medium text-[var(--canvas-muted)]">换了什么：</span>
                        {(meta?.replacedItems || []).length > 0 ? (
                            (meta?.replacedItems || []).map((item) => (
                                <Tag key={item} color="orange" className="m-0">{item}</Tag>
                            ))
                        ) : (
                            <span className="text-[var(--canvas-muted)]">无（纯保真还原）</span>
                        )}
                    </div>
                    <div className="space-y-1.5">
                        <span className="block font-medium text-[var(--canvas-muted)]">实际送给视频模型的参考图：</span>
                        {sentImages.length > 0 ? (
                            <div className="flex flex-wrap gap-2">
                                {sentImages.map((img, idx) => (
                                    <div key={img.id} className="flex items-center gap-2 rounded-lg border border-[var(--canvas-border)] bg-[var(--canvas-surface)] p-1.5">
                                        {img.metadata?.content ? (
                                            <img src={img.metadata.content} alt={img.title || `图 ${idx + 1}`} className="h-10 w-10 rounded object-cover" />
                                        ) : null}
                                        <div className="text-[11px]">
                                            <div className="font-medium text-[var(--canvas-text)]">
                                                @图片{idx + 1} · {idx === 0 && (meta?.referenceMode === "start_frame" || meta?.referenceMode === "start_and_references") ? "起始开场帧" : "辅助参考"}
                                            </div>
                                            <div className="max-w-[160px] truncate text-[var(--canvas-muted)]">{img.title || img.id}</div>
                                        </div>
                                    </div>
                                ))}
                            </div>
                        ) : (
                            <span className="text-[var(--canvas-muted)]">未附带图片（仅使用视频/文本输入）</span>
                        )}
                    </div>
                </div>

                <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                    <Button onClick={onClose}>关闭</Button>
                    <div className="flex flex-wrap items-center gap-2">
                        <Button
                            icon={<RefreshCw className="size-3.5" />}
                            onClick={() => onRedoShot(node)}
                        >
                            {hasResultVideo ? "只重做这镜" : "生成代表镜 / 本镜"}
                        </Button>
                        {hasResultVideo ? (
                            <Button
                                icon={<PlaySquare className="size-3.5" />}
                                onClick={() => onContinueRelay(node)}
                            >
                                从此段继续拍（尾帧接力）
                            </Button>
                        ) : null}
                        <Button
                            type="primary"
                            icon={<CheckCircle2 className="size-3.5" />}
                            disabled={!hasResultVideo}
                            onClick={() => onApproveAndContinue(node)}
                        >
                            通过并继续
                        </Button>
                    </div>
                </div>
            </div>
        </AppModal>
    );
}
