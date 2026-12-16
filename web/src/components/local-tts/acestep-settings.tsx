import { App, Button, Input, Switch } from "antd";
import { useState } from "react";
import { withChannels } from "@/lib/managed-beeftv-catalog";
import { createModelChannel, useConfigStore } from "@/stores/use-config-store";
import { http } from "@/services/api/request";

export const ACESTEP_CHANNEL_ID = "cineloom-acestep";

export function aceStepChannel(token = "") {
    const models = ["acestep-v15-turbo", "acestep-v15-thinking"];
    return createModelChannel({
        id: ACESTEP_CHANNEL_ID,
        name: "ACE-Step 1.5 · 云端 BGM",
        enabled: true,
        baseUrl: "https://ace-music-ace-step-v1-5.hf.space/gradio_api",
        apiKey: token.trim(),
        models,
        concurrencyLimit: 1,
        modelProfiles: models.map((model, i) => ({
            model,
            displayName: i ? "ACE-Step 1.5 · 精致编曲" : "ACE-Step 1.5 · 快速纯音乐",
            capability: "audio",
            protocol: "openai-audio",
            authType: "none",
            capabilityConfig: { version: 1, audio: { operations: ["synthesize"], formats: ["mp3", "wav"], defaultFormat: "mp3" } },
        })),
    });
}

export function AceStepSettings() {
    const existing = useConfigStore((s) => s.config.channels.find((c) => c.id === ACESTEP_CHANNEL_ID));
    const enabled = Boolean(existing && existing.enabled !== false);
    const [token, setToken] = useState(() => existing?.apiKey || "");
    const [busy, setBusy] = useState(false);
    const [status, setStatus] = useState<{ ok: boolean; text: string } | null>(null);
    const { message } = App.useApp();

    function applyChannel(on: boolean, nextToken = token) {
        const { config, replaceConfig } = useConfigStore.getState();
        const channels = config.channels.filter((c) => c.id !== ACESTEP_CHANNEL_ID);
        if (on) channels.push(aceStepChannel(nextToken));
        replaceConfig(withChannels(config, channels));
    }

    async function check() {
        setBusy(true);
        setStatus(null);
        try {
            await http.post("/local-tts/acestep/check", { token: token.trim() }, { timeout: 22000 });
            const text = "接口可达，未检测到模型初始化异常。未实测生成或验证剩余额度。";
            setStatus({ ok: true, text });
            message.success(text);
        } catch (e) {
            const text = `服务检查失败：${e instanceof Error ? e.message : "检查失败"}`;
            setStatus({ ok: false, text });
            message.error(text);
        } finally {
            setBusy(false);
        }
    }

    return (
        <div className="account-setting-row">
            <div className="space-y-2">
                <div>
                    <h3>ACE-Step 1.5 · 云端免费 BGM</h3>
                    <p>Hugging Face 公开纯音乐生成服务，适合古风/氛围配乐。如遇免费 ZeroGPU 额度不足，可填写免费 Hugging Face Token（hf_...）提升额度。</p>
                    {status ? (
                        <p
                            role="status"
                            className="mt-1.5 text-xs font-medium"
                            style={{ color: status.ok ? "#22c55e" : "#ef4444" }}
                        >
                            {status.ok ? "● " : "✕ "}
                            {status.text}
                        </p>
                    ) : null}
                </div>
                <div className="flex max-w-md items-center gap-2">
                    <Input.Password
                        size="small"
                        placeholder="Hugging Face Token（可选，hf_...）"
                        value={token}
                        onChange={(e) => setToken(e.target.value)}
                        onBlur={() => {
                            if (enabled && token.trim() !== (existing?.apiKey || "").trim()) {
                                applyChannel(true, token);
                            }
                        }}
                    />
                    {enabled && token.trim() !== (existing?.apiKey || "").trim() ? (
                        <Button
                            size="small"
                            onClick={() => {
                                applyChannel(true, token);
                                message.success("Hugging Face Token 已保存");
                            }}
                        >
                            保存 Token
                        </Button>
                    ) : null}
                </div>
            </div>
            <Button loading={busy} onClick={check}>
                检查连接
            </Button>
            <Switch aria-label="启用 ACE-Step 1.5" checked={enabled} onChange={(on) => applyChannel(on, token)} />
        </div>
    );
}
