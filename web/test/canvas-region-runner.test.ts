import { describe, expect, test } from "bun:test";

import { collectRunnableNodesPlan, collectRunnableRegionPlan } from "@/lib/canvas/canvas-region-runner";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/types/canvas";

function makeNode(id: string, type: CanvasNodeType, x: number, extra: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return {
        id,
        type,
        title: id,
        position: { x, y: 100 },
        width: 300,
        height: 220,
        parentId: "region-1",
        metadata: {},
        ...extra,
    };
}

describe("collectRunnableRegionPlan", () => {
    test("orders connected generator nodes into topological waves and skips uploaded inputs", () => {
        const nodes: CanvasNodeData[] = [
            makeNode("region-1", CanvasNodeType.Frame, 0, { parentId: undefined }),
            makeNode("ref-upload", CanvasNodeType.Image, 100, { metadata: { nodeRole: "result", resultOrigin: "upload", content: "https://example.com/a.png" } }),
            makeNode("shot-img", CanvasNodeType.Image, 450, { metadata: { prompt: "赛博雨夜主角特写" } }),
            makeNode("shot-vid", CanvasNodeType.Video, 800, { metadata: { prompt: "镜头缓缓推进" } }),
            makeNode("bgm", CanvasNodeType.Audio, 450, { metadata: { prompt: "紧张弦乐" } }),
        ];
        const connections: CanvasConnection[] = [
            { id: "c1", fromNodeId: "ref-upload", toNodeId: "shot-img" },
            { id: "c2", fromNodeId: "shot-img", toNodeId: "shot-vid" },
        ];

        const plan = collectRunnableRegionPlan("region-1", nodes, connections);
        expect(plan.totalCount).toBe(3);
        expect(plan.waves).toEqual([["shot-img", "bgm"], ["shot-vid"]]);
        expect(plan.runnableNodeIds).toEqual(["shot-img", "bgm", "shot-vid"]);
    });

    test("breaks cycles deterministically without infinite loops", () => {
        const nodes: CanvasNodeData[] = [
            makeNode("a", CanvasNodeType.Image, 100, { metadata: { prompt: "A" } }),
            makeNode("b", CanvasNodeType.Image, 400, { metadata: { prompt: "B" } }),
        ];
        const connections: CanvasConnection[] = [
            { id: "c1", fromNodeId: "a", toNodeId: "b" },
            { id: "c2", fromNodeId: "b", toNodeId: "a" },
        ];
        const plan = collectRunnableRegionPlan("region-1", nodes, connections);
        expect(plan.runnableNodeIds).toEqual(["a", "b"]);
        expect(plan.waves.length).toBe(2);
    });

    test("collectRunnableNodesPlan schedules arbitrary multi-selected nodes in parallel or waves", () => {
        const nodes: CanvasNodeData[] = [
            makeNode("n1", CanvasNodeType.Image, 100, { parentId: undefined, metadata: { prompt: "镜头1" } }),
            makeNode("n2", CanvasNodeType.Image, 420, { parentId: undefined, metadata: { prompt: "镜头2" } }),
            makeNode("n3", CanvasNodeType.Video, 740, { parentId: undefined, metadata: { prompt: "动画化镜头1" } }),
            makeNode("n4", CanvasNodeType.Image, 1060, { parentId: undefined, metadata: { prompt: "未选中节点" } }),
        ];
        const connections: CanvasConnection[] = [
            { id: "c1", fromNodeId: "n1", toNodeId: "n3" },
        ];
        const plan = collectRunnableNodesPlan(["n1", "n2", "n3"], nodes, connections);
        expect(plan.totalCount).toBe(3);
        expect(plan.waves).toEqual([["n1", "n2"], ["n3"]]);
    });

    test("resolves CanvasNodeType.Config generator nodes using generationMode", () => {
        const nodes: CanvasNodeData[] = [
            makeNode("cfg-img", CanvasNodeType.Config, 100, { parentId: undefined, metadata: { prompt: "生成主角定妆照" } }),
            makeNode("cfg-vid", CanvasNodeType.Config, 420, { parentId: undefined, metadata: { generationMode: "video", prompt: "让主角转身" } }),
        ];
        const connections: CanvasConnection[] = [
            { id: "c1", fromNodeId: "cfg-img", toNodeId: "cfg-vid" },
        ];
        const plan = collectRunnableNodesPlan(["cfg-img", "cfg-vid"], nodes, connections);
        expect(plan.totalCount).toBe(2);
        expect(plan.waves).toEqual([["cfg-img"], ["cfg-vid"]]);
    });

    test("cycle breaking picks from source SCC so downstream nodes never run before cyclic dependencies", () => {
        // C is positioned leftmost (x=50), but depends on cycle A <-> B
        const nodes: CanvasNodeData[] = [
            makeNode("c", CanvasNodeType.Video, 50, { parentId: undefined, metadata: { prompt: "C downstream" } }),
            makeNode("a", CanvasNodeType.Image, 300, { parentId: undefined, metadata: { prompt: "A cycle" } }),
            makeNode("b", CanvasNodeType.Image, 600, { parentId: undefined, metadata: { prompt: "B cycle" } }),
        ];
        const connections: CanvasConnection[] = [
            { id: "c1", fromNodeId: "a", toNodeId: "b" },
            { id: "c2", fromNodeId: "b", toNodeId: "a" },
            { id: "c3", fromNodeId: "b", toNodeId: "c" },
        ];
        const plan = collectRunnableNodesPlan(["a", "b", "c"], nodes, connections);
        expect(plan.runnableNodeIds).toEqual(["a", "b", "c"]);
        expect(plan.waves).toEqual([["a"], ["b"], ["c"]]);
    });
});
