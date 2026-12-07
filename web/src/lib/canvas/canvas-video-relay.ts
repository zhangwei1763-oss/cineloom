import { nanoid } from "nanoid";

import { imageMetadata } from "@/lib/canvas/canvas-generation-task-sync";
import { fitNodeSize, VIDEO_NODE_MAX_SIZE } from "@/lib/canvas/canvas-node-size";
import { mediaResultMetadata } from "@/lib/canvas/canvas-node-semantics";
import { inferSplitReplicateRatio } from "@/lib/canvas/canvas-video-split-replicate";
import { resourceFileUrl, resourceStorageKey, type ExtractedVideoFrameItem } from "@/services/api/resources";
import {
    CanvasNodeType,
    type CanvasConnection,
    type CanvasNodeData,
    type CanvasVideoFidelityMeta,
} from "@/types/canvas";

export type VideoRelayOptions = {
    model: string;
    ratio: string;
    seconds: number;
    generateAudio: boolean;
    /** 留空默认自动抽真实尾帧；若末尾黑场/拖影，可手动指定向前偏移后的清晰帧时间点。 */
    tailFrameTimeMs?: number;
    sharedVisualBible: string;
    happenedBefore: string;
    startPoseAndDirection: string;
    actionGoal: string;
    endState: string;
    dialogue?: string;
    helperImageNodeId?: string;
    autoGenerate: boolean;
};

export type VideoRelayGraphResult = {
    tailFrameNode: CanvasNodeData;
    nextVideoNode: CanvasNodeData;
    nodes: CanvasNodeData[];
    connections: CanvasConnection[];
};

export function buildVideoRelayPrompt(input: {
    sharedVisualBible?: string;
    happenedBefore: string;
    startPoseAndDirection: string;
    actionGoal: string;
    endState: string;
    dialogue?: string;
    hasHelperImage: boolean;
    generateAudio: boolean;
}): string {
    const parts: string[] = [];
    parts.push("【附件角色 · 真尾帧接力】@图片1 为上一段成片真实抽取的最后一帧清晰画面，直接从该画面的姿势、位置、光线与构图无缝往下演，禁止重演上一段动作或跳切。");
    if (input.hasHelperImage) {
        parts.push("@图片2 仅作角色/环境一致性辅助参考，不得覆盖 @图片1 的开场姿势与空间构图。");
    }
    const bible = (input.sharedVisualBible || "").trim();
    if (bible) {
        parts.push(`【共享视觉设定】${bible}`);
    }
    const happened = (input.happenedBefore || "").trim();
    if (happened) {
        parts.push(`【已发生什么】${happened}`);
    }
    const startPose = (input.startPoseAndDirection || "").trim();
    if (startPose) {
        parts.push(`【起始姿势与方向】${startPose}`);
    }
    const goal = (input.actionGoal || "").trim();
    if (goal) {
        parts.push(`【本段只完成什么】${goal}`);
    }
    const endState = (input.endState || "").trim();
    if (endState) {
        parts.push(`【本段停在哪】${endState}`);
    }
    const dialogue = (input.dialogue || "").trim();
    if (dialogue) {
        parts.push(`【对白】“${dialogue}”，口型、停顿与情绪自然连贯。`);
    }
    if (input.generateAudio) {
        parts.push("【声音】延续上一段的环境声底，同步生成清晰自然的人声对白与动作音效。");
    } else {
        parts.push("【声音】仅生成纯画面，不生成配音或音效（静音出片）。");
    }
    return parts.join("\n");
}

