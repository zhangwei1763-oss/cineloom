import { describe, expect, test } from "bun:test";

import {
    buildExtractedDialogueTextNode,
    formatTranscriptForTextNode,
} from "../src/lib/canvas/canvas-video-dialogue";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

describe("canvas video dialogue extraction helpers", () => {
    test("formats transcript segments as clean newline-separated lines", () => {
        const text = formatTranscriptForTextNode({
            text: "fallback",
            language: "zh",
            segments: [
                { startMs: 0, endMs: 2500, text: "  三秒教你把废片救活 " },
                { startMs: 2600, endMs: 5000, text: "" },
                { startMs: 5100, endMs: 8000, text: "记得点赞收藏" },
            ],
        });
        expect(text).toBe("三秒教你把废片救活\n记得点赞收藏");
    });

    test("falls back to raw text when segments are empty", () => {
        expect(formatTranscriptForTextNode({ text: "  你好世界  ", segments: [] })).toBe("你好世界");
    });

    test("builds connected Text node to the right of source video without colliding", () => {
        const source: CanvasNodeData = {
            id: "vid-1",
            type: CanvasNodeType.Video,
            title: "爆款原片",
            position: { x: 100, y: 120 },
            width: 300,
            height: 460,
            metadata: { storageKey: "resource:r1" },
        };
        const sibling: CanvasNodeData = {
            id: "aud-1",
            type: CanvasNodeType.Audio,
            title: "已存在音频",
            position: { x: 496, y: 120 },
            width: 320,
            height: 160,
            metadata: {},
        };

        const { textNode, connection } = buildExtractedDialogueTextNode(
            source,
            "第一句台词\n第二句台词",
            [source, sibling],
        );

        expect(textNode.type).toBe(CanvasNodeType.Text);
        expect(textNode.title).toBe("爆款原片 · 台词");
        expect(textNode.metadata?.content).toBe("第一句台词\n第二句台词");
        expect(textNode.metadata?.generatedFromNodeId).toBe("vid-1");
        expect(textNode.position.x).toBe(496);
        expect(textNode.position.y).toBeGreaterThan(sibling.position.y);
        expect(connection.fromNodeId).toBe("vid-1");
        expect(connection.toNodeId).toBe(textNode.id);
    });
});
