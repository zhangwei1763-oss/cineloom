import { expect, test } from "bun:test";
import { voxChannel } from "@/components/local-tts/vox-settings";
import { withChannels } from "@/lib/managed-beeftv-catalog";
import { buildGenerationConfig } from "@/lib/canvas/canvas-generation-config";
import { backendProviderConfig } from "@/services/api/generation-task";
import { channelHasGenerationCredential, defaultConfig } from "@/stores/use-config-store";
import { CanvasNodeType } from "@/types/canvas";
test("VoxCPM2 models retain local voice IDs without external credentials", () => {
    const channel = voxChannel();
    for (const name of channel.models) {
        const model = channel.id + "::" + name;
        const config = withChannels({ ...defaultConfig, audioModel: model }, [channel]);
        expect(channelHasGenerationCredential(channel, model)).toBe(true);
        expect(config.audioModels).toContain(model);
        const request = backendProviderConfig(buildGenerationConfig(config, { id: "abc", title: "配音", type: CanvasNodeType.Audio, position: { x: 0, y: 0 }, width: 320, height: 120, metadata: { model, audioVoice: "qCustom_ID" } }, "audio"));
        expect(request.baseUrl).toBe("https://openbmb-voxcpm-demo.hf.space/gradio_api");
        expect(request.audioVoice).toBe("qCustom_ID");
        expect(request.model).toBe(name);
    }
});
