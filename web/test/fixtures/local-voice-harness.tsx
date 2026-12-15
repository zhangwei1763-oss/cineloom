import React, { useState } from "react";
import { createRoot } from "react-dom/client";
import { App } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { CanvasAudioSettingsPopover } from "@/components/canvas/canvas-audio-settings-popover";
import { createModelChannel, defaultConfig } from "@/stores/use-config-store";
import { http } from "@/services/api/request";

const client = new QueryClient();
const model = "local-indextts::indextts-voice-clone";
const channel = createModelChannel({ id: "local-indextts", baseUrl: "http://127.0.0.1:18631/v1", models: ["indextts-voice-clone"] });
const voices = [{ id: "qVoice_A", name: "音色甲" }, { id: "qVoice_B", name: "音色乙" }];
Object.assign(http, {
    get: async () => ({ voices }),
    raw: async ({ url }: { url: string }) => {
        document.body.dataset.url = url;
        return { data: await (await fetch("/voice.wav")).blob() };
    },
});
const play = HTMLAudioElement.prototype.play;
HTMLAudioElement.prototype.play = async function () {
    await play.call(this);
    document.body.dataset.played = document.body.dataset.url;
};
function Fixture() {
    const [audioVoice, setVoice] = useState("deleted");
    return <CanvasAudioSettingsPopover placement="bottomLeft" config={{ ...defaultConfig, channels: [channel], model, audioModel: model, audioVoice }}
        onConfigChange={(_, value) => setVoice(value)} />;
}
createRoot(document.getElementById("root")!).render(<QueryClientProvider client={client}><App><Fixture /></App></QueryClientProvider>);
