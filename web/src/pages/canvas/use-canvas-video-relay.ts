import { useCallback, useEffect, useRef, useState, type Dispatch, type SetStateAction } from "react";
import type { MessageInstance } from "antd/es/message/interface";
import { nanoid } from "nanoid";

import {
    buildVideoRelayGraph,
    markDownstreamRelayNeedsReview,
    type VideoRelayOptions,
} from "@/lib/canvas/canvas-video-relay";
import { generationErrorMessage } from "@/lib/generation-error";
import { extractResourceVideoFrames, ownedResourceIdFromMediaRef } from "@/services/api/resources";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/types/canvas";
import type { createCanvasMediaOperation } from "./canvas-media-operation";
import type { CanvasPageUiStoreHook } from "@/stores/canvas/use-canvas-page-ui-store";

export type UseCanvasVideoRelayOptions = {
    pageUi: CanvasPageUiStoreHook;
    projectId: string;
    nodesRef: { current: CanvasNodeData[] };
    connectionsRef: { current: CanvasConnection[] };
    selectedNodeIdsRef: { current: Set<string> };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setConnections: Dispatch<SetStateAction<CanvasConnection[]>>;
    beginMediaOperation: () => ReturnType<typeof createCanvasMediaOperation>;
    persistMediaNodes: (nodes: CanvasNodeData[], connections: CanvasConnection[], options?: { signal?: AbortSignal }) => Promise<unknown>;
    message: MessageInstance;
};

