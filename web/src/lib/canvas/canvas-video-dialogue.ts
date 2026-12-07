import { nanoid } from "nanoid";

import type { TranscribeResourceResponse } from "@/services/api/resources";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/types/canvas";

const DIALOGUE_NODE_WIDTH = 340;
const DIALOGUE_NODE_MIN_HEIGHT = 220;
const DIALOGUE_NODE_MAX_HEIGHT = 420;
const DIALOGUE_NODE_GAP_X = 96;
const DIALOGUE_NODE_GAP_Y = 28;

export function formatTranscriptForTextNode(result: TranscribeResourceResponse): string {
    const segmentLines = (result.segments || [])
        .map((seg) => (seg.text || "").trim())
        .filter(Boolean);
    if (segmentLines.length > 0) {
        return segmentLines.join("\n");
    }
    return (result.text || "").trim();
}

function estimateDialogueNodeHeight(text: string): number {
    const lines = text.split(/\r?\n/);
    const estimatedRows = lines.reduce((sum, line) => sum + Math.max(1, Math.ceil(line.length / 18)), 0);
    const height = 96 + estimatedRows * 24;
    return Math.max(DIALOGUE_NODE_MIN_HEIGHT, Math.min(DIALOGUE_NODE_MAX_HEIGHT, height));
}

function resolveDialogueNodePosition(sourceNode: CanvasNodeData, existingNodes: CanvasNodeData[], height: number) {
    const x = sourceNode.position.x + sourceNode.width + DIALOGUE_NODE_GAP_X;
    let y = sourceNode.position.y;
    for (let attempt = 0; attempt < 8; attempt += 1) {
        const collides = existingNodes.some((item) => {
            if (item.id === sourceNode.id) return false;
            const overlapX = x < item.position.x + item.width + 24 && x + DIALOGUE_NODE_WIDTH + 24 > item.position.x;
            const overlapY = y < item.position.y + item.height + 20 && y + height + 20 > item.position.y;
            return overlapX && overlapY;
        });
        if (!collides) break;
        y += height + DIALOGUE_NODE_GAP_Y;
    }
    return { x, y };
}

export function buildExtractedDialogueTextNode(
    sourceNode: CanvasNodeData,
    text: string,
    existingNodes: CanvasNodeData[],
): { textNode: CanvasNodeData; connection: CanvasConnection } {
    const cleanText = text.trim();
    const height = estimateDialogueNodeHeight(cleanText);
    const position = resolveDialogueNodePosition(sourceNode, existingNodes, height);
    const baseTitle = (sourceNode.title || "视频").trim().slice(0, 20);
    const textNodeId = nanoid();
    const textNode: CanvasNodeData = {
        id: textNodeId,
        type: CanvasNodeType.Text,
        title: `${baseTitle} · 台词`,
        position,
        width: DIALOGUE_NODE_WIDTH,
        height,
        metadata: {
            content: cleanText,
            status: "success",
            generatedFromNodeId: sourceNode.id,
            prompt: `从「${baseTitle}」通过本机 Whisper 提取的台词`,
        },
    };
    const connection: CanvasConnection = {
        id: nanoid(),
        fromNodeId: sourceNode.id,
        toNodeId: textNodeId,
    };
    return { textNode, connection };
}
