import { describe, expect, test } from "bun:test";

import { computeEffectiveAudioDurationSec, computePlaybackRateFromTargetDuration } from "../src/components/canvas/canvas-audio-player";
import { computeSyncedAudioTimeSec, syncAudioElementToVideo } from "../src/hooks/use-synced-canvas-video-audio";
import { canvasConnectionError, isAudioToVideoSyncConnection } from "../src/lib/canvas/canvas-connection-policy";
import { findConnectionDropTarget } from "../src/pages/canvas/use-canvas-connection-controller";
import { normalizeCanvasAudioPlaybackRate } from "../src/services/canvas-audio-playback";
import { defaultConfig } from "../src/stores/use-config-store";
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "../src/types/canvas";

function makeNode(id: string, type: CanvasNodeType, metadata?: CanvasNodeMetadata, x = 0, y = 0): CanvasNodeData {
    return { id, type, title: id, position: { x, y }, width: 420, height: 240, metadata };
}

describe("音频变速与音频-视频同步连线", () => {
    test("normalizeCanvasAudioPlaybackRate 规范化合法倍速范围", () => {
        expect(normalizeCanvasAudioPlaybackRate(undefined)).toBe(1);
        expect(normalizeCanvasAudioPlaybackRate(0)).toBe(1);
        expect(normalizeCanvasAudioPlaybackRate(-1)).toBe(1);
        expect(normalizeCanvasAudioPlaybackRate(0.1)).toBe(0.25);
        expect(normalizeCanvasAudioPlaybackRate(1.5)).toBe(1.5);
        expect(normalizeCanvasAudioPlaybackRate(6)).toBe(4);
        // 12 秒原音频按 1.5x 变速后为 8 秒；输入目标 8 秒反算为 1.5x
        expect(computeEffectiveAudioDurationSec(12_000, 1.5)).toBe(8);
        expect(computeEffectiveAudioDurationSec(12_000, 0.5)).toBe(24);
        expect(computePlaybackRateFromTargetDuration(12_000, 8)).toBe(1.5);
        expect(computePlaybackRateFromTargetDuration(12_000, 24)).toBe(0.5);
        expect(computePlaybackRateFromTargetDuration(12_000, 0)).toBeNull();
    });

    test("允许音频节点连接到静态/素材库视频卡片与生成视频节点，同时保留其他类型对静态卡片的限制", () => {
        const audio = makeNode("aud-1", CanvasNodeType.Audio, { content: "/a.mp3", nodeRole: "result", resultOrigin: "upload" });
        const libraryVideo = makeNode("vid-lib", CanvasNodeType.Video, { content: "/v.mp4", assetId: "asset-1", nodeRole: "result", resultOrigin: "library" }, 600, 0);
        const generatedVideo = makeNode("vid-gen", CanvasNodeType.Video, { content: "/ai.mp4", taskId: "task-1", nodeRole: "result", resultOrigin: "generated" }, 600, 300);
        const text = makeNode("txt-1", CanvasNodeType.Text, { content: "hello" });

        expect(isAudioToVideoSyncConnection(audio, libraryVideo)).toBe(true);
        expect(canvasConnectionError(defaultConfig, [audio, libraryVideo], [], { fromNodeId: audio.id, toNodeId: libraryVideo.id })).toBe("");
        expect(canvasConnectionError(defaultConfig, [audio, generatedVideo], [], { fromNodeId: audio.id, toNodeId: generatedVideo.id })).toBe("");
        expect(canvasConnectionError(defaultConfig, [text, libraryVideo], [], { fromNodeId: text.id, toNodeId: libraryVideo.id })).toBe(
            "该素材卡片不支持接收上游输入，请从右侧加号继续生成",
        );

        // 拖拽音频节点右侧输出端到静态视频节点左侧锚点时应正确吸附
        const drop = findConnectionDropTarget({
            world: { x: 600, y: 120 },
            scale: 1,
            current: { nodeId: audio.id, handleType: "source" },
            nodes: [audio, libraryVideo],
            connections: [],
            config: defaultConfig,
        });
        expect(drop.nodeId).toBe(libraryVideo.id);
    });

    test("syncAudioElementToVideo 按倍速同步播放、暂停、拖动进度与静音状态", () => {
        let playCalls = 0;
        let pauseCalls = 0;
        const fakeAudio = {
            currentTime: 0,
            duration: 10,
            paused: true,
            muted: false,
            volume: 1,
            playbackRate: 1,
            preservesPitch: false,
            play() {
                playCalls += 1;
                this.paused = false;
                return Promise.resolve();
            },
            pause() {
                pauseCalls += 1;
                this.paused = true;
            },
        } as unknown as HTMLAudioElement;

        const fakeVideo = {
            currentTime: 2,
            paused: false,
            ended: false,
        } as unknown as HTMLVideoElement;

        expect(computeSyncedAudioTimeSec(2, 1.5)).toBe(3);

        // 视频在 2s 播放，音频 1.5x 倍速应同步到 3s 并开始播放且保调
        syncAudioElementToVideo(fakeAudio, fakeVideo, 1.5, false, { forceSeek: true });
        expect(fakeAudio.playbackRate).toBe(1.5);
        expect((fakeAudio as HTMLAudioElement & { preservesPitch?: boolean }).preservesPitch).toBe(true);
        expect(fakeAudio.currentTime).toBe(3);
        expect(playCalls).toBe(1);
        expect(fakeAudio.paused).toBe(false);

        // 视频暂停时同步暂停音频
        (fakeVideo as { paused: boolean }).paused = true;
        syncAudioElementToVideo(fakeAudio, fakeVideo, 1.5, true);
        expect(pauseCalls).toBe(1);
        expect(fakeAudio.paused).toBe(true);
        expect(fakeAudio.muted).toBe(true);

        // 超过音频时长时保持暂停不再播
        (fakeVideo as { paused: boolean; currentTime: number }).paused = false;
        (fakeVideo as { currentTime: number }).currentTime = 8; // 8 * 1.5 = 12 > 10
        syncAudioElementToVideo(fakeAudio, fakeVideo, 1.5, false, { forceSeek: true });
        expect(fakeAudio.paused).toBe(true);
        expect(playCalls).toBe(1);
    });
});
