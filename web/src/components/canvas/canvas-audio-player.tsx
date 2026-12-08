import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { AlertCircle, Gauge, LoaderCircle, Pause, Play } from "lucide-react";

import type { CanvasTheme } from "@/lib/canvas-theme";
import { useCanvasNodeActions } from "./canvas-node-action-context";
import {
    CANVAS_AUDIO_PLAYBACK_RATES,
    getCanvasAudioPlaybackSnapshot,
    normalizeCanvasAudioPlaybackRate,
    seekCanvasAudio,
    setCanvasAudioPlaybackRate,
    stopCanvasAudio,
    subscribeCanvasAudioNode,
    toggleCanvasAudio,
} from "@/services/canvas-audio-playback";
import type { CanvasNodeData } from "@/types/canvas";

type CanvasAudioPlayerProps = {
    node: CanvasNodeData;
    theme: CanvasTheme;
};

export function computeEffectiveAudioDurationSec(durationMs: number, playbackRate?: number): number {
    if (!Number.isFinite(durationMs) || durationMs <= 0) return 0;
    const rate = normalizeCanvasAudioPlaybackRate(playbackRate);
    return Math.round((durationMs / 1000 / rate) * 10) / 10;
}

export function computePlaybackRateFromTargetDuration(durationMs: number, targetDurationSec: number): number | null {
    if (!Number.isFinite(durationMs) || durationMs <= 0 || !Number.isFinite(targetDurationSec) || targetDurationSec <= 0) {
        return null;
    }
    return normalizeCanvasAudioPlaybackRate((durationMs / 1000) / targetDurationSec);
}

