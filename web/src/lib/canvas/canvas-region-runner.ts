import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasGenerationMode } from "@/types/canvas";

export type RegionRunPlan = {
    regionId: string;
    runnableNodeIds: string[];
    waves: string[][];
    totalCount: number;
    pendingCount: number;
};

export function resolveRegionNodeGenerationMode(node: CanvasNodeData): CanvasGenerationMode | null {
    if (node.type === CanvasNodeType.Image) return "image";
    if (node.type === CanvasNodeType.Video) return "video";
    if (node.type === CanvasNodeType.Audio) return "audio";
    if (node.type === CanvasNodeType.Text) return "text";
    if (node.type === CanvasNodeType.Config) {
        return node.metadata?.generationMode === "video" || node.metadata?.generationMode === "audio"
            ? node.metadata.generationMode
            : "image";
    }
    return null;
}

export function resolveRegionNodePrompt(node: CanvasNodeData): string {
    return String(node.metadata?.composerContent ?? node.metadata?.prompt ?? "").trim();
}

export function isRunnableRegionChildNode(node: CanvasNodeData, incomingNodeIds: ReadonlySet<string>): boolean {
    const mode = resolveRegionNodeGenerationMode(node);
    if (!mode) return false;
    if (node.metadata?.locked) return false;
    if (node.metadata?.nodeRole === "result") return false;
    const origin = node.metadata?.resultOrigin;
    if (origin === "upload" || origin === "library" || origin === "imported") return false;
    const prompt = resolveRegionNodePrompt(node);
    if (prompt.length > 0) return true;
    // Allow generator nodes that have upstream connections inside or entering the region
    return mode !== "text" && incomingNodeIds.has(node.id);
}

/**
 * Computes deterministic topological execution waves for any set of runnable generator nodes.
 * Unconnected nodes run in parallel in wave 1; connected nodes run upstream-to-downstream.
 * Any cycles are broken cleanly by left-to-right, top-to-bottom canvas reading order.
 */
export function collectRunnableNodesPlan(
    targetNodeIds: Iterable<string>,
    nodes: CanvasNodeData[],
    connections: CanvasConnection[],
    scopeId = "selection",
): RegionRunPlan {
    const targetSet = new Set(targetNodeIds);
    const candidates = nodes.filter((node) => targetSet.has(node.id));
    const incomingSet = new Set(connections.map((conn) => conn.toNodeId));
    const runnable = candidates
        .filter((node) => isRunnableRegionChildNode(node, incomingSet))
        .sort((a, b) => a.position.x - b.position.x || a.position.y - b.position.y);

    if (runnable.length === 0) {
        return { regionId: scopeId, runnableNodeIds: [], waves: [], totalCount: 0, pendingCount: 0 };
    }

    const runnableById = new Map(runnable.map((node) => [node.id, node]));
    const inDegree = new Map<string, number>();
    const outgoing = new Map<string, string[]>();
    for (const node of runnable) {
        inDegree.set(node.id, 0);
        outgoing.set(node.id, []);
    }

    for (const conn of connections) {
        if (conn.fromNodeId === conn.toNodeId) continue;
        if (!runnableById.has(conn.fromNodeId) || !runnableById.has(conn.toNodeId)) continue;
        const targets = outgoing.get(conn.fromNodeId)!;
        if (!targets.includes(conn.toNodeId)) {
            targets.push(conn.toNodeId);
            inDegree.set(conn.toNodeId, (inDegree.get(conn.toNodeId) || 0) + 1);
        }
    }

    const remaining = new Set(runnable.map((node) => node.id));
    const waves: string[][] = [];

    const sortByReadingOrder = (ids: string[]) =>
        ids.sort((a, b) => {
            const na = runnableById.get(a)!;
            const nb = runnableById.get(b)!;
            return na.position.x - nb.position.x || na.position.y - nb.position.y;
        });

    const selectCycleBreaker = (): string => {
        // Compute strongly connected components (Tarjan) over `remaining` so we only break
        // a source SCC (no incoming edge from another remaining SCC). This guarantees a
        // downstream acyclic node like C in `A <-> B -> C` never runs before A and B.
        let index = 0;
        const indices = new Map<string, number>();
        const lowlink = new Map<string, number>();
        const onStack = new Set<string>();
        const stack: string[] = [];
        const sccs: string[][] = [];

        const strongConnect = (v: string) => {
            indices.set(v, index);
            lowlink.set(v, index);
            index += 1;
            stack.push(v);
            onStack.add(v);

            for (const w of outgoing.get(v) || []) {
                if (!remaining.has(w)) continue;
                if (!indices.has(w)) {
                    strongConnect(w);
                    lowlink.set(v, Math.min(lowlink.get(v)!, lowlink.get(w)!));
                } else if (onStack.has(w)) {
                    lowlink.set(v, Math.min(lowlink.get(v)!, indices.get(w)!));
                }
            }

            if (lowlink.get(v) === indices.get(v)) {
                const component: string[] = [];
                while (stack.length > 0) {
                    const w = stack.pop()!;
                    onStack.delete(w);
                    component.push(w);
                    if (w === v) break;
                }
                sccs.push(component);
            }
        };

        for (const id of remaining) {
            if (!indices.has(id)) strongConnect(id);
        }

        const nodeToScc = new Map<string, number>();
        sccs.forEach((component, idx) => component.forEach((id) => nodeToScc.set(id, idx)));
        const sccHasExternalIncoming = new Array<boolean>(sccs.length).fill(false);
        for (const fromId of remaining) {
            const fromScc = nodeToScc.get(fromId)!;
            for (const toId of outgoing.get(fromId) || []) {
                if (!remaining.has(toId)) continue;
                const toScc = nodeToScc.get(toId)!;
                if (fromScc !== toScc) sccHasExternalIncoming[toScc] = true;
            }
        }

        const sourceCandidates: string[] = [];
        sccs.forEach((component, idx) => {
            if (!sccHasExternalIncoming[idx]) sourceCandidates.push(...component);
        });
        return sortByReadingOrder(sourceCandidates.length > 0 ? sourceCandidates : [...remaining])[0];
    };

    while (remaining.size > 0) {
        const ready = sortByReadingOrder([...remaining].filter((id) => (inDegree.get(id) || 0) === 0));
        const wave = ready.length > 0 ? ready : [selectCycleBreaker()];
        waves.push(wave);
        for (const id of wave) {
            remaining.delete(id);
            for (const nextId of outgoing.get(id) || []) {
                if (remaining.has(nextId)) {
                    inDegree.set(nextId, Math.max(0, (inDegree.get(nextId) || 0) - 1));
                }
            }
        }
    }

    const runnableNodeIds = waves.flat();
    const pendingCount = runnable.filter((node) => node.metadata?.status !== "success").length;
    return {
        regionId: scopeId,
        runnableNodeIds,
        waves,
        totalCount: runnableNodeIds.length,
        pendingCount,
    };
}

/**
 * Computes deterministic topological execution waves for runnable generator nodes inside a canvas group.
 */
export function collectRunnableRegionPlan(
    regionId: string,
    nodes: CanvasNodeData[],
    connections: CanvasConnection[],
): RegionRunPlan {
    const childIds = nodes.filter((node) => node.parentId === regionId).map((node) => node.id);
    return collectRunnableNodesPlan(childIds, nodes, connections, regionId);
}
