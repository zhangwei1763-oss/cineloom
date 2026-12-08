import { useEffect, useMemo, useRef } from "react";

import {
    applyAudioPlaybackRate,
    normalizeCanvasAudioPlaybackRate,
    resolveCanvasAudioSource,
} from "@/services/canvas-audio-playback";

export type SyncedCanvasAudioTrack = {
    nodeId: string;
    title?: string;
    content: string;
    storageKey?: string;
    mimeType?: string;
    durationMs?: number;
    playbackRate?: number;
};

type ManagedAudioEntry = {
    track: SyncedCanvasAudioTrack;
    sourceKey: string;
    audio: HTMLAudioElement;
    url: string;
    ready: boolean;
};

const SYNC_DRIFT_TOLERANCE_SEC = 0.65;
const DRIFT_RESYNC_COOLDOWN_MS = 1500;

export function computeSyncedAudioTimeSec(videoTimeSec: number, playbackRate?: number): number {
    const safeVideoTime = Number.isFinite(videoTimeSec) && videoTimeSec > 0 ? videoTimeSec : 0;
    const rate = normalizeCanvasAudioPlaybackRate(playbackRate);
    return safeVideoTime * rate;
}

export function syncAudioElementToVideo(
    audio: HTMLAudioElement,
    video: HTMLVideoElement,
    playbackRate?: number,
    muted = false,
    options: { forceSeek?: boolean } = {},
) {
    const rate = applyAudioPlaybackRate(audio, playbackRate);
    audio.muted = muted;
    if (!muted && audio.volume === 0) audio.volume = 1;

    const targetTime = computeSyncedAudioTimeSec(video.currentTime, rate);
    const hasDuration = Number.isFinite(audio.duration) && audio.duration > 0;
    const pastAudioEnd = hasDuration && targetTime >= audio.duration - 0.05;

    if (video.paused || video.ended || pastAudioEnd) {
        if (!audio.paused) audio.pause();
        if (options.forceSeek || video.ended) {
            const clamped = hasDuration ? Math.min(targetTime, audio.duration) : targetTime;
            try {
                audio.currentTime = video.ended ? 0 : clamped;
            } catch {
                // Ignore seek before metadata is loaded.
            }
        }
        return;
    }

    const drift = Math.abs((audio.currentTime || 0) - targetTime);
    if (options.forceSeek || drift > SYNC_DRIFT_TOLERANCE_SEC) {
        try {
            audio.currentTime = hasDuration ? Math.min(targetTime, audio.duration) : targetTime;
        } catch {
            // Ignore seek before metadata is loaded.
        }
    }

    if (audio.paused) {
        void audio.play().catch(() => undefined);
    }
}

function trackSourceKey(track: SyncedCanvasAudioTrack): string {
    return `${track.content}::${track.storageKey || ""}::${track.mimeType || ""}`;
}

