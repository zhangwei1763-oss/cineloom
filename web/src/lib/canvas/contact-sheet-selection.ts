import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import { ownedResourceIdFromMediaRef } from "@/services/api/resources";
import { isCanvasNodeGenerating } from "@/lib/canvas/canvas-node-task-state";

export const CONTACT_SHEET_MAX_ITEMS = 36;
export const CONTACT_SHEET_TOOL_ID = "selection-compose-contact-sheet";

export function canComposeSelectedImages(nodes: readonly CanvasNodeData[], count = nodes.length) {
    return count >= 2 && count <= CONTACT_SHEET_MAX_ITEMS && nodes.length === count
        && nodes.every(node => node.type === CanvasNodeType.Image
            && !isCanvasNodeGenerating(node)
            && Boolean(ownedResourceIdFromMediaRef(node.metadata?.storageKey, node.metadata?.content)));
}

function shotNumber(title: string) {
    const match = title.match(/^(?:第\s*)?(?:(?:镜头?|分镜)\s*(\d+)|(\d+)\s*镜)/u);
    return match ? Number(match[1] ?? match[2]) : null;
}

/** Identifiable shot names override selection order; other names keep it. */
export function orderContactSheetSelection(nodes: readonly CanvasNodeData[], selection: readonly string[]) {
    const rank = new Map(selection.map((id, index) => [id, index]));
    const sorted = [...nodes].sort((a, b) => (rank.get(a.id) ?? Number.MAX_SAFE_INTEGER) - (rank.get(b.id) ?? Number.MAX_SAFE_INTEGER));
    const numbers = new Map(sorted.map(node => [node.id, shotNumber(node.title || "")]));
    const values = [...numbers.values()];
    if (values.every(value => value !== null) && new Set(values).size === values.length) {
        sorted.sort((a, b) => (numbers.get(a.id) ?? 0) - (numbers.get(b.id) ?? 0));
    }
    return sorted;
}

export const suggestContactSheetColumns = (count: number) => Math.ceil(Math.sqrt(count));
export const validContactSheetColumns = (count: number) => Array.from({ length: Math.min(count, CONTACT_SHEET_MAX_ITEMS) }, (_, index) => index + 1)
    .filter(columns => columns * Math.ceil(count / columns) <= CONTACT_SHEET_MAX_ITEMS);
