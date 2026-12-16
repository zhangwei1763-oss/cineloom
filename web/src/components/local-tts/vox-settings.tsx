import { App, Button, Checkbox, Input, Switch } from "antd";
import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { withChannels } from "@/lib/managed-beeftv-catalog";
import { createModelChannel, useConfigStore } from "@/stores/use-config-store";
import { http } from "@/services/api/request";
import { LOCAL_TTS_VOICES_QUERY_KEY, type LocalTTSVoice } from "@/services/api/local-tts";

const channelId = "cineloom-voxcpm2";
export function voxChannel() {
    const models = ["voxcpm2-quick", "voxcpm2-precise"];
    return createModelChannel({
        id: channelId,
        name: "VoxCPM2 · 云端配音",
        enabled: true,
        baseUrl: "https://openbmb-voxcpm-demo.hf.space/gradio_api",
        models,
        concurrencyLimit: 1,
        modelProfiles: models.map((model, i) => ({
            model,
            displayName: i ? "VoxCPM2 · 精准克隆" : "VoxCPM2 · 快速克隆",
            capability: "audio",
            protocol: "openai-audio",
            authType: "none",
            capabilityConfig: { version: 1, audio: { operations: ["synthesize"], formats: ["wav"], defaultFormat: "wav", speedMin: 0.75, speedMax: 1.5 } },
        })),
    });
}

export function VoxSettings() {
    const enabled = useConfigStore((s) => s.config.channels.some((c) => c.id === channelId && c.enabled !== false));
    const [busy, setBusy] = useState(false);
    const [status, setStatus] = useState<{ ok: boolean; text: string } | null>(null);
    const { message } = App.useApp();
    async function check() {
        setBusy(true);
        setStatus(null);
        try {
            await http.post("/local-tts/vox/check", {}, { timeout: 18000 });
            const text = "连接成功：VoxCPM2 接口可用，未提交合成任务";
            setStatus({ ok: true, text });
            message.success(text);
        } catch (e) {
            const text = `连接失败：${e instanceof Error ? e.message : "检查失败"}`;
            setStatus({ ok: false, text });
            message.error(text);
        } finally {
            setBusy(false);
        }
    }
    function toggle(on: boolean) {
        const { config, replaceConfig } = useConfigStore.getState();
        const channels = config.channels.filter((c) => c.id !== channelId);
        if (on) channels.push(voxChannel());
        replaceConfig(withChannels(config, channels));
    }
    return (
        <div className="account-setting-row">
            <div>
                <h3>VoxCPM2 · 云端声音克隆</h3>
                <p>Hugging Face 公开演示服务，可能排队或限额。启用后请在音色库单独授权，再在画布选择快速或精准模型。关闭不取消已提交的任务。</p>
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
            <Button loading={busy} onClick={check}>
                检查连接
            </Button>
            <Switch aria-label="启用 VoxCPM2" checked={enabled} onChange={toggle} />
        </div>
    );
}

export function VoxPermission({ voice }: { voice: LocalTTSVoice }) {
    const [open, setOpen] = useState(false);
    const [prompt, setPrompt] = useState("");
    const [allowed, setAllowed] = useState(false);
    const [busy, setBusy] = useState(false);
    const { message } = App.useApp();
    const client = useQueryClient();
    async function save() {
        setBusy(true);
        try {
            await http.patch("/local-tts/voices/" + encodeURIComponent(voice.id) + "/vox", { allowed, promptText: prompt.trim() });
            await client.invalidateQueries({ queryKey: LOCAL_TTS_VOICES_QUERY_KEY });
            setOpen(false);
            message.success(allowed ? "云端授权已保存" : "仅限本机使用");
        } catch (e) {
            message.error(e instanceof Error ? e.message : "保存失败");
        } finally {
            setBusy(false);
        }
    }
    return (
        <div className="mt-1 text-xs">
            <Button
                size="small"
                type="link"
                onClick={() => {
                    setPrompt(voice.promptText || "");
                    setAllowed(Boolean(voice.cloudDigest));
                    setOpen(!open);
                }}
            >
                {voice.cloudDigest ? "VoxCPM2 已授权 · 修改或撤销" : "VoxCPM2 云端授权"}
            </Button>
            {open && (
                <div className="space-y-2">
                    <p>请选择 3–10 秒独白。精准模式请逐字核对原文；快速模式不发送原文。</p>
                    <Input.TextArea rows={2} maxLength={500} placeholder="参考录音原文（精准模式必填）" value={prompt} onChange={(e) => setPrompt(e.target.value)} />
                    <Checkbox checked={allowed} onChange={(e) => setAllowed(e.target.checked)}>
                        我有权克隆此音色，并同意使用 VoxCPM2 时将参考录音、参考原文及配音文案发送至 Hugging Face 公开演示服务。
                    </Checkbox>
                    <Button size="small" loading={busy} onClick={save}>
                        {allowed ? "保存云端授权" : "保存为仅本机"}
                    </Button>
                </div>
            )}
        </div>
    );
}
