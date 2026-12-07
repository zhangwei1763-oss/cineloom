import { describe, expect, test } from "bun:test";

import {
    buildVideoRelayGraph,
    buildVideoRelayPrompt,
    markDownstreamRelayNeedsReview,
} from "@/lib/canvas/canvas-video-relay";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

describe("canvas video true tail-frame relay helpers", () => {
    test("builds structured relay prompt with four continuity sections", () => {
        const prompt = buildVideoRelayPrompt({
            sharedVisualBible: "冷调日光青石院落，实拍电影质感",
            happenedBefore: "女侠已展开牛皮纸包",
            startPoseAndDirection: "银虎斑猫低头看纸包，面向右侧",
            actionGoal: "猫小心迈出一步轻嗅小鱼干",
            endState: "猫抬头望向镜头，停在平稳中景",
            dialogue: "",
            hasHelperImage: false,
            generateAudio: false,
        });
        expect(prompt).toContain("【附件角色 · 真尾帧接力】@图片1");
        expect(prompt).toContain("【共享视觉设定】冷调日光青石院落");
        expect(prompt).toContain("【已发生什么】女侠已展开牛皮纸包");
        expect(prompt).toContain("【起始姿势与方向】银虎斑猫低头看纸包");
        expect(prompt).toContain("【本段只完成什么】猫小心迈出一步轻嗅小鱼干");
        expect(prompt).toContain("【本段停在哪】猫抬头望向镜头");
        expect(prompt).toContain("静音出片");
    });

    test("builds relay graph recording predecessor version, tail frame resource, and upstream trim point", () => {
        const pred: CanvasNodeData = {
            id: "vid-1",
            type: CanvasNodeType.Video,
            title: "第 1 段成片",
            position: { x: 100, y: 100 },
            width: 320,
            height: 480,
            metadata: {
                storageKey: "resource:res-v1",
                content: "/api/resources/res-v1/file",
                naturalWidth: 720,
                naturalHeight: 1280,
                durationMs: 5000,
                videoFidelityMeta: { workflowMode: "fidelity", batchId: "b-1", shotIndex: 1 },
            },
        };
        const graph = buildVideoRelayGraph({
            predecessorNode: pred,
            predecessorResourceId: "res-v1",
            extractedTailFrame: {
                timeMs: 4600,
                resource: {
                    id: "res-tail-1",
                    userId: "u1",
                    kind: "image",
                    status: "ready",
                    provider: "local",
                    endpoint: "",
                    bucket: "",
                    objectKey: "",
                    publicUrl: "/api/resources/res-tail-1/file",
                    mimeType: "image/png",
                    size: 40960,
                    width: 720,
                    height: 1280,
                    createdAt: "2026-12-04T00:00:00Z",
                    updatedAt: "2026-12-04T00:00:00Z",
                },
            },
            options: {
                model: "muse-video",
                ratio: "9:16",
                seconds: 5,
                generateAudio: true,
                tailFrameTimeMs: 4600,
                sharedVisualBible: "青石院落冷调光",
                happenedBefore: "上段展开纸包",
                startPoseAndDirection: "猫低头",
                actionGoal: "猫轻嗅小鱼干",
                endState: "停在中景",
                autoGenerate: false,
            },
            hasHelperImage: false,
        });

        expect(graph.nextVideoNode.metadata?.videoStartFrameNodeId).toBe(graph.tailFrameNode.id);
        expect(graph.nextVideoNode.metadata?.videoEditOperation).toBe("image_to_video");
        const meta = graph.nextVideoNode.metadata?.videoFidelityMeta;
        expect(meta?.workflowMode).toBe("relay");
        expect(meta?.predecessorNodeId).toBe("vid-1");
        expect(meta?.predecessorResourceId).toBe("res-v1");
        expect(meta?.relayTailFrameResourceId).toBe("res-tail-1");
        expect(meta?.relayTailFrameTimeMs).toBe(4600);
        expect(meta?.upstreamTrimOutMs).toBe(4600);
    });

    test("marks downstream continuous relay nodes needs_review on redo without affecting hard cuts or deleting outputs", () => {
        const nodes: CanvasNodeData[] = [
            {
                id: "v1",
                type: CanvasNodeType.Video,
                title: "镜 1",
                position: { x: 0, y: 0 },
                width: 300,
                height: 200,
                metadata: { content: "/v1.mp4", videoFidelityMeta: { workflowMode: "fidelity", boundaryKind: "start", reviewState: "approved" } },
            },
            {
                id: "v2-relay",
                type: CanvasNodeType.Video,
                title: "镜 2 接力",
                position: { x: 400, y: 0 },
                width: 300,
                height: 200,
                metadata: {
                    content: "/v2.mp4",
                    videoFidelityMeta: {
                        workflowMode: "relay",
                        boundaryKind: "duration_split",
                        predecessorNodeId: "v1",
                        reviewState: "approved",
                    },
                },
            },
            {
                id: "v3-relay",
                type: CanvasNodeType.Video,
                title: "镜 3 接力",
                position: { x: 800, y: 0 },
                width: 300,
                height: 200,
                metadata: {
                    content: "/v3.mp4",
                    videoFidelityMeta: {
                        workflowMode: "relay",
                        boundaryKind: "duration_split",
                        predecessorNodeId: "v2-relay",
                        reviewState: "approved",
                    },
                },
            },
            {
                id: "v4-hardcut",
                type: CanvasNodeType.Video,
                title: "镜 4 硬切",
                position: { x: 1200, y: 0 },
                width: 300,
                height: 200,
                metadata: {
                    content: "/v4.mp4",
                    videoFidelityMeta: {
                        workflowMode: "fidelity",
                        boundaryKind: "scene_cut",
                        predecessorNodeId: "v1",
                        reviewState: "approved",
                    },
                },
            },
        ];

        const { nodes: nextNodes, affectedNodeIds } = markDownstreamRelayNeedsReview(nodes, "v1");
        expect(affectedNodeIds).toEqual(["v2-relay", "v3-relay"]);
        // Outputs are preserved, only continuous relay nodes marked needs_review.
        expect(nextNodes[1].metadata?.content).toBe("/v2.mp4");
        expect(nextNodes[1].metadata?.videoFidelityMeta?.reviewState).toBe("needs_review");
        expect(nextNodes[2].metadata?.videoFidelityMeta?.reviewState).toBe("needs_review");
        // Hard-cut shot is untouched.
        expect(nextNodes[3].metadata?.videoFidelityMeta?.reviewState).toBe("approved");
    });
});
