import { ownedResourceIdFromMediaRef, resourceStorageKey } from "@/services/api/resources";
import { getMediaBlob } from "@/services/file-storage";
import { videoFrameFetchCredentials } from "./canvas-video-frame";
import { assertUsableSegmentOutput } from "./canvas-video-segment-args";
import { buildSingleVideoAudioRemuxArgs, buildVideoCompositionArgs, parseCompositionVideoProbe, type VideoCompositionClip } from "./canvas-video-compose-args";
import { prewarmFFmpeg, withFFmpegLease, type CanvasFFmpegProgress } from "./canvas-ffmpeg-session";

type CompositionMediaSource = { url?: string; storageKey?: string };
export type MergeVideoInput = CompositionMediaSource & {
    id: string;
    durationMs?: number;
    audioTracks?: Array<CompositionMediaSource & { playbackRate?: number }>;
};
export type MergeVideoProgress = CanvasFFmpegProgress | { phase: "saving" | "binding" | "done"; progress: number };

// Load the heavy worker only after the user asks to process a video.
export async function loadFFmpeg(onProgress?: (progress: MergeVideoProgress) => void) {
    if (typeof __BEEFTV_HEAVY_MEDIA_ENABLED__ !== "undefined" && !__BEEFTV_HEAVY_MEDIA_ENABLED__) {
        throw new Error("精简版未包含 FFmpeg 本地媒体工具；请安装完整媒体包或使用模型生成与原素材编排");
    }
    return prewarmFFmpeg(onProgress);
}

export function warmFFmpeg() {
    return loadFFmpeg();
}

async function readCompositionMedia(source: CompositionMediaSource, signal?: AbortSignal): Promise<Blob> {
    signal?.throwIfAborted();
    const ownedId = ownedResourceIdFromMediaRef(source.storageKey, source.url);
    const storageKey = ownedId ? resourceStorageKey(ownedId) : source.storageKey;
    const stored = storageKey ? await getMediaBlob(storageKey) : null;
    signal?.throwIfAborted();
    if (stored?.size) return stored;
    if (!source.url) throw new Error("找不到媒体素材");
    const response = await fetch(source.url, { credentials: videoFrameFetchCredentials(source.url), signal });
    if (!response.ok) throw new Error(`媒体资源请求失败（${response.status}）`);
    const blob = await response.blob();
    if (!blob.size) throw new Error("媒体文件为空");
    return blob;
}

export async function mergeVideos(inputs: MergeVideoInput[], onProgress?: (progress: MergeVideoProgress) => void, signal?: AbortSignal) {
    if (inputs.length < 2) throw new Error("至少选择 2 个视频才能合并");
    return composeVideos(inputs, onProgress, signal);
}

async function isMp4Blob(blob: Blob): Promise<boolean> {
    if (blob.size < 12) return false;
    const head = new Uint8Array(await blob.slice(0, 12).arrayBuffer());
    // ISO BMFF MP4 container starts with a size + "ftyp" box (0x66 0x74 0x79 0x70).
    return head[4] === 0x66 && head[5] === 0x74 && head[6] === 0x79 && head[7] === 0x70;
}

export async function exportVideoMp4(input: MergeVideoInput, onProgress?: (progress: MergeVideoProgress) => void, signal?: AbortSignal) {
    // Fast path: already an MP4 with no linked canvas audio -> pass through immediately without WASM re-encoding.
    if (!input.audioTracks?.length) {
        onProgress?.({ phase: "reading", progress: 40 });
        const blob = await readCompositionMedia(input, signal);
        signal?.throwIfAborted();
        if (await isMp4Blob(blob)) {
            onProgress?.({ phase: "encoding", progress: 100 });
            return blob.type === "video/mp4" ? blob : new Blob([blob], { type: "video/mp4" });
        }
    }
    return composeVideos([input], onProgress, signal);
}

function composeVideos(inputs: MergeVideoInput[], onProgress?: (progress: MergeVideoProgress) => void, signal?: AbortSignal) {
    return withFFmpegLease(async ({ ffmpeg, filePrefix }) => {
        const { fetchFile } = await import("@ffmpeg/util");
        const outputName = `${filePrefix}merged.mp4`;
        const files = [outputName];
        const clips: VideoCompositionClip[] = [];
        const writeSource = async (name: string, source: CompositionMediaSource) => {
            const bytes = await fetchFile(await readCompositionMedia(source, signal));
            signal?.throwIfAborted();
            files.push(name);
            await ffmpeg.writeFile(name, bytes);
            return name;
        };
        try {
            for (const [index, input] of inputs.entries()) {
                const videoFile = await writeSource(`${filePrefix}input-${index}.mp4`, input).catch((error) => {
                    throw new Error(`无法读取第 ${index + 1} 段视频：${(error as Error).message}`, { cause: error });
                });
                const probeFile = `${filePrefix}probe-${index}.json`;
                files.push(probeFile);
                // The bundled WASM ffprobe may report -1 even after writing valid JSON.
                const code = await ffmpeg.ffprobe(["-v", "error", "-show_entries", "stream=index,codec_type,codec_name,width,height,duration,start_time,sample_aspect_ratio,avg_frame_rate,r_frame_rate:stream_disposition=attached_pic:stream_tags=DURATION:stream_side_data=rotation:format=duration", "-of", "json", videoFile, "-o", probeFile]);
                if (code !== 0 && code !== -1) throw new Error(`无法读取第 ${index + 1} 段视频信息`);
                const raw = await ffmpeg.readFile(probeFile);
                const probe = parseCompositionVideoProbe(typeof raw === "string" ? raw : new TextDecoder().decode(raw), input.durationMs);
                const audioFiles: VideoCompositionClip["audioFiles"] = [];
                for (const [trackIndex, track] of (input.audioTracks ?? []).entries()) {
                    const file = await writeSource(`${filePrefix}audio-${index}-${trackIndex}.media`, track).catch((error) => {
                        throw new Error(`无法读取第 ${index + 1} 段视频连接的第 ${trackIndex + 1} 条音频：${(error as Error).message}`, { cause: error });
                    });
                    audioFiles.push({ file, playbackRate: track.playbackRate });
                }
                clips.push({ videoFile, probe, audioFiles });
                onProgress?.({ phase: "reading", progress: Math.round(((index + 1) / inputs.length) * 45) });
            }
            onProgress?.({ phase: "encoding", progress: 55 });
            const remuxArgs = clips.length === 1 ? buildSingleVideoAudioRemuxArgs(clips[0], outputName) : null;
            let exitCode = remuxArgs ? await ffmpeg.exec(remuxArgs) : -1;
            if (exitCode !== 0) {
                exitCode = await ffmpeg.exec(buildVideoCompositionArgs(clips, outputName));
            }
            if (exitCode !== 0) throw new Error("MP4 编码失败，请检查视频和连接的音频素材");
            signal?.throwIfAborted();
            const output = await ffmpeg.readFile(outputName);
            assertUsableSegmentOutput(output, "video");
            onProgress?.({ phase: "encoding", progress: 100 });
            return new Blob([output as BlobPart], { type: "video/mp4" });
        } catch (error) {
            signal?.throwIfAborted();
            throw error;
        } finally {
            if (!signal?.aborted) await Promise.all(files.map((file) => ffmpeg.deleteFile(file).catch(() => undefined)));
        }
    }, { signal, onProgress });
}
