import { useQuery } from "@tanstack/react-query";
import { App } from "antd";
import { FolderPlus, Square, Volume2 } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";

import { IndexVoiceControls } from "@/components/local-tts/index-voice-controls";
import { ImageSettingsTheme } from "@/components/image-settings-panel";
import { LocalVoiceLibraryModal } from "@/components/local-tts/local-voice-library-modal";
import {
    audioPitchLabel,
    audioSpeedLabel,
    audioVolumeLabel,
    normalizeAudioFormatValue,
    normalizeAudioPitchValue,
    normalizeAudioSpeedValue,
    normalizeAudioVolumeValue,
    normalizeAudioVoiceValue,
} from "@/lib/audio-generation";
import { type CanvasTheme } from "@/lib/canvas-theme";
import { resolvedAudioSpeechProfile } from "@/lib/model-selection";
import { getPlayingAudioVoiceId, previewAudioVoice, stopAudioVoicePreview } from "@/lib/voice-preview-player";
import {
    fetchLocalTTSVoiceBlob,
    listLocalTTSVoices,
    LOCAL_TTS_VOICES_QUERY_KEY,
} from "@/services/api/local-tts";
import type { AiConfig } from "@/stores/use-config-store";

export { resolvedAudioSpeechProfile };

type AudioSettingKey = "audioVoice" | "audioFormat" | "audioSpeed" | "audioPitch" | "audioVolume" | "audioInstructions";

type AudioSettingsPanelProps = {
    config: AiConfig;
    onConfigChange: (key: AudioSettingKey, value: string) => void;
    theme: CanvasTheme;
    showTitle?: boolean;
    className?: string;
};

