import { useQuery } from "@tanstack/react-query";
import { App } from "antd";
import { FolderPlus, Square, Volume2 } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";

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
    isLocalIndexTTSChannelModel,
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
    const isLocalTTS = isLocalIndexTTSChannelModel(config, model);

    const localVoicesQuery = useQuery({
        queryKey: LOCAL_TTS_VOICES_QUERY_KEY,
        queryFn: ({ signal }) => listLocalTTSVoices(signal),
        enabled: isLocalTTS,
        staleTime: 5_000,
    });
    const localVoices = localVoicesQuery.data?.voices ?? [];

    const effectiveVoices = isLocalTTS
        ? localVoices.map((item) => ({ value: item.id, label: item.name }))
        : profile.voices;

    const rawVoice = String(config.audioVoice || "").trim();
    const voice = isLocalTTS
        ? rawVoice || (localVoices[0]?.id ?? "")
        : normalizeAudioVoiceValue(config.audioVoice, model, profile);
    const localVoiceExists = isLocalTTS && Boolean(voice) && localVoices.some((item) => item.id === voice);
    const localVoiceDeleted = isLocalTTS && !localVoicesQuery.isLoading && Boolean(rawVoice) && !localVoiceExists;

    const format = normalizeAudioFormatValue(config.audioFormat, model, profile);
    const speed = normalizeAudioSpeedValue(config.audioSpeed, model, profile);
    const pitch = normalizeAudioPitchValue(config.audioPitch);
    const volume = normalizeAudioVolumeValue(config.audioVolume);
    const [playingVoice, setPlayingVoice] = useState<string | null>(() => getPlayingAudioVoiceId());
    const [libraryOpen, setLibraryOpen] = useState(false);

    useEffect(() => () => stopAudioVoicePreview(), []);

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
            <div className={className} style={{ color: theme.node.text }} onMouseDown={(event) => event.stopPropagation()}>
                {showTitle ? <div className="text-lg font-semibold">音频设置</div> : null}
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
                                        onClick={() => setLibraryOpen(true)}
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
                        {isLocalTTS && localVoiceDeleted ? (
                            <div
                                className="rounded-xl border px-3 py-2 text-xs"
                                style={{ borderColor: theme.node.stroke, color: theme.node.muted }}
                                role="alert"
                            >
                                当前节点引用的音色已删除，请在下方重新选择或打开音色库导入。
                            </div>
                        ) : null}
                        {isLocalTTS && !localVoicesQuery.isLoading && effectiveVoices.length === 0 ? (
                            <button
                                type="button"
                                className="flex h-10 w-full cursor-pointer items-center justify-center gap-1.5 rounded-xl border border-dashed text-xs transition hover:opacity-85"
                                style={{ borderColor: theme.node.stroke, color: theme.node.text }}
                                onMouseDown={(event) => event.stopPropagation()}
                                onClick={() => setLibraryOpen(true)}
                            >
                                <FolderPlus className="size-3.5" aria-hidden="true" />
                                <span>暂无本地参考音色，点击导入（5–15 秒独白）</span>
                            </button>
                        ) : (
                            <div className="grid grid-cols-3 gap-2.5">
                                {effectiveVoices.map((item) => (
                                    <OptionPill key={item.value} selected={voice === item.value} theme={theme} onClick={() => onConfigChange("audioVoice", item.value)}>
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
                {profile.showVolume ? (
                    <SettingGroup title="音量" color={theme.node.muted}>
                        <div className="flex items-center gap-2">
                            <input aria-label="音量" type="range" min={0.5} max={2} step={0.05} className="min-w-0 flex-1 accent-current" value={volume} onChange={(event) => onConfigChange("audioVolume", event.target.value)} onMouseDown={(event) => event.stopPropagation()} />
                            <span className="w-12 text-right text-xs tabular-nums">{audioVolumeLabel(volume)}</span>
                        </div>
                    </SettingGroup>
                ) : null}
                {profile.showInstructions ? (
                    <SettingGroup title="声音指令" color={theme.node.muted}>
                        <textarea
                            data-canvas-keyboard-scope
                            value={config.audioInstructions || ""}
                            placeholder={profile.kind === "seed-audio" ? "可选：补充音色或情绪（如：温柔甜美少女音）。也可直接在节点提示词中写多人对话、@音频1~3、音效与配乐，或连接参考图生音色。" : "例如：自然、温暖、适合旁白。"}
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
            className="h-9 cursor-pointer rounded-full border px-2 text-sm transition hover:opacity-80"
            style={{ background: "transparent", borderColor: selected ? theme.node.text : theme.node.stroke, color: theme.node.text }}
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
