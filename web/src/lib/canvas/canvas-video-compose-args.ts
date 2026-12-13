import { normalizeCanvasAudioPlaybackRate } from "@/services/canvas-audio-playback";

type ProbeStream = {
    index: number;
    codec_type?: string;
    codec_name?: string;
    width?: number;
    height?: number;
    duration?: string;
    start_time?: string;
    sample_aspect_ratio?: string;
    avg_frame_rate?: string;
    r_frame_rate?: string;
    disposition?: { attached_pic?: number };
    tags?: { DURATION?: string };
    side_data_list?: Array<{ rotation?: number }>;
};

export type ProbedCompositionVideo = {
    videoStream: number;
    videoCodec?: string;
    rotated?: boolean;
    audioStream?: number;
    nativeAudioOffset: number;
    width: number;
    height: number;
    fps: number;
    duration: number;
};

function positive(value: unknown) {
    const n = Number(value);
    return Number.isFinite(n) && n > 0 ? n : 0;
}

function ratio(value: string | undefined, separator: string) {
    const [num, den] = value?.split(separator) ?? [];
    return positive(positive(num) / positive(den));
}

function durationTag(value?: string) {
    const parts = value?.split(":");
    if (parts?.length !== 3) return 0;
    const [h, m, s] = parts.map(Number);
    return positive(h * 3600 + m * 60 + s);
}

export function parseCompositionVideoProbe(raw: string, durationMs?: number): ProbedCompositionVideo {
    const probe = JSON.parse(raw) as { streams?: ProbeStream[]; format?: { duration?: string } };
    const video = probe.streams?.find((stream) => stream.codec_type === "video" && !stream.disposition?.attached_pic);
    const audio = probe.streams?.find((stream) => stream.codec_type === "audio");
    const duration = positive(video?.duration) || durationTag(video?.tags?.DURATION)
        || positive(positive(durationMs) / 1000) || positive(probe.format?.duration);
    if (!video || !video.width || !video.height || !duration) throw new Error("无法读取视频尺寸或时长");
    const width = video.width * (ratio(video.sample_aspect_ratio, ":") || 1);
    const rotation = Math.abs(video.side_data_list?.find((item) => item.rotation !== undefined)?.rotation ?? 0) % 360;
    const rotated = rotation % 180 === 90;
    const nativeAudioOffset = Number(audio?.start_time) - Number(video.start_time);
    return {
        videoStream: video.index,
        videoCodec: video.codec_name?.trim().toLowerCase() || undefined,
        rotated: rotation !== 0,
        audioStream: audio?.index,
        nativeAudioOffset: Number.isFinite(nativeAudioOffset) ? nativeAudioOffset : 0,
        width: rotated ? video.height : width,
        height: rotated ? width : video.height,
        fps: Math.min(60, Math.max(1, ratio(video.avg_frame_rate, "/") || ratio(video.r_frame_rate, "/") || 30)),
        duration,
    };
}

export type VideoCompositionClip = {
    videoFile: string;
    probe: ProbedCompositionVideo;
    audioFiles: Array<{ file: string; playbackRate?: number }>;
};

function tempoFilters(value?: number): string[] {
    const rate = normalizeCanvasAudioPlaybackRate(value);
    if (rate === 1) return [];
    // Chaining keeps each stage in the pitch-preserving 0.5–2 range.
    if (rate < 0.5) return ["atempo=0.5", `atempo=${rate * 2}`];
    if (rate > 2) return ["atempo=2", `atempo=${rate / 2}`];
    return [`atempo=${rate}`];
}

const MP4_STREAM_COPY_VIDEO_CODECS = new Set(["h264", "hevc", "h265", "mpeg4", "av1"]);

function buildClipAudioFilters(
    clip: VideoCompositionClip,
    mainInputIndex: number,
    linkedInputStartIndex: number,
    clipIndex: number,
    duration: string,
    filters: string[],
) {
    const linked = clip.audioFiles.map((track, idx) => ({
        stream: `${linkedInputStartIndex + idx}:a:0`,
        rate: track.playbackRate,
        offset: 0,
    }));
    const tracks = clip.probe.audioStream === undefined
        ? linked
        : [{ stream: `${mainInputIndex}:${clip.probe.audioStream}`, rate: 1, offset: clip.probe.nativeAudioOffset }, ...linked];
    const audioFormat = "aformat=sample_rates=48000:channel_layouts=stereo";
    if (!tracks.length) {
        filters.push(`anullsrc=r=48000:cl=stereo,atrim=duration=${duration}[a${clipIndex}]`);
        return;
    }
    const labels = tracks.map(({ stream, rate, offset }, trackIndex) => {
        const label = tracks.length === 1 ? `[a${clipIndex}]` : `[a${clipIndex}_${trackIndex}]`;
        const offsetSamples = Math.round(Math.abs(offset) * 48_000);
        const sync = offsetSamples === 0 ? [] : offset > 0
            ? [`adelay=${offsetSamples}S:all=1`]
            : [`atrim=start_sample=${offsetSamples}`, "asetpts=PTS-STARTPTS"];
        filters.push(`[${stream}]${["asetpts=PTS-STARTPTS", audioFormat, ...sync, ...tempoFilters(rate), "apad", `atrim=duration=${duration}`].join(",")}${label}`);
        return label;
    });
    if (tracks.length > 1) {
        filters.push(`${labels.join("")}amix=inputs=${tracks.length}:normalize=0,alimiter=limit=0.95:level=false:latency=true[a${clipIndex}]`);
    }
}

