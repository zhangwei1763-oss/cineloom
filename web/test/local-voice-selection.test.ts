import { expect, test } from "bun:test";
import { buildGenerationConfig } from "@/lib/canvas/canvas-generation-config";
import { backendProviderConfig } from "@/services/api/generation-task";
import { createModelChannel, defaultConfig } from "@/stores/use-config-store";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import { normalizeAudioVoiceValue } from "@/lib/audio-generation";

test("IndexTTS2 keeps library IDs through node rendering and generation", () => {
    const model = "local-indextts::indextts-voice-clone";
    const channel = createModelChannel({
        id: "local-indextts", baseUrl: "http://127.0.0.1:18631/v1", models: ["indextts-voice-clone"],
        modelProfiles: [{ model: "indextts-voice-clone", capability: "audio", protocol: "indextts-local-speech" }],
    });
    const config = { ...defaultConfig, channels: [channel], audioModel: model, audioVoice: "alloy" };
    for (const id of ["qMixed_Ab", "qSecondID", "01"]) {
        const node: CanvasNodeData = { id: "a", title: "配音", type: CanvasNodeType.Audio, position: { x: 0, y: 0 },
            width: 320, height: 120, metadata: { model, audioVoice: id, audioSpeed:"2",audioInstructions: JSON.stringify({lang:"ES",target:4}) } };
        const result = buildGenerationConfig(config, node, "audio");
        expect(result.audioVoice).toBe(id);
        expect(Number(result.audioSpeed)).toBe(2);
        expect(backendProviderConfig(result).audioInstructions).toBe(node.metadata?.audioInstructions);
        expect(backendProviderConfig(result).audioVoice).toBe(id);
        expect(normalizeAudioVoiceValue(id, "gpt-4o-mini-tts")).toBe("alloy");
    }
});
