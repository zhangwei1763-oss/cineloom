// 时间线视图数学（移植自 lingji-cut 的 timeline-view.ts，按本项目类型精简）。
// 提供缩放钳制、像素/毫秒换算、标尺刻度与时间格式化。

import type { CanvasNodeData } from "@/types/canvas";
import type { TimelineClip, TimelineTrack } from "@/types/timeline";

export function resolveNodeTimelineClipTitle(node: CanvasNodeData): string {
    const fallback = node.type === "video" ? "视频片段" : node.type === "audio" ? "音频片段" : node.type === "image" ? "图片片段" : "片段";
    const title = node.title?.trim() || "";
    if (title && !/^(?:视频|音频|图片|新建)?\s*(?:节点|片段)?\s*\d*$/.test(title)) return title;
    const rawPrompt = (node.metadata?.composerContent ?? node.metadata?.prompt ?? "").replace(/\s+/g, " ").trim();
    if (rawPrompt) return rawPrompt.length > 22 ? `${rawPrompt.slice(0, 22)}…` : rawPrompt;
    return title || fallback;
}

export function getTimelineClipTitle(clip: TimelineClip, nodes: CanvasNodeData[]): string {
    return clip.title?.trim() || clip.directMedia?.title?.trim()
        || nodes.find(node => node.id === clip.nodeId)?.title?.trim()
        || ({ video: "视频片段", audio: "音频片段", image: "图片片段", subtitle: "字幕", text: "文字" }[clip.kind]);
}

export function getTimelinePreviewMediaSource(clip: TimelineClip, nodes: readonly CanvasNodeData[]) {
    const direct = clip.directMedia;
    const node = nodes.find((item) => item.id === clip.nodeId);
    return direct
        ? { storageKey: direct.storageKey || "", fallback: direct.url || direct.dataUrl || direct.content || "" }
        : { storageKey: node?.metadata?.storageKey || "", fallback: node?.metadata?.content || "" };
}

/**
 * 时间线预览的占位文案。片段存在但视频还在准备时不能显示「无视频片段」，
 * 否则用户会以为播放头下方没有剪辑。
 */
export function getTimelinePreviewPlaceholder(input: { hasClip: boolean; hasSource: boolean; hasVideoUrl: boolean; failed: boolean }): string {
    if (!input.hasClip) return "该位置无视频片段";
    if (input.hasVideoUrl) return "";
    if (input.failed || !input.hasSource) return "视频暂不可用";
    return "正在准备视频";
}

export const MIN_CLIP_DURATION_MS = 100;
export const BASE_TIMELINE_PX_PER_SECOND = 96;
const MIN_TIMELINE_TRACK_WIDTH = 960;
const MIN_TIMELINE_ZOOM = 0.02;
const MAX_TIMELINE_ZOOM = 4;
const TIMELINE_ZOOM_STEP = 1.25;

type ZoomDirection = "in" | "out";

function roundZoom(value: number): number {
    return Math.round(value * 100) / 100;
}

export function clampTimelineZoom(zoomLevel: number): number {
    return roundZoom(Math.min(MAX_TIMELINE_ZOOM, Math.max(MIN_TIMELINE_ZOOM, zoomLevel)));
}

export function getBaseTimelineWidth(durationMs: number): number {
    return Math.max(MIN_TIMELINE_TRACK_WIDTH, Math.ceil(Math.max(1_000, durationMs) / 1_000) * BASE_TIMELINE_PX_PER_SECOND);
}

/** 缩放级别对应的像素/毫秒。时间线面板用它做独立的等比映射，拖动片段时轨道随内容扩展，比例保持恒定。 */
export function getTimelinePxPerMs(zoomLevel: number): number {
    return (BASE_TIMELINE_PX_PER_SECOND * clampTimelineZoom(zoomLevel)) / 1_000;
}

export function getNextTimelineZoom(zoomLevel: number, direction: ZoomDirection): number {
    const nextZoom = direction === "in" ? zoomLevel * TIMELINE_ZOOM_STEP : zoomLevel / TIMELINE_ZOOM_STEP;
    return clampTimelineZoom(nextZoom);
}

export function zoomIn(zoomLevel: number): number {
    return getNextTimelineZoom(zoomLevel, "in");
}

export function zoomOut(zoomLevel: number): number {
    return getNextTimelineZoom(zoomLevel, "out");
}

export function getFitTimelineZoom(durationMs: number, viewportWidth: number): number {
    const safeViewportWidth = Math.max(320, viewportWidth);
    return clampTimelineZoom(safeViewportWidth / getBaseTimelineWidth(durationMs));
}

export function getTimelineTrackWidth(durationMs: number, zoomLevel: number, viewportWidth: number): number {
    const safeViewportWidth = Math.max(320, viewportWidth);
    const zoomedWidth = Math.round(getBaseTimelineWidth(durationMs) * clampTimelineZoom(zoomLevel));
    return Math.max(safeViewportWidth, zoomedWidth);
}

export function getTimelineVisualEndMs(clips: { startMs: number; durationMs: number }[]): number {
    return clips.reduce((max, clip) => Math.max(max, clip.startMs + clip.durationMs), 0);
}

/** 标尺刻度间隔（毫秒），保证刻度间隔像素不小于 64px。 */
export function getRulerTickStep(pxPerMs: number): number {
    const steps = [100, 250, 500, 1_000, 2_000, 5_000, 10_000, 15_000, 30_000, 60_000, 120_000, 300_000];
    const target = 64 / Math.max(pxPerMs, 1e-6);
    return steps.find((step) => step >= target) ?? steps[steps.length - 1];
}

/** 毫秒 → 标尺/播放头时间文案（mm:ss.d）。 */
export function formatTimelineTime(ms: number): string {
    const safeMs = Math.max(0, Math.round(ms));
    const totalSeconds = Math.floor(safeMs / 1_000);
    const minutes = Math.floor(totalSeconds / 60);
    const seconds = totalSeconds % 60;
    const tenths = Math.floor((safeMs % 1_000) / 100);
    return `${minutes.toString().padStart(2, "0")}:${seconds.toString().padStart(2, "0")}.${tenths}`;
}

export function resolveActiveVisualClip(
    clips: readonly TimelineClip[],
    tracks: readonly TimelineTrack[],
    timeMs: number,
): TimelineClip | null {
    const trackMap = new Map(tracks.map((track) => [track.id, track]));
    const candidates = clips
        .filter((clip) => {
            if (clip.kind !== "video" && clip.kind !== "image") return false;
            const track = trackMap.get(clip.trackId);
            if (track?.visible === false) return false;
            return timeMs >= clip.startMs && timeMs < clip.startMs + clip.durationMs;
        })
        .sort((a, b) => {
            const orderA = trackMap.get(a.trackId)?.order ?? 0;
            const orderB = trackMap.get(b.trackId)?.order ?? 0;
            if (orderA !== orderB) return orderA - orderB;
            return a.startMs - b.startMs;
        });
    return candidates[0] ?? null;
}
