import { expect, test } from "bun:test";
import { createCanvasNode } from "@/lib/canvas/canvas-project-domain";
import { getContextResourceNodes } from "@/lib/canvas/canvas-resource-references";
import { canvasVideoCompositionInput, getLinkedCanvasAudioTracks } from "@/lib/canvas/canvas-video-linked-audio";
import { CanvasNodeType } from "@/types/canvas";

test("composition reuses playback's playable audio inputs on direct incoming video links only", () => {
    const make = (type: typeof CanvasNodeType.Video | typeof CanvasNodeType.Audio, id: string, metadata?: Parameters<typeof createCanvasNode>[2]) =>
        ({ ...createCanvasNode(type, { x: 0, y: 0 }, metadata), id });
    const video = make(CanvasNodeType.Video, "video", { storageKey: "video:stored" });
    const voice = make(CanvasNodeType.Audio, "voice", { storageKey: "audio:voice", playbackRate: 1.5 });
    const music = make(CanvasNodeType.Audio, "music", { content: "/music.wav" });
    const blank = make(CanvasNodeType.Audio, "blank");
    const outgoing = make(CanvasNodeType.Audio, "outgoing", { content: "/unrelated.wav" });
    const nodes = [video, voice, music, blank, outgoing];
    const from = (id: string, to = video.id) => ({ id: `${id}-${to}`, fromNodeId: id, toNodeId: to });
    const upstream = getContextResourceNodes(video.id, nodes, [from(voice.id), from(music.id), from(blank.id), from(voice.id), from(video.id, outgoing.id)]);
    expect(getLinkedCanvasAudioTracks(upstream).map(({ nodeId }) => nodeId)).toEqual(["voice", "music"]);
    expect(canvasVideoCompositionInput(video, upstream)).toMatchObject({
        storageKey: "video:stored",
        audioTracks: [
            { storageKey: "audio:voice", playbackRate: 1.5 },
            { url: "/music.wav", playbackRate: 1 },
        ],
    });
});