export function AudioSettingsPanel({
    config,
    onConfigChange,
    theme,
    showTitle = true,
    className = "w-[var(--panel-width-compact)] space-y-4 rounded-2xl px-1 py-0.5",
}: AudioSettingsPanelProps) {
    const { message } = App.useApp();
    const model = config.model || config.audioModel;
    const profile = resolvedAudioSpeechProfile(config, model);
    const isLocalTTS = Boolean(profile.localVoiceLibrary);

    const localVoicesQuery = useQuery({
        queryKey: LOCAL_TTS_VOICES_QUERY_KEY,
        queryFn: ({ signal }) => listLocalTTSVoices(signal),
        enabled: isLocalTTS,
        staleTime: 5_000,
    });
    const localVoices = localVoicesQuery.data?.voices ?? [];
    const cloudVoice = isLocalTTS && model.includes("voxcpm2-");
    const cloudMusic = model.includes("acestep-v15-");
    const precise = cloudVoice && model.endsWith("precise");

    const effectiveVoices = isLocalTTS
        ? localVoices.map((item) => ({ value: item.id, label: !cloudVoice ? item.name : item.name + (!item.cloudDigest ? " · 未授权" : precise && !item.promptText ? " · 缺原文" : "") }))
        : profile.voices;

    const rawVoice = String(config.audioVoice || "").trim();
    const voice = isLocalTTS
        ? rawVoice
        : normalizeAudioVoiceValue(config.audioVoice, model, profile);
    const localVoiceExists = isLocalTTS && Boolean(voice) && localVoices.some((item) => item.id === voice);
    const needsLocalVoice = isLocalTTS && localVoicesQuery.isSuccess && localVoices.length > 0 && !localVoiceExists;

    useEffect(() => {
        if (!needsLocalVoice) return;
        const preferred =
            (precise ? localVoices.find((item) => Boolean(item.cloudDigest) && Boolean(item.promptText?.trim())) : undefined)
            || (cloudVoice ? localVoices.find((item) => Boolean(item.cloudDigest)) : undefined)
            || localVoices[0];
        if (preferred?.id) {
            onConfigChange("audioVoice", preferred.id);
        }
    }, [needsLocalVoice, precise, cloudVoice, localVoices, onConfigChange]);

    const format = normalizeAudioFormatValue(config.audioFormat, model, profile);
    const speed = normalizeAudioSpeedValue(config.audioSpeed, model, profile);
    const pitch = normalizeAudioPitchValue(config.audioPitch);
    const volume = normalizeAudioVolumeValue(config.audioVolume);
    const [playingVoice, setPlayingVoice] = useState<string | null>(() => getPlayingAudioVoiceId());
    const [libraryOpen, setLibraryOpen] = useState(false);

    useEffect(() => () => stopAudioVoicePreview(), [model, voice]);

    const isPreviewingCurrentVoice = Boolean(voice && playingVoice === voice);
    const canPreview = isLocalTTS ? localVoiceExists : Boolean(voice);

    const handlePreview = () => {
        if (!voice) return;
        if (isLocalTTS) {
            if (!localVoiceExists) {
                message.warning("当前选中的本地音色不存在或已删除，请先选择或导入参考音色");
                return;
            }
            void previewAudioVoice(voice, setPlayingVoice, {
                speed: Number(speed) || 1,
                loadAudioBlob: (signal) => fetchLocalTTSVoiceBlob(voice, signal),
                noFallback: true,
                onError: (err) => message.error(err.message),
            });
            return;
        }
        void previewAudioVoice(voice, setPlayingVoice, { speed: Number(speed) || 1 });
    };

    return (
        <ImageSettingsTheme theme={theme}>
            <div data-local-voice-library-open={libraryOpen || undefined} className={className} style={{ color: theme.node.text }} onMouseDown={(event) => event.stopPropagation()}>
                {showTitle ? <div className="text-lg font-semibold">音频设置</div> : null}
                {cloudVoice && <p className="text-xs">VoxCPM2 云端配音：请先在音色库授权。{model.endsWith("precise") ? "精准模式需核对参考原文。" : "快速模式仅发送参考音频和文案。"}</p>}
                {cloudMusic && <p className="text-xs">ACE-Step 1.5 云端纯音乐：提示词填写曲风与乐器（如古筝、琵琶、竹笛），下方指令可填目标时长（如 90s，默认 90 秒）。</p>}
                {profile.showVoice || isLocalTTS ? (
                    <SettingGroup
                        title={isLocalTTS ? "本地参考音色" : "音色"}
                        color={theme.node.muted}
                        action={
                            <div className="flex items-center gap-1.5">
                                {isLocalTTS ? (
                                    <button
                                        type="button"
                                        aria-label="管理本地音色库"
                                        className="inline-flex h-6 cursor-pointer items-center gap-1 rounded-full border px-2.5 text-xs transition hover:opacity-80"
                                        style={{ borderColor: theme.node.stroke, color: theme.node.text }}
                                        onMouseDown={(event) => event.stopPropagation()}
                                        onClick={() => { stopAudioVoicePreview(); setLibraryOpen(true); }}
                                    >
                                        <FolderPlus className="size-3.5" aria-hidden="true" />
                                        <span>音色库</span>
                                    </button>
                                ) : null}
                                <button
                                    type="button"
                                    aria-label={isPreviewingCurrentVoice ? "停止试听" : isLocalTTS ? "试听原声" : "试听当前音色"}
                                    aria-pressed={isPreviewingCurrentVoice}
                                    disabled={!canPreview}
                                    className="inline-flex h-6 cursor-pointer items-center gap-1 rounded-full border px-2.5 text-xs transition hover:opacity-80 disabled:cursor-not-allowed disabled:opacity-45"
                                    style={{ borderColor: isPreviewingCurrentVoice ? theme.node.text : theme.node.stroke, color: theme.node.text }}
                                    onMouseDown={(event) => event.stopPropagation()}
                                    onClick={handlePreview}
                                >
                                    {isPreviewingCurrentVoice ? <Square className="size-3" aria-hidden="true" /> : <Volume2 className="size-3.5" aria-hidden="true" />}
                                    <span>{isPreviewingCurrentVoice ? "停止试听" : isLocalTTS ? "试听原声" : "试听当前音色"}</span>
                                </button>
                            </div>
                        }
                    >
                        {needsLocalVoice ? (
                            <div
                                className="rounded-xl border px-3 py-2 text-xs"
                                style={{ borderColor: theme.node.stroke, color: theme.node.muted }}
                                role="alert"
                            >
                                请在下方选择本地音色，选中后即可试听原声。
                            </div>
                        ) : null}
                        {isLocalTTS && !localVoicesQuery.isLoading && effectiveVoices.length === 0 ? (
                            <button
                                type="button"
                                className="flex h-10 w-full cursor-pointer items-center justify-center gap-1.5 rounded-xl border border-dashed text-xs transition hover:opacity-85"
                                style={{ borderColor: theme.node.stroke, color: theme.node.text }}
                                onMouseDown={(event) => event.stopPropagation()}
                                onClick={() => { stopAudioVoicePreview(); setLibraryOpen(true); }}
                            >
                                <FolderPlus className="size-3.5" aria-hidden="true" />
                                <span>暂无本地参考音色，点击导入（{cloudVoice ? "3–10" : "5–15"} 秒独白）</span>
                            </button>
                        ) : (
                            <div className="grid grid-cols-3 gap-2.5">
                                {effectiveVoices.map((item) => (
                                    <OptionPill key={item.value} selected={voice === item.value} theme={theme} onClick={() => { stopAudioVoicePreview(); onConfigChange("audioVoice", item.value); }}>
                                        <span className="block truncate" title={item.label}>{item.label}</span>
                                    </OptionPill>
                                ))}
                            </div>
                        )}
                    </SettingGroup>
                ) : null}
                <SettingGroup title="格式" color={theme.node.muted}>
                    <div className="grid grid-cols-3 gap-2.5">
                        {profile.formats.map((item) => (
                            <OptionPill key={item.value} selected={format === item.value} theme={theme} onClick={() => onConfigChange("audioFormat", item.value)}>
                                {item.label}
                            </OptionPill>
                        ))}
                    </div>
                </SettingGroup>
                {profile.showSpeed ? (
                    <SettingGroup title="语速" color={theme.node.muted}>
                        <div className="grid grid-cols-4 gap-2.5">
                            {profile.speedOptions.map((value) => (
                                <OptionPill key={value} selected={speed === value} theme={theme} onClick={() => onConfigChange("audioSpeed", value)}>
                                    {audioSpeedLabel(value, model, profile)}
                                </OptionPill>
                            ))}
                        </div>
                        <input
                            data-canvas-keyboard-scope
                            type="number"
                            min={profile.speedMin}
                            max={profile.speedMax}
                            step={0.05}
                            className="h-9 w-full rounded-full border bg-transparent px-3 text-center text-sm outline-none [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
                            style={{ borderColor: theme.node.stroke, color: theme.node.text, WebkitTextFillColor: theme.node.text }}
                            value={config.audioSpeed || "1"}
                            onKeyDown={(event) => event.stopPropagation()}
                            onChange={(event) => onConfigChange("audioSpeed", event.target.value)}
                            onBlur={(event) => onConfigChange("audioSpeed", normalizeAudioSpeedValue(event.target.value, model, profile))}
                            onMouseDown={(event) => event.stopPropagation()}
                        />
                    </SettingGroup>
                ) : null}
                {profile.showPitch ? (
                    <SettingGroup title="声调" color={theme.node.muted}>
                        <div className="flex items-center gap-2">
                            <input aria-label="声调" type="range" min={-12} max={12} step={1} className="min-w-0 flex-1 accent-current" value={pitch} onChange={(event) => onConfigChange("audioPitch", event.target.value)} onMouseDown={(event) => event.stopPropagation()} />
                            <span className="w-12 text-right text-xs tabular-nums">{audioPitchLabel(pitch)}</span>
                        </div>
                    </SettingGroup>
                ) : null}
                {profile.showVolume && !(isLocalTTS && !cloudVoice) ? (
                    <SettingGroup title="音量" color={theme.node.muted}>
                        <div className="flex items-center gap-2">
                            <input aria-label="音量" type="range" min={0.5} max={2} step={0.05} className="min-w-0 flex-1 accent-current" value={volume} onChange={(event) => onConfigChange("audioVolume", event.target.value)} onMouseDown={(event) => event.stopPropagation()} />
                            <span className="w-12 text-right text-xs tabular-nums">{audioVolumeLabel(volume)}</span>
                        </div>
                    </SettingGroup>
                ) : null}
                {isLocalTTS && !cloudVoice ? <IndexVoiceControls value={config.audioInstructions || ""} voices={localVoices} change={value=>onConfigChange("audioInstructions",value)}/> : profile.showInstructions ? (
                    <SettingGroup title={cloudMusic ? "时长与补充指令" : "声音指令"} color={theme.node.muted}>
                        <textarea
                            data-canvas-keyboard-scope
                            value={config.audioInstructions || ""}
                            placeholder={cloudMusic ? "可选：填写目标时长（如 85s，10–240 秒，默认 90 秒）或补充风格情绪。" : profile.kind === "seed-audio" ? "可选：补充音色或情绪（如：温柔甜美少女音）。也可直接在节点提示词中写多人对话、@音频1~3、音效与配乐，或连接参考图生音色。" : "例如：自然、温暖、适合旁白。"}
                            className="thin-scrollbar h-20 w-full resize-none rounded-xl border bg-transparent px-3 py-2 text-sm leading-5 outline-none"
                            style={{ borderColor: theme.node.stroke, color: theme.node.text }}
                            onKeyDown={(event) => event.stopPropagation()}
                            onChange={(event) => onConfigChange("audioInstructions", event.target.value)}
                            onMouseDown={(event) => event.stopPropagation()}
                        />
                    </SettingGroup>
                ) : null}
                {isLocalTTS ? (
                    <LocalVoiceLibraryModal
                        open={libraryOpen}
                        onClose={() => setLibraryOpen(false)}
                        selectedVoiceId={voice}
                        onSelectVoice={(voiceId) => onConfigChange("audioVoice", voiceId)}
                    />
                ) : null}
            </div>
        </ImageSettingsTheme>
    );
}

function OptionPill({ selected, theme, onClick, children }: { selected: boolean; theme: CanvasTheme; onClick: () => void; children: ReactNode }) {
    return (
        <button
            type="button"
            aria-pressed={selected}
            className="min-w-0 h-9 cursor-pointer rounded-full border px-2 text-sm transition hover:opacity-80"
            style={{ background: selected ? theme.toolbar.activeBg : "transparent", borderColor: selected ? theme.node.text : theme.node.stroke, color: theme.node.text }}
            onMouseDown={(event) => event.stopPropagation()}
            onClick={onClick}
        >
            {children}
        </button>
    );
}

function SettingGroup({ title, color, action, children }: { title: string; color: string; action?: ReactNode; children: ReactNode }) {
    return (
        <div className="space-y-2.5">
            <div className="flex items-center justify-between gap-2">
                <div className="text-xs font-medium" style={{ color }}>
                    {title}
                </div>
                {action}
            </div>
            {children}
        </div>
    );
}
