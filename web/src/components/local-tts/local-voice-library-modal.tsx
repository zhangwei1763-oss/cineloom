import { VoxPermission } from "./vox-settings";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Input, Popconfirm } from "antd";
import { Check, Pencil, Plus, Square, Trash2, Upload, Volume2, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { AppModal } from "@/components/ui/product/app-modal";
import { getPlayingAudioVoiceId, previewAudioVoice, stopAudioVoicePreview } from "@/lib/voice-preview-player";
import {
    deleteLocalTTSVoice,
    fetchLocalTTSVoiceBlob,
    importLocalTTSVoice,
    listLocalTTSVoices,
    LOCAL_TTS_VOICES_QUERY_KEY,
    renameLocalTTSVoice,
    type LocalTTSVoice,
} from "@/services/api/local-tts";

type LocalVoiceLibraryModalProps = {
    open: boolean;
    onClose: () => void;
    selectedVoiceId?: string;
    onSelectVoice?: (voiceId: string) => void;
};

function formatDuration(ms: number): string {
    if (!Number.isFinite(ms) || ms <= 0) return "--";
    return `${(ms / 1000).toFixed(1)}s`;
}

function formatSize(bytes: number): string {
    if (!Number.isFinite(bytes) || bytes <= 0) return "--";
    if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function LocalVoiceLibraryModal({ open, onClose, selectedVoiceId, onSelectVoice }: LocalVoiceLibraryModalProps) {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const fileInputRef = useRef<HTMLInputElement>(null);

    const [nameDraft, setNameDraft] = useState("");
    const [selectedFile, setSelectedFile] = useState<File | null>(null);
    const [importing, setImporting] = useState(false);
    const [playingId, setPlayingId] = useState<string | null>(() => getPlayingAudioVoiceId());
    const [renamingId, setRenamingId] = useState<string | null>(null);
    const [renameDraft, setRenameDraft] = useState("");
    const [savingRename, setSavingRename] = useState(false);
    const [deletingId, setDeletingId] = useState<string | null>(null);

    const { data, isLoading, error, refetch } = useQuery({
        queryKey: LOCAL_TTS_VOICES_QUERY_KEY,
        queryFn: ({ signal }) => listLocalTTSVoices(signal),
        enabled: open,
        staleTime: 5_000,
    });

    useEffect(() => {
        if (!open) {
            stopAudioVoicePreview();
            setPlayingId(null);
            setRenamingId(null);
        }
    }, [open]);

    useEffect(() => () => stopAudioVoicePreview(), []);

    const voices: LocalTTSVoice[] = data?.voices ?? [];

    const handleFilePicked = (file: File | null) => {
        setSelectedFile(file);
        if (file && !nameDraft.trim()) {
            const stem = file.name.replace(/\.[^.]+$/, "").trim().slice(0, 40);
            if (stem) setNameDraft(stem);
        }
    };

    const handleImport = async () => {
        if (importing) return;
        const trimmedName = nameDraft.trim();
        if (!trimmedName) {
            message.warning("请先填写音色名称");
            return;
        }
        if (!selectedFile) {
            message.warning("请先选择参考音频文件");
            return;
        }
        setImporting(true);
        try {
            const created = await importLocalTTSVoice(trimmedName, selectedFile);
            await queryClient.invalidateQueries({ queryKey: LOCAL_TTS_VOICES_QUERY_KEY });
            setNameDraft("");
            setSelectedFile(null);
            if (fileInputRef.current) fileInputRef.current.value = "";
            message.success(`已导入本地音色「${created.name}」`);
            onSelectVoice?.(created.id);
        } catch (err) {
            message.error(err instanceof Error ? err.message : "导入参考音色失败");
        } finally {
            setImporting(false);
        }
    };

    const handlePreview = (voice: LocalTTSVoice) => {
        void previewAudioVoice(voice.id, setPlayingId, {
            loadAudioBlob: (signal) => fetchLocalTTSVoiceBlob(voice.id, signal),
            noFallback: true,
            onError: (err) => message.error(err.message),
        });
    };

    const handleSaveRename = async (id: string) => {
        if (savingRename) return;
        const nextName = renameDraft.trim();
        if (!nextName) {
            message.warning("音色名称不能为空");
            return;
        }
        setSavingRename(true);
        try {
            await renameLocalTTSVoice(id, nextName);
            await queryClient.invalidateQueries({ queryKey: LOCAL_TTS_VOICES_QUERY_KEY });
            setRenamingId(null);
            message.success("音色名称已更新");
        } catch (err) {
            message.error(err instanceof Error ? err.message : "重命名失败");
        } finally {
            setSavingRename(false);
        }
    };

    const handleDelete = async (voice: LocalTTSVoice) => {
        if (deletingId) return;
        setDeletingId(voice.id);
        try {
            if (playingId === voice.id) stopAudioVoicePreview();
            await deleteLocalTTSVoice(voice.id);
            await queryClient.invalidateQueries({ queryKey: LOCAL_TTS_VOICES_QUERY_KEY });
            message.success(`已删除音色「${voice.name}」`);
        } catch (err) {
            message.error(err instanceof Error ? err.message : "删除音色失败");
        } finally {
            setDeletingId(null);
        }
    };

    return (
        <AppModal
            open={open}
            zIndex={1200}
            title="本地 IndexTTS 2.5 音色库 · VoxCPM2"
            width="min(680px, calc(100vw - 32px))"
            footer={null}
            onCancel={onClose}
            centered
        >
            <div className="space-y-5">
                <section
                    className="rounded-xl border p-4"
                    style={{ borderColor: "var(--user-border)", background: "var(--user-surface-muted)" }}
                >
                    <div className="mb-3 flex items-center justify-between gap-2">
                        <h3 className="m-0 text-sm font-medium" style={{ color: "var(--user-ink)" }}>
                            导入新参考音色
                        </h3>
                        <span className="text-xs" style={{ color: "var(--user-ink-muted)" }}>
                            仅导入本人或已获授权的 清晰独白（云端 3–10 秒）
                        </span>
                    </div>
                    <div className="flex flex-col gap-2.5 sm:flex-row">
                        <Input
                            placeholder="音色名称（如：旁白男声、温柔女声）"
                            maxLength={40}
                            value={nameDraft}
                            disabled={importing}
                            onChange={(event) => setNameDraft(event.target.value)}
                            className="sm:flex-1"
                        />
                        <input
                            ref={fileInputRef}
                            type="file"
                            accept="audio/*,.wav,.mp3,.m4a,.flac,.ogg,.webm"
                            className="hidden"
                            onChange={(event) => handleFilePicked(event.target.files?.[0] ?? null)}
                        />
                        <Button
                            icon={<Upload className="size-3.5" />}
                            disabled={importing}
                            onClick={() => fileInputRef.current?.click()}
                        >
                            {selectedFile ? selectedFile.name.slice(0, 18) : "选择音频文件"}
                        </Button>
                        <Button
                            type="primary"
                            icon={<Plus className="size-3.5" />}
                            loading={importing}
                            disabled={!selectedFile || !nameDraft.trim()}
                            onClick={() => void handleImport()}
                        >
                            导入
                        </Button>
                    </div>
                    <p className="mt-2 mb-0 text-xs" style={{ color: "var(--user-ink-soft)" }}>
                        导入时自动截取前 15 秒并转为 24kHz 单声道 WAV，导入后当前画布音频节点立即生效，无需重启软件。
                    </p>
                </section>

                <section className="space-y-2.5">
                    <div className="flex items-center justify-between">
                        <h3 className="m-0 text-sm font-medium" style={{ color: "var(--user-ink)" }}>
                            已保存音色（{voices.length}）
                        </h3>
                        <Button size="small" type="text" loading={isLoading} onClick={() => void refetch()}>
                            刷新
                        </Button>
                    </div>

                    {error ? (
                        <div className="rounded-lg border p-3 text-xs" style={{ borderColor: "var(--user-border)", color: "var(--user-ink-muted)" }}>
                            读取音色库失败：{error instanceof Error ? error.message : "请重试"}
                        </div>
                    ) : voices.length === 0 && !isLoading ? (
                        <div className="rounded-lg border p-6 text-center text-sm" style={{ borderColor: "var(--user-border)", color: "var(--user-ink-muted)" }}>
                            还没有本地参考音色，请在上方选择一段 5–15 秒清晰人声录音导入。
                        </div>
                    ) : (
                        <div className="max-h-[340px] space-y-2 overflow-y-auto pr-1">
                            {voices.map((voice) => {
                                const isPlaying = playingId === voice.id;
                                const isSelected = selectedVoiceId === voice.id;
                                const isEditing = renamingId === voice.id;
                                return (
                                    <div
                                        key={voice.id}
                                        className="flex items-center justify-between gap-3 rounded-lg border px-3 py-2.5"
                                        style={{
                                            borderColor: isSelected ? "var(--user-accent, var(--primary))" : "var(--user-border)",
                                            background: "var(--user-surface)",
                                        }}
                                    >
                                        <div className="min-w-0 flex-1">
                                            {isEditing ? (
                                                <div className="flex items-center gap-1.5">
                                                    <Input
                                                        size="small"
                                                        maxLength={40}
                                                        value={renameDraft}
                                                        autoFocus
                                                        onChange={(event) => setRenameDraft(event.target.value)}
                                                        onPressEnter={() => void handleSaveRename(voice.id)}
                                                    />
                                                    <Button
                                                        size="small"
                                                        type="primary"
                                                        loading={savingRename}
                                                        icon={<Check className="size-3.5" />}
                                                        aria-label="保存名称"
                                                        onClick={() => void handleSaveRename(voice.id)}
                                                    />
                                                    <Button
                                                        size="small"
                                                        icon={<X className="size-3.5" />}
                                                        aria-label="取消重命名"
                                                        onClick={() => setRenamingId(null)}
                                                    />
                                                </div>
                                            ) : (
                                                <>
                                                    <div className="flex items-center gap-2">
                                                        <span className="truncate text-sm font-medium" style={{ color: "var(--user-ink)" }}>
                                                            {voice.name}
                                                        </span>
                                                        {isSelected ? (
                                                            <span className="rounded px-1.5 py-0.5 text-[11px]" style={{ background: "var(--user-surface-muted)", color: "var(--user-ink-muted)" }}>
                                                                当前选用
                                                            </span>
                                                        ) : null}
                                                    </div>
                                                    <div className="mt-0.5 flex items-center gap-3 text-xs tabular-nums" style={{ color: "var(--user-ink-muted)" }}>
                                                        <span>时长 {formatDuration(voice.durationMs)}</span>
                                                        <span>{formatSize(voice.sizeBytes)}</span>
                                                    </div>
                                                    {voice.qualityWarning ? (
                                                        <p className="mt-1 mb-0 text-[11px] leading-4 text-amber-500">
                                                            {voice.qualityWarning}
                                                        </p>
                                                    ) : null}
                                                    <VoxPermission voice={voice} />
                                                </>
                                            )}
                                        </div>

                                        <div className="flex shrink-0 items-center gap-1.5">
                                            <Button
                                                size="small"
                                                type={isPlaying ? "primary" : "default"}
                                                icon={isPlaying ? <Square className="size-3" /> : <Volume2 className="size-3.5" />}
                                                onClick={() => handlePreview(voice)}
                                            >
                                                {isPlaying ? "停止" : "试听原声"}
                                            </Button>
                                            {onSelectVoice && !isSelected ? (
                                                <Button
                                                    size="small"
                                                    onClick={() => {
                                                        onSelectVoice(voice.id);
                                                        onClose();
                                                    }}
                                                >
                                                    选用
                                                </Button>
                                            ) : null}
                                            <Button
                                                size="small"
                                                type="text"
                                                icon={<Pencil className="size-3.5" />}
                                                aria-label={`重命名 ${voice.name}`}
                                                onClick={() => {
                                                    setRenamingId(voice.id);
                                                    setRenameDraft(voice.name);
                                                }}
                                            />
                                            <Popconfirm
                                                title={`删除音色「${voice.name}」？`}
                                                description="已生成音频不受影响；引用此音色的旧节点需重新选择。"
                                                okText="删除"
                                                cancelText="取消"
                                                okButtonProps={{ danger: true }}
                                                onConfirm={() => void handleDelete(voice)}
                                            >
                                                <Button
                                                    size="small"
                                                    type="text"
                                                    danger
                                                    loading={deletingId === voice.id}
                                                    icon={<Trash2 className="size-3.5" />}
                                                    aria-label={`删除 ${voice.name}`}
                                                />
                                            </Popconfirm>
                                        </div>
                                    </div>
                                );
                            })}
                        </div>
                    )}
                </section>
            </div>
        </AppModal>
    );
}