export function useSyncedCanvasVideoAudio(
    videoRef: { current: HTMLVideoElement | null },
    tracks: readonly SyncedCanvasAudioTrack[] | undefined,
    muted: boolean,
) {
    const entriesRef = useRef<Map<string, ManagedAudioEntry>>(new Map());
    const mutedRef = useRef(muted);
    mutedRef.current = muted;

    const normalizedTracks = useMemo(() => tracks ?? [], [tracks]);
    const tracksSignature = useMemo(
        () =>
            normalizedTracks
                .map((track) => `${track.nodeId}|${trackSourceKey(track)}|${normalizeCanvasAudioPlaybackRate(track.playbackRate)}`)
                .join("||"),
        [normalizedTracks],
    );

    useEffect(() => {
        if (typeof Audio === "undefined") return;
        let cancelled = false;
        const map = entriesRef.current;
        const activeIds = new Set(normalizedTracks.map((track) => track.nodeId));

        // Remove tracks that are no longer connected.
        for (const [nodeId, entry] of map.entries()) {
            if (!activeIds.has(nodeId)) {
                entry.audio.pause();
                entry.audio.removeAttribute("src");
                entry.audio.load();
                map.delete(nodeId);
            }
        }

        const video = videoRef.current;

        for (const track of normalizedTracks) {
            const key = trackSourceKey(track);
            const existing = map.get(track.nodeId);
            if (existing && existing.sourceKey === key) {
                existing.track = track;
                applyAudioPlaybackRate(existing.audio, track.playbackRate);
                if (video && existing.ready) {
                    syncAudioElementToVideo(existing.audio, video, track.playbackRate, mutedRef.current, { forceSeek: false });
                }
                continue;
            }

            if (existing) {
                existing.audio.pause();
                existing.audio.removeAttribute("src");
                existing.audio.load();
                map.delete(track.nodeId);
            }

            const audio = new Audio();
            audio.preload = "auto";
            applyAudioPlaybackRate(audio, track.playbackRate);
            audio.muted = mutedRef.current;

            const entry: ManagedAudioEntry = {
                track,
                sourceKey: key,
                audio,
                url: "",
                ready: false,
            };
            map.set(track.nodeId, entry);

            const handleInitialMetadata = () => {
                entry.ready = true;
                const currentVideo = videoRef.current;
                if (currentVideo && map.get(track.nodeId) === entry && !currentVideo.paused && !currentVideo.ended) {
                    syncAudioElementToVideo(entry.audio, currentVideo, entry.track.playbackRate, mutedRef.current, { forceSeek: true });
                }
            };
            audio.addEventListener("loadedmetadata", handleInitialMetadata, { once: true });

            void resolveCanvasAudioSource(track).then((url) => {
                if (cancelled || map.get(track.nodeId) !== entry || !url) return;
                entry.url = url;
                entry.audio.src = url;
                applyAudioPlaybackRate(entry.audio, entry.track.playbackRate);
                entry.audio.load();
            });
        }

        return () => {
            cancelled = true;
        };
    }, [normalizedTracks, tracksSignature, videoRef]);

    // Sync mute changes immediately.
    useEffect(() => {
        const video = videoRef.current;
        for (const entry of entriesRef.current.values()) {
            entry.audio.muted = muted;
            if (!muted && entry.audio.volume === 0) entry.audio.volume = 1;
            if (video && entry.ready && !video.paused && !video.ended) {
                syncAudioElementToVideo(entry.audio, video, entry.track.playbackRate, muted);
            }
        }
    }, [muted, videoRef]);

    // Attach video lifecycle event listeners.
    useEffect(() => {
        const video = videoRef.current;
        if (!video) return;

        let lastDriftSyncAt = 0;

        const syncAll = (forceSeek = false) => {
            if (!forceSeek) {
                const now = Date.now();
                if (now - lastDriftSyncAt < DRIFT_RESYNC_COOLDOWN_MS) return;
                lastDriftSyncAt = now;
            } else {
                lastDriftSyncAt = Date.now();
            }
            for (const entry of entriesRef.current.values()) {
                if (!entry.url && !entry.audio.src) continue;
                syncAudioElementToVideo(entry.audio, video, entry.track.playbackRate, mutedRef.current, { forceSeek });
            }
        };

        const handlePlay = () => syncAll(true);
        const handlePause = () => {
            for (const entry of entriesRef.current.values()) {
                if (!entry.audio.paused) entry.audio.pause();
            }
        };
        const handleSeeked = () => syncAll(true);
        const handleTimeUpdate = () => syncAll(false);
        const handleEnded = () => {
            for (const entry of entriesRef.current.values()) {
                if (!entry.audio.paused) entry.audio.pause();
                try {
                    entry.audio.currentTime = 0;
                } catch {
                    // Ignore reset before metadata is loaded.
                }
            }
        };

        video.addEventListener("play", handlePlay);
        video.addEventListener("pause", handlePause);
        video.addEventListener("waiting", handlePause);
        video.addEventListener("seeked", handleSeeked);
        video.addEventListener("timeupdate", handleTimeUpdate);
        video.addEventListener("ended", handleEnded);

        return () => {
            video.removeEventListener("play", handlePlay);
            video.removeEventListener("pause", handlePause);
            video.removeEventListener("waiting", handlePause);
            video.removeEventListener("seeked", handleSeeked);
            video.removeEventListener("timeupdate", handleTimeUpdate);
            video.removeEventListener("ended", handleEnded);
        };
    }, [videoRef, tracksSignature]);

    // Cleanup all audio elements on unmount.
    useEffect(() => {
        const map = entriesRef.current;
        return () => {
            for (const entry of map.values()) {
                entry.audio.pause();
                entry.audio.removeAttribute("src");
                entry.audio.load();
            }
            map.clear();
        };
    }, []);
}
