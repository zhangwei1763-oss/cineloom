import type { SyncedCanvasAudioTrack } from "@/hooks/use-synced-canvas-video-audio";
import { normalizeCanvasAudioPlaybackRate } from "@/services/canvas-audio-playback";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import type { MergeVideoInput } from "./canvas-video-merge";

export function getLinkedCanvasAudioTracks(upstreamNodes: readonly CanvasNodeData[]): SyncedCanvasAudioTrack[] {
    const tracks = new Map<string, SyncedCanvasAudioTrack>();
    for (const node of upstreamNodes) {
        const media = node.metadata;
        if (node.type !== CanvasNodeType.Audio || (!media?.content && !media?.storageKey)) continue;
        tracks.set(node.id, {
            nodeId: node.id,
            title: node.title,
            content: media.content || "",
            storageKey: media.storageKey,
            mimeType: media.mimeType,
            durationMs: media.durationMs,
            playbackRate: normalizeCanvasAudioPlaybackRate(media.playbackRate),
        });
    }
    return [...tracks.values()];
}

export function canvasVideoCompositionInput(node: CanvasNodeData, upstreamNodes: readonly CanvasNodeData[]): MergeVideoInput {
    return {
        id: node.id,
        url: node.metadata?.content,
        storageKey: node.metadata?.storageKey,
        durationMs: node.metadata?.durationMs,
        audioTracks: getLinkedCanvasAudioTracks(upstreamNodes).map(({ content, storageKey, playbackRate }) => ({ url: content, storageKey, playbackRate })),
    };
}