export function buildVideoRelayGraph(input: {
    predecessorNode: CanvasNodeData;
    predecessorResourceId: string;
    extractedTailFrame: ExtractedVideoFrameItem;
    options: VideoRelayOptions;
    hasHelperImage: boolean;
}): VideoRelayGraphResult {
    const { predecessorNode, predecessorResourceId, extractedTailFrame, options, hasHelperImage } = input;
    const baseWidth = predecessorNode.metadata?.naturalWidth || predecessorNode.width || 720;
    const baseHeight = predecessorNode.metadata?.naturalHeight || predecessorNode.height || 1280;
    const frameSize = fitNodeSize(baseWidth, baseHeight, VIDEO_NODE_MAX_SIZE.width * 0.72, VIDEO_NODE_MAX_SIZE.height * 0.72);
    const videoSize = fitNodeSize(baseWidth, baseHeight, VIDEO_NODE_MAX_SIZE.width, VIDEO_NODE_MAX_SIZE.height);

    const frameRes = extractedTailFrame.resource;
    const tailFrameId = nanoid();
    const nextVideoId = nanoid();
    const colGap = 100;
    const frameX = predecessorNode.position.x + predecessorNode.width + colGap;
    const videoX = frameX + frameSize.width + colGap;
    const y = predecessorNode.position.y;

    const prevMeta = predecessorNode.metadata?.videoFidelityMeta;
    const nextShotIndex = (prevMeta?.shotIndex || 1) + 1;
    const batchId = prevMeta?.batchId || `relay-${nanoid(8)}`;
    const tailSec = (extractedTailFrame.timeMs / 1000).toFixed(2);
    const upstreamDurationMs = predecessorNode.metadata?.durationMs || 0;
    const upstreamTrimOutMs = upstreamDurationMs > 0 && extractedTailFrame.timeMs < upstreamDurationMs - 80
        ? extractedTailFrame.timeMs
        : undefined;

    const tailFrameNode: CanvasNodeData = {
        id: tailFrameId,
        type: CanvasNodeType.Image,
        title: `${(predecessorNode.title || "上段视频").slice(0, 14)} · 接力尾帧 (${tailSec}s)`,
        position: { x: frameX, y },
        width: frameSize.width,
        height: frameSize.height,
        metadata: mediaResultMetadata("derived", {
            ...imageMetadata({
                url: frameRes.publicUrl || resourceFileUrl(frameRes.id),
                storageKey: resourceStorageKey(frameRes.id),
                bytes: frameRes.size || 0,
                mimeType: frameRes.mimeType || "image/png",
                width: frameRes.width || baseWidth,
                height: frameRes.height || baseHeight,
            }),
            status: "success",
            prompt: upstreamTrimOutMs
                ? `真实接力尾帧（${tailSec}s，已记录上段出点裁切至 ${tailSec}s 以避免黑场/畸变）`
                : `真实接力尾帧（${tailSec}s）`,
            videoFrameSourceNodeId: predecessorNode.id,
            videoFrameTimeMs: extractedTailFrame.timeMs,
            generatedFromNodeId: predecessorNode.id,
        }),
    };

    const prompt = buildVideoRelayPrompt({
        sharedVisualBible: options.sharedVisualBible,
        happenedBefore: options.happenedBefore,
        startPoseAndDirection: options.startPoseAndDirection,
        actionGoal: options.actionGoal,
        endState: options.endState,
        dialogue: options.dialogue,
        hasHelperImage,
        generateAudio: options.generateAudio,
    });

    const sentImageNodeIds = [tailFrameId];
    const connections: CanvasConnection[] = [
        { id: nanoid(), fromNodeId: predecessorNode.id, toNodeId: tailFrameId },
        { id: nanoid(), fromNodeId: tailFrameId, toNodeId: nextVideoId },
    ];
    if (hasHelperImage && options.helperImageNodeId) {
        sentImageNodeIds.push(options.helperImageNodeId);
        connections.push({ id: nanoid(), fromNodeId: options.helperImageNodeId, toNodeId: nextVideoId });
    }

    const clampedSec = Math.max(4, Math.min(10, Math.round(options.seconds || 5)));
    const ratio = options.ratio || inferSplitReplicateRatio(baseWidth, baseHeight);
    const fidelityMeta: CanvasVideoFidelityMeta = {
        workflowMode: "relay",
        batchId,
        shotIndex: nextShotIndex,
        sourceVideoNodeId: prevMeta?.sourceVideoNodeId || predecessorNode.id,
        boundaryKind: "duration_split",
        referenceMode: hasHelperImage ? "start_and_references" : "start_frame",
        lockedItems: ["上段真实尾帧姿势与构图", "原片布景、光线与画风"],
        replacedItems: [],
        sentImageNodeIds,
        sharedVisualBible: options.sharedVisualBible.trim() || undefined,
        reviewState: "pending",
        predecessorNodeId: predecessorNode.id,
        predecessorResourceId,
        relayTailFrameNodeId: tailFrameId,
        relayTailFrameResourceId: frameRes.id,
        relayTailFrameTimeMs: extractedTailFrame.timeMs,
        upstreamTrimOutMs,
        relaySummary: {
            happenedBefore: options.happenedBefore.trim() || undefined,
            startPoseAndDirection: options.startPoseAndDirection.trim() || undefined,
            actionGoal: options.actionGoal.trim() || undefined,
            endState: options.endState.trim() || undefined,
        },
    };

    const nextVideoNode: CanvasNodeData = {
        id: nextVideoId,
        type: CanvasNodeType.Video,
        title: `续拍第 ${nextShotIndex} 段（尾帧接力）`,
        position: { x: videoX, y },
        width: videoSize.width,
        height: videoSize.height,
        metadata: {
            status: "idle",
            prompt,
            composerContent: prompt,
            model: options.model,
            size: ratio,
            seconds: String(clampedSec),
            generateAudio: options.generateAudio ? "true" : "false",
            watermark: "false",
            draft: "false",
            generationMode: "video",
            generatedFromNodeId: predecessorNode.id,
            videoStartFrameNodeId: tailFrameId,
            videoEditOperation: "image_to_video",
            videoReferenceOrder: sentImageNodeIds,
            videoFidelityMeta: fidelityMeta,
        },
    };

    return {
        tailFrameNode,
        nextVideoNode,
        nodes: [tailFrameNode, nextVideoNode],
        connections,
    };
}

/**
 * When an upstream shot is redone, mark downstream continuous relay shots as `needs_review`
 * without deleting their finished media, without touching hard-cut (`scene_cut`) shots,
 * and without auto-recharging/re-running them.
 */
export function markDownstreamRelayNeedsReview(
    nodes: CanvasNodeData[],
    upstreamNodeId: string,
): { nodes: CanvasNodeData[]; affectedNodeIds: string[] } {
    const affected = new Set<string>();
    const queue = [upstreamNodeId];
    while (queue.length > 0) {
        const current = queue.shift()!;
        for (const node of nodes) {
            if (affected.has(node.id) || node.type !== CanvasNodeType.Video) continue;
            const meta = node.metadata?.videoFidelityMeta;
            if (!meta) continue;
            if (meta.boundaryKind === "scene_cut") continue;
            if (meta.predecessorNodeId === current) {
                affected.add(node.id);
                queue.push(node.id);
            }
        }
    }
    if (affected.size === 0) {
        return { nodes, affectedNodeIds: [] };
    }
    const nextNodes = nodes.map((node) => {
        if (!affected.has(node.id)) return node;
        const prev = node.metadata?.videoFidelityMeta;
        if (!prev) return node;
        return {
            ...node,
            metadata: {
                ...node.metadata,
                videoFidelityMeta: {
                    ...prev,
                    reviewState: "needs_review" as const,
                },
            },
        };
    });
    return { nodes: nextNodes, affectedNodeIds: Array.from(affected) };
}