export function useCanvasVideoRelay({
    pageUi,
    projectId,
    nodesRef,
    connectionsRef,
    selectedNodeIdsRef,
    setNodes,
    setConnections,
    beginMediaOperation,
    persistMediaNodes,
    message,
}: UseCanvasVideoRelayOptions) {
    const [videoRelayNodeId, setVideoRelayNodeId] = useState<string | null>(null);
    const [videoRelayRunning, setVideoRelayRunning] = useState(false);
    const videoRelayRunningRef = useRef(false);
    const [fidelityReviewNodeId, setFidelityReviewNodeId] = useState<string | null>(null);

    const clearDeletedRelayNodes = useCallback((removedIds: Set<string>) => {
        const clear = (current: string | null) => (current && removedIds.has(current) ? null : current);
        setVideoRelayNodeId(clear);
        setFidelityReviewNodeId(clear);
    }, []);

    useEffect(() => {
        setVideoRelayNodeId(null);
        setVideoRelayRunning(false);
        videoRelayRunningRef.current = false;
        setFidelityReviewNodeId(null);
    }, [projectId]);

    const openVideoRelayDialog = useCallback((node: CanvasNodeData) => {
        if (!node.metadata?.content && !node.metadata?.storageKey) {
            message.warning("请先等待该段视频生成完成并落盘，再从此段继续拍");
            return;
        }
        setVideoRelayNodeId(node.id);
    }, [message]);

    const openFidelityReviewDialog = useCallback((node: CanvasNodeData) => {
        setFidelityReviewNodeId(node.id);
    }, []);

    const submitVideoRelay = useCallback(async (
        node: CanvasNodeData,
        options: VideoRelayOptions,
    ): Promise<CanvasNodeData | null> => {
        if (videoRelayRunningRef.current) return null;
        const resourceId = ownedResourceIdFromMediaRef(node.metadata?.storageKey, node.metadata?.content);
        if (!resourceId) {
            const msg = "请先等待上一段视频保存到本地资源库，再抽取真实尾帧接力";
            message.error(msg);
            throw new Error(msg);
        }
        const operation = beginMediaOperation();
        if (!operation.isCurrent()) return null;
        videoRelayRunningRef.current = true;
        setVideoRelayRunning(true);
        try {
            const frameReq = typeof options.tailFrameTimeMs === "number" && options.tailFrameTimeMs >= 0
                ? { timesMs: [Math.round(options.tailFrameTimeMs)] }
                : { preset: "last" as const };
            const response = await operation.wait(extractResourceVideoFrames(
                resourceId,
                frameReq,
                { idempotencyKey: nanoid(), signal: operation.signal },
            ));
            const latestSource = nodesRef.current.find((item) => item.id === node.id);
            const latestResourceId = latestSource
                ? ownedResourceIdFromMediaRef(latestSource.metadata?.storageKey, latestSource.metadata?.content)
                : "";
            if (!latestSource || latestResourceId !== resourceId) {
                setVideoRelayNodeId(null);
                message.info("上一段视频节点已被删除或替换，已取消写入续拍节点");
                return null;
            }
            const extractedTailFrame = response.frames?.[0];
            if (!extractedTailFrame?.resource?.id) {
                const msg = "未能从上一段视频抽取出可用尾帧画面，请尝试向前微调帧时间点";
                message.error(msg);
                throw new Error(msg);
            }
            const hasHelperImage = Boolean(
                options.helperImageNodeId
                && nodesRef.current.some((item) => item.id === options.helperImageNodeId && item.type === CanvasNodeType.Image),
            );
            const graph = buildVideoRelayGraph({
                predecessorNode: latestSource,
                predecessorResourceId: resourceId,
                extractedTailFrame,
                options,
                hasHelperImage,
            });
            const nextNodes = [...nodesRef.current, ...graph.nodes];
            const nextConnections = [...connectionsRef.current, ...graph.connections];
            nodesRef.current = nextNodes;
            connectionsRef.current = nextConnections;
            setNodes(nextNodes);
            setConnections(nextConnections);
            const selection = new Set([graph.nextVideoNode.id]);
            selectedNodeIdsRef.current = selection;
            pageUi.getState().setSelectedNodeIds(selection);
            pageUi.getState().setSelectedConnectionId(null);
            pageUi.getState().setDialogNodeId(null);
            setVideoRelayNodeId(null);
            await operation.wait(persistMediaNodes(graph.nodes, graph.connections, { signal: operation.signal }));
            message.success("已抽取真实尾帧并创建下一段续拍节点");
            return graph.nextVideoNode;
        } catch (error) {
            if (!operation.isCurrent()) return null;
            const msg = generationErrorMessage(error);
            message.error(msg);
            throw new Error(msg);
        } finally {
            if (operation.isCurrent()) {
                videoRelayRunningRef.current = false;
                setVideoRelayRunning(false);
            }
        }
    }, [beginMediaOperation, connectionsRef, message, nodesRef, pageUi, persistMediaNodes, selectedNodeIdsRef, setConnections, setNodes]);

    const approveFidelityShot = useCallback((node: CanvasNodeData): CanvasNodeData | null => {
        const meta = node.metadata?.videoFidelityMeta;
        const nextNodes = nodesRef.current.map((item) => {
            if (item.id !== node.id) return item;
            return {
                ...item,
                metadata: {
                    ...item.metadata,
                    videoFidelityMeta: {
                        ...(item.metadata?.videoFidelityMeta || { workflowMode: "fidelity" as const }),
                        reviewState: "approved" as const,
                    },
                },
            };
        });
        nodesRef.current = nextNodes;
        setNodes(nextNodes);
        if (!meta?.batchId) return null;
        // Find next pending hard-cut shot in the same fidelity batch (continuous splits wait for true tail-frame relay).
        const candidates = nextNodes
            .filter((item) => item.id !== node.id && item.type === CanvasNodeType.Video)
            .filter((item) => {
                const m = item.metadata?.videoFidelityMeta;
                return Boolean(m)
                    && m?.batchId === meta.batchId
                    && !item.metadata?.content
                    && item.metadata?.status !== "loading"
                    && m?.boundaryKind !== "duration_split";
            })
            .sort((a, b) => (a.metadata?.videoFidelityMeta?.shotIndex || 999) - (b.metadata?.videoFidelityMeta?.shotIndex || 999));
        return candidates[0] || null;
    }, [nodesRef, setNodes]);

    const markDownstreamRelayOnRedo = useCallback((node: CanvasNodeData): string[] => {
        const { nodes: updatedNodes, affectedNodeIds } = markDownstreamRelayNeedsReview(nodesRef.current, node.id);
        if (affectedNodeIds.length > 0) {
            nodesRef.current = updatedNodes;
            setNodes(updatedNodes);
            message.info(`已保留已有成品，并将下游 ${affectedNodeIds.length} 个连续接力镜头标为「需要复核」（不会自动扣费重跑）`);
        }
        return affectedNodeIds;
    }, [message, nodesRef, setNodes]);

    return {
        clearDeletedRelayNodes,
        videoRelayNodeId,
        setVideoRelayNodeId,
        videoRelayRunning,
        openVideoRelayDialog,
        submitVideoRelay,
        fidelityReviewNodeId,
        setFidelityReviewNodeId,
        openFidelityReviewDialog,
        approveFidelityShot,
        markDownstreamRelayOnRedo,
    };
}
