import { afterEach, describe, expect, test } from "bun:test";

import {
    VOICE_PREVIEW_SAMPLE_PHRASE,
    getPlayingAudioVoiceId,
    getVoicePreviewProfile,
    previewAudioVoice,
    stopAudioVoicePreview,
} from "@/lib/voice-preview-player";

describe("voice-preview-player", () => {
    const originalSpeechSynthesis = (globalThis as Record<string, unknown>).speechSynthesis;
    const originalUtterance = (globalThis as Record<string, unknown>).SpeechSynthesisUtterance;

    afterEach(() => {
        stopAudioVoicePreview();
        if (originalSpeechSynthesis === undefined) {
            delete (globalThis as Record<string, unknown>).speechSynthesis;
        } else {
            (globalThis as Record<string, unknown>).speechSynthesis = originalSpeechSynthesis;
        }
        if (originalUtterance === undefined) {
            delete (globalThis as Record<string, unknown>).SpeechSynthesisUtterance;
        } else {
            (globalThis as Record<string, unknown>).SpeechSynthesisUtterance = originalUtterance;
        }
    });

    test("returns distinct pitch/rate/frequency profiles for preset and custom voices", () => {
        const alloy = getVoicePreviewProfile("alloy");
        const onyx = getVoicePreviewProfile("onyx");
        const nova = getVoicePreviewProfile("nova");
        const customA = getVoicePreviewProfile("custom-narrator-1");
        const customB = getVoicePreviewProfile("custom-narrator-2");

        expect(alloy.sampleText).toBe(VOICE_PREVIEW_SAMPLE_PHRASE);
        expect(alloy.pitch).not.toBe(onyx.pitch);
        expect(nova.pitch).toBeGreaterThan(onyx.pitch);
        expect(customA.pitch !== customB.pitch || customA.frequencyHz !== customB.frequencyHz).toBe(true);
    });

    test("plays via speechSynthesis, switches single-instance voice, and toggles off on second click", async () => {
        const spoken: Array<{ text: string; lang: string; pitch: number; rate: number; onend: (() => void) | null }> = [];
        let cancelCount = 0;

        class MockUtterance {
            text: string;
            lang = "";
            pitch = 1;
            rate = 1;
            voice: unknown = null;
            onend: (() => void) | null = null;
            onerror: (() => void) | null = null;
            constructor(text: string) {
                this.text = text;
            }
        }

        (globalThis as Record<string, unknown>).SpeechSynthesisUtterance = MockUtterance;
        (globalThis as Record<string, unknown>).speechSynthesis = {
            cancel: () => {
                cancelCount += 1;
            },
            getVoices: () => [{ lang: "zh-CN", name: "Tingting" }],
            speak: (utterance: MockUtterance) => {
                spoken.push(utterance);
            },
        };

        const statesA: Array<string | null> = [];
        await previewAudioVoice("alloy", (state) => statesA.push(state));
        expect(getPlayingAudioVoiceId()).toBe("alloy");
        expect(statesA).toEqual(["alloy"]);
        expect(spoken).toHaveLength(1);
        expect(spoken[0]?.text).toBe(VOICE_PREVIEW_SAMPLE_PHRASE);
        expect(spoken[0]?.lang).toBe("zh-CN");

        // Switching to another voice stops the previous one first.
        const statesB: Array<string | null> = [];
        await previewAudioVoice("nova", (state) => statesB.push(state), { speed: 1.25 });
        expect(statesA).toEqual(["alloy", null]);
        expect(statesB).toEqual(["nova"]);
        expect(getPlayingAudioVoiceId()).toBe("nova");
        expect(spoken).toHaveLength(2);
        expect(cancelCount).toBeGreaterThanOrEqual(2);

        // Clicking preview on the currently playing voice stops it immediately.
        await previewAudioVoice("nova", (state) => statesB.push(state));
        expect(getPlayingAudioVoiceId()).toBeNull();
        expect(statesB.at(-1)).toBeNull();
    });

    test("falls back cleanly when speechSynthesis is unavailable and auto-stops after completion", async () => {
        delete (globalThis as Record<string, unknown>).speechSynthesis;
        delete (globalThis as Record<string, unknown>).SpeechSynthesisUtterance;

        const states: Array<string | null> = [];
        await previewAudioVoice("coral", (state) => states.push(state), { durationMs: 80 });
        expect(getPlayingAudioVoiceId()).toBe("coral");
        expect(states).toEqual(["coral"]);

        await new Promise((resolve) => setTimeout(resolve, 110));
        expect(getPlayingAudioVoiceId()).toBeNull();
        expect(states).toEqual(["coral", null]);
    });

    test("plays authentic local audio blob via Audio element, respects speed, and revokes object URL on end", async () => {
        const originalAudio = (globalThis as Record<string, unknown>).Audio;
        const originalCreateObjectURL = URL.createObjectURL;
        const originalRevokeObjectURL = URL.revokeObjectURL;

        const revoked: string[] = [];
        let createdInstance: { src: string; playbackRate: number; onended: (() => void) | null; paused: boolean } | null = null;
        URL.createObjectURL = () => "blob:local-voice-1";
        URL.revokeObjectURL = (url: string) => {
            revoked.push(url);
        };
        class MockAudio {
            src: string;
            playbackRate = 1;
            onended: (() => void) | null = null;
            onerror: (() => void) | null = null;
            paused = false;
            constructor(src: string) {
                this.src = src;
                createdInstance = this;
            }
            async play() {}
            pause() {
                this.paused = true;
            }
            removeAttribute() {}
            load() {}
        }
        (globalThis as Record<string, unknown>).Audio = MockAudio;

        try {
            const states: Array<string | null> = [];
            await previewAudioVoice("01", (state) => states.push(state), {
                speed: 1.25,
                noFallback: true,
                loadAudioBlob: async () => new Blob([new Uint8Array([82, 73, 70, 70])], { type: "audio/wav" }),
            });
            expect(getPlayingAudioVoiceId()).toBe("01");
            expect(createdInstance?.src).toBe("blob:local-voice-1");
            expect(createdInstance?.playbackRate).toBe(1.25);

            createdInstance?.onended?.();
            expect(getPlayingAudioVoiceId()).toBeNull();
            expect(states).toEqual(["01", null]);
            expect(revoked).toEqual(["blob:local-voice-1"]);
        } finally {
            (globalThis as Record<string, unknown>).Audio = originalAudio;
            URL.createObjectURL = originalCreateObjectURL;
            URL.revokeObjectURL = originalRevokeObjectURL;
        }
    });

    test("aborts stale local audio blob load on rapid switch and never falls back to speech when noFallback is set", async () => {
        let aborted = false;
        let reportedError: Error | null = null;
        const pending = previewAudioVoice("v_slow", undefined, {
            noFallback: true,
            loadAudioBlob: (signal) =>
                new Promise((_resolve, reject) => {
                    signal.addEventListener("abort", () => {
                        aborted = true;
                        reject(new DOMException("aborted", "AbortError"));
                    });
                }),
            onError: (err) => {
                reportedError = err;
            },
        });
        // Immediately stop before load finishes.
        stopAudioVoicePreview();
        await pending;
        expect(aborted).toBe(true);
        expect(reportedError).toBeNull();
        expect(getPlayingAudioVoiceId()).toBeNull();
    });
});