/**
 * Fast path for exporting a single MP4-compatible video with linked audio:
 * stream-copies the original video untouched (`-c:v copy`) and only mixes/encodes audio.
 */
export function buildSingleVideoAudioRemuxArgs(clip: VideoCompositionClip, outputName: string): string[] | null {
    if (!clip.probe.videoCodec || !MP4_STREAM_COPY_VIDEO_CODECS.has(clip.probe.videoCodec) || clip.probe.rotated) {
        return null;
    }
    const inputs: string[] = ["-i", clip.videoFile];
    for (const track of clip.audioFiles) {
        inputs.push("-i", track.file);
    }
    const filters: string[] = [];
    const duration = Math.max(0.05, clip.probe.duration).toFixed(9);
    buildClipAudioFilters(clip, 0, 1, 0, duration, filters);
    return [
        ...inputs, "-filter_complex", filters.join(";"),
        "-map", `0:${clip.probe.videoStream}`, "-map", "[a0]",
        "-c:v", "copy", "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", outputName,
    ];
}

export function buildVideoCompositionArgs(clips: readonly VideoCompositionClip[], outputName: string): string[] {
    const first = clips[0].probe;
    const even = (value: number) => Math.max(2, Math.round(value / 2) * 2);
    const width = even(first.width);
    const height = even(first.height);
    const fps = Number(first.fps.toFixed(6));
    // Scale using display (not coded) aspect ratio, then emit square pixels.
    const scale = `scale=w='max(2,trunc(min(${width},${height}*dar)/2)*2)':h='max(2,trunc(min(${height},${width}/dar)/2)*2)'`;
    const inputs: string[] = [];
    const filters: string[] = [];
    let inputIndex = 0;
    const addInput = (file: string) => {
        inputs.push("-i", file);
        return inputIndex++;
    };

    for (const [index, clip] of clips.entries()) {
        const main = addInput(clip.videoFile);
        const linkedStart = inputIndex;
        for (const track of clip.audioFiles) addInput(track.file);
        const frames = Math.max(1, Math.ceil(clip.probe.duration * fps - 0.00001));
        const duration = (frames / fps).toFixed(9);
        // Normalize geometry and time base before concat. Skip scale/pad when already matching target dimensions.
        const sameGeometry = !clip.probe.rotated && Math.abs(clip.probe.width - width) < 0.5 && Math.abs(clip.probe.height - height) < 0.5;
        const videoChain = sameGeometry
            ? `[${main}:${clip.probe.videoStream}]setpts=PTS-STARTPTS,fps=${fps}:round=up,setsar=1,format=yuv420p,tpad=stop_mode=clone:stop=1,trim=end_frame=${frames}[v${index}]`
            : `[${main}:${clip.probe.videoStream}]setpts=PTS-STARTPTS,fps=${fps}:round=up,${scale},pad=${width}:${height}:(ow-iw)/2:(oh-ih)/2,setsar=1,format=yuv420p,tpad=stop_mode=clone:stop=1,trim=end_frame=${frames}[v${index}]`;
        filters.push(videoChain);
        buildClipAudioFilters(clip, main, linkedStart, index, duration, filters);
    }
    if (clips.length > 1) {
        filters.push(`${clips.map((_, index) => `[v${index}][a${index}]`).join("")}concat=n=${clips.length}:v=1:a=1[outv][outa]`);
    }
    const [video, audio] = clips.length === 1 ? ["[v0]", "[a0]"] : ["[outv]", "[outa]"];
    return [
        ...inputs, "-filter_complex", filters.join(";"),
        "-map", video, "-map", audio, "-c:v", "libx264", "-preset", "ultrafast", "-crf", "20",
        "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", outputName,
    ];
}