export function CanvasAudioPlayer({ node, theme }: CanvasAudioPlayerProps) {
    const { updateMetadata } = useCanvasNodeActions();
    const subscribe = useCallback((listener: () => void) => subscribeCanvasAudioNode(node.id, listener), [node.id]);
    const getSnapshot = useCallback(() => getCanvasAudioPlaybackSnapshot(node.id), [node.id]);
    const snapshot = useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
    const playbackRate = normalizeCanvasAudioPlaybackRate(node.metadata?.playbackRate);
    const [speedMenuOpen, setSpeedMenuOpen] = useState(false);
    const [durationDraft, setDurationDraft] = useState("");
    const [editingDuration, setEditingDuration] = useState(false);
    const source = useMemo(
        () => ({
            nodeId: node.id,
            content: node.metadata?.content || "",
            storageKey: node.metadata?.storageKey,
            mimeType: node.metadata?.mimeType,
            durationMs: node.metadata?.durationMs,
            playbackRate,
        }),
        [node.id, node.metadata?.content, node.metadata?.durationMs, node.metadata?.mimeType, node.metadata?.storageKey, playbackRate],
    );
    const waveform = useMemo(() => createStableWaveform(node.id), [node.id]);
    const syncedDurationRef = useRef(0);
    const durationMs = snapshot.durationMs || node.metadata?.durationMs || 0;
    const effectiveDurationSec = computeEffectiveAudioDurationSec(durationMs, playbackRate);
    const progress = durationMs > 0 ? Math.min(1, Math.max(0, snapshot.currentTimeMs / durationMs)) : 0;

    useEffect(() => {
        setCanvasAudioPlaybackRate(node.id, playbackRate);
    }, [node.id, playbackRate]);

    useEffect(() => {
        if (editingDuration) return;
        setDurationDraft(effectiveDurationSec > 0 ? formatDurationSecInput(effectiveDurationSec) : "");
    }, [editingDuration, effectiveDurationSec]);

    useEffect(() => {
        if (!snapshot.durationMs || snapshot.durationMs === node.metadata?.durationMs || syncedDurationRef.current === snapshot.durationMs) return;
        syncedDurationRef.current = snapshot.durationMs;
        updateMetadata?.(node.id, { durationMs: snapshot.durationMs });
    }, [node.id, node.metadata?.durationMs, snapshot.durationMs, updateMetadata]);

    useEffect(() => () => stopCanvasAudio(node.id), [node.id]);

    const stopCanvasEvent = (event: React.SyntheticEvent) => event.stopPropagation();
    const togglePlayback = () => {
        void toggleCanvasAudio(source);
    };
    const seek = (event: React.ChangeEvent<HTMLInputElement>) => {
        seekCanvasAudio(node.id, Number(event.target.value), source);
    };
    const handleSelectSpeed = (rate: number) => {
        const normalized = normalizeCanvasAudioPlaybackRate(rate);
        setCanvasAudioPlaybackRate(node.id, normalized);
        updateMetadata?.(node.id, { playbackRate: normalized });
        const nextDurationSec = computeEffectiveAudioDurationSec(durationMs, normalized);
        if (nextDurationSec > 0) setDurationDraft(formatDurationSecInput(nextDurationSec));
        setSpeedMenuOpen(false);
    };
    const commitTargetDuration = () => {
        setEditingDuration(false);
        const parsed = Number.parseFloat(durationDraft.trim());
        const nextRate = computePlaybackRateFromTargetDuration(durationMs, parsed);
        if (nextRate === null) {
            setDurationDraft(effectiveDurationSec > 0 ? formatDurationSecInput(effectiveDurationSec) : "");
            return;
        }
        setCanvasAudioPlaybackRate(node.id, nextRate);
        updateMetadata?.(node.id, { playbackRate: nextRate });
        const syncedSec = computeEffectiveAudioDurationSec(durationMs, nextRate);
        setDurationDraft(syncedSec > 0 ? formatDurationSecInput(syncedSec) : "");
    };
    const label = node.title || "音频";
    const isPlaying = snapshot.phase === "playing";
    const isLoading = snapshot.phase === "loading";
    const isError = snapshot.phase === "error";
    const speedLabel = formatPlaybackRate(playbackRate);
    const speedChanged = Math.abs(playbackRate - 1) > 0.001;

    return (
        <div role="group" aria-label={`${label}播放控件`} className="flex h-full w-full min-w-0 flex-col justify-center gap-2.5 px-4" style={{ color: theme.node.text }}>
            <div className="flex min-w-0 items-center gap-3">
                <button
                    type="button"
                    aria-label={isPlaying ? `暂停${label}` : `播放${label}`}
                    className="grid size-10 shrink-0 place-items-center rounded-full border transition-colors disabled:cursor-not-allowed disabled:opacity-45"
                    style={{ borderColor: `${theme.node.activeStroke}80`, background: `${theme.node.activeStroke}18`, color: theme.node.activeStroke }}
                    disabled={isLoading || (!source.content && !source.storageKey)}
                    onPointerDown={stopCanvasEvent}
                    onMouseDown={stopCanvasEvent}
                    onClick={(event) => {
                        event.stopPropagation();
                        togglePlayback();
                    }}
                >
                    {isLoading ? <LoaderCircle className="size-4 animate-spin" aria-hidden="true" /> : isPlaying ? <Pause className="size-4" aria-hidden="true" /> : <Play className="ml-0.5 size-4" aria-hidden="true" />}
                </button>
                <div className="relative min-w-0 flex-1">
                    <div className="relative mb-1 flex items-center justify-between gap-2 text-[var(--fs-label)] tabular-nums" style={{ color: theme.node.muted }}>
                        <span className="shrink-0">{formatAudioTime(snapshot.currentTimeMs)}/{durationMs ? formatAudioTime(durationMs) : "--:--"}</span>
                        <div
                            className="flex shrink-0 items-center gap-1"
                            onPointerDown={stopCanvasEvent}
                            onMouseDown={stopCanvasEvent}
                            onClick={stopCanvasEvent}
                        >
                            <button
                                type="button"
                                aria-label={`${label}变速设置，当前 ${speedLabel}`}
                                aria-expanded={speedMenuOpen}
                                title="设置音频播放倍速"
                                className="inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-medium leading-none transition-colors"
                                style={{
                                    borderColor: speedChanged || speedMenuOpen ? `${theme.node.activeStroke}99` : `${theme.node.stroke}`,
                                    background: speedChanged || speedMenuOpen ? `${theme.node.activeStroke}20` : "transparent",
                                    color: speedChanged || speedMenuOpen ? theme.node.activeStroke : theme.node.text,
                                }}
                                onClick={(event) => {
                                    event.stopPropagation();
                                    setSpeedMenuOpen((open) => !open);
                                }}
                            >
                                <Gauge className="size-3 shrink-0" aria-hidden="true" />
                                <span>{speedLabel}</span>
                            </button>
                            <label
                                className="inline-flex items-center gap-0.5 rounded-full border px-1.5 py-0.5 text-[11px] leading-none"
                                title="输入变速后目标总时长（秒）"
                                style={{
                                    borderColor: editingDuration ? `${theme.node.activeStroke}99` : `${theme.node.stroke}`,
                                    background: editingDuration ? `${theme.node.activeStroke}14` : "transparent",
                                    color: theme.node.text,
                                }}
                            >
                                <input
                                    type="text"
                                    inputMode="decimal"
                                    aria-label={`${label}变速后目标时长（秒）`}
                                    value={durationDraft}
                                    placeholder="--"
                                    disabled={!durationMs}
                                    className="w-9 bg-transparent text-right text-[11px] font-medium tabular-nums outline-none disabled:cursor-not-allowed disabled:opacity-45"
                                    style={{ color: theme.node.text }}
                                    onFocus={() => setEditingDuration(true)}
                                    onChange={(event) => setDurationDraft(event.target.value)}
                                    onBlur={commitTargetDuration}
                                    onKeyDown={(event) => {
                                        event.stopPropagation();
                                        if (event.key === "Enter") {
                                            event.currentTarget.blur();
                                        } else if (event.key === "Escape") {
                                            setEditingDuration(false);
                                            setDurationDraft(effectiveDurationSec > 0 ? formatDurationSecInput(effectiveDurationSec) : "");
                                            event.currentTarget.blur();
                                        }
                                    }}
                                />
                                <span className="text-[10px] opacity-70">s</span>
                            </label>
                        </div>
                    </div>
                    <input
                        type="range"
                        min={0}
                        max={Math.max(1, durationMs)}
                        step={1}
                        value={Math.min(Math.max(0, snapshot.currentTimeMs), Math.max(1, durationMs))}
                        aria-label={`${label}播放进度`}
                        className="h-3 w-full cursor-pointer accent-[var(--canvas-accent)]"
                        style={{ accentColor: theme.node.activeStroke }}
                        disabled={!durationMs || isError}
                        onPointerDown={stopCanvasEvent}
                        onMouseDown={stopCanvasEvent}
                        onClick={stopCanvasEvent}
                        onWheel={stopCanvasEvent}
                        onChange={seek}
                    />
                </div>
            </div>

            {speedMenuOpen ? (
                <div
                    role="group"
                    aria-label={`${label}倍速选项`}
                    className="flex flex-wrap items-center gap-1"
                    onPointerDown={stopCanvasEvent}
                    onMouseDown={stopCanvasEvent}
                    onClick={stopCanvasEvent}
                >
                    {CANVAS_AUDIO_PLAYBACK_RATES.map((rate) => {
                        const active = Math.abs(playbackRate - rate) < 0.001;
                        return (
                            <button
                                key={rate}
                                type="button"
                                aria-pressed={active}
                                className="rounded-full border px-2 py-0.5 text-[11px] font-medium leading-tight tabular-nums transition-colors"
                                style={{
                                    borderColor: active ? theme.node.activeStroke : theme.node.stroke,
                                    background: active ? `${theme.node.activeStroke}24` : "transparent",
                                    color: active ? theme.node.activeStroke : theme.node.muted,
                                }}
                                onClick={(event) => {
                                    event.stopPropagation();
                                    handleSelectSpeed(rate);
                                }}
                            >
                                {formatPlaybackRate(rate)}
                            </button>
                        );
                    })}
                </div>
            ) : (
                <div className="flex h-8 min-w-0 items-center gap-1 overflow-hidden" aria-hidden="true">
                    {waveform.map((height, index) => (
                        <span
                            key={`${node.id}-${index}`}
                            className="min-w-0 flex-1 rounded-full transition-opacity duration-150"
                            style={{ height: `${Math.max(18, Math.round(height * 100))}%`, background: theme.node.activeStroke, opacity: index / waveform.length <= progress ? 0.9 : 0.22 }}
                        />
                    ))}
                </div>
            )}

            {isError ? (
                <div role="status" className="flex min-w-0 items-center gap-1.5 truncate text-[var(--fs-tiny)]" style={{ color: theme.accent.danger || theme.node.muted }}>
                    <AlertCircle className="size-3.5 shrink-0" aria-hidden="true" />
                    <span className="truncate">{snapshot.error || "音频播放失败"}</span>
                </div>
            ) : null}
        </div>
    );
}

function createStableWaveform(nodeId: string) {
    let seed = 2166136261;
    for (let index = 0; index < nodeId.length; index += 1) {
        seed ^= nodeId.charCodeAt(index);
        seed = Math.imul(seed, 16777619);
    }
    return Array.from({ length: 36 }, (_, index) => {
        seed = Math.imul(seed ^ index, 16777619);
        const normalized = ((seed >>> 0) % 100) / 100;
        return 0.28 + normalized * 0.62;
    });
}

function formatDurationSecInput(seconds: number) {
    if (!Number.isFinite(seconds) || seconds <= 0) return "";
    return Number.isInteger(seconds) ? String(seconds) : seconds.toFixed(1).replace(/\.0$/, "");
}

function formatPlaybackRate(rate: number) {
    const normalized = normalizeCanvasAudioPlaybackRate(rate);
    return `${Number.isInteger(normalized) ? normalized : normalized.toString()}x`;
}

function formatAudioTime(timeMs: number) {
    const totalSeconds = Math.max(0, Math.floor(timeMs / 1000));
    const minutes = Math.floor(totalSeconds / 60);
    const seconds = totalSeconds % 60;
    return `${minutes}:${seconds.toString().padStart(2, "0")}`;
}
