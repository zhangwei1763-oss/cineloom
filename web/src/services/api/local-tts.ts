import { http } from "@/services/api/request";
import { channelModelProfile, modelOptionName, resolveModelChannel, type AiConfig } from "@/stores/use-config-store";

export const LOCAL_TTS_VOICES_QUERY_KEY = ["local-tts-voices"] as const;

export type LocalTTSVoice = {
    id: string;
    name: string;
    fileName?: string;
    durationMs: number;
    sizeBytes: number;
    createdAt: string;
    previewUrl: string;
};

export type LocalTTSVoicesResponse = {
    voices: LocalTTSVoice[];
    voicesDir: string;
};

export function isLocalIndexTTSChannelModel(config: AiConfig | undefined, model: string): boolean {
    if (!config?.channels?.length) return false;
    const channel = resolveModelChannel(config, model);
    if (!channel) return false;
    const bareModel = modelOptionName(model);
    const profile = channelModelProfile(channel, bareModel);
    if (profile?.protocol === "indextts-local-speech") {
        return true;
    }
    const baseUrl = String(channel.baseUrl || "").trim().toLowerCase();
    const isLoopback = baseUrl.startsWith("http://127.0.0.1:") || baseUrl.startsWith("http://localhost:");
    return isLoopback && (channel.id === "local-indextts" || bareModel.toLowerCase() === "indextts-voice-clone");
}

export function listLocalTTSVoices(signal?: AbortSignal): Promise<LocalTTSVoicesResponse> {
    return http.get<LocalTTSVoicesResponse>("/local-tts/voices", { signal });
}

export async function importLocalTTSVoice(name: string, file: File): Promise<LocalTTSVoice> {
    const form = new FormData();
    form.append("name", name.trim());
    form.append("file", file);
    const result = await http.post<{ voice: LocalTTSVoice }>("/local-tts/voices", form, { timeout: 45_000 });
    return result.voice;
}

export async function renameLocalTTSVoice(id: string, name: string): Promise<LocalTTSVoice> {
    const result = await http.patch<{ voice: LocalTTSVoice }>(`/local-tts/voices/${encodeURIComponent(id)}`, {
        name: name.trim(),
    });
    return result.voice;
}

export async function deleteLocalTTSVoice(id: string): Promise<void> {
    await http.delete<{ deleted: boolean }>(`/local-tts/voices/${encodeURIComponent(id)}`);
}

export async function fetchLocalTTSVoiceBlob(id: string, signal?: AbortSignal): Promise<Blob> {
    const response = await http.raw<Blob>({
        method: "get",
        url: `/local-tts/voices/${encodeURIComponent(id)}/audio`,
        responseType: "blob",
        timeout: 15_000,
        signal,
    });
    const blob = response.data;
    if (!(blob instanceof Blob) || blob.size === 0) {
        throw new Error("未读取到有效的参考音色音频");
    }
    return blob;
}
