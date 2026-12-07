import { useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Input, Switch } from "antd";
import { ExternalLink, FileAudio, FileText, Play, RefreshCw, RotateCw, Square } from "lucide-react";
import { useState } from "react";

import { MuseAccountModal } from "@/components/local-muse/muse-account-modal";
import { LocalVoiceLibraryModal } from "@/components/local-tts/local-voice-library-modal";
import {
    getLocalServiceLogs,
    getLocalServicesStatus,
    LOCAL_SERVICES_STATUS_QUERY_KEY,
    restartLocalService,
    startLocalService,
    stopLocalService,
    updateLocalServicesConfig,
    type LocalServiceId,
    type LocalServiceState,
    type LocalServiceStatus,
} from "@/services/api/local-services";
import { listLocalTTSVoices, LOCAL_TTS_VOICES_QUERY_KEY } from "@/services/api/local-tts";

const STATE_LABELS: Record<LocalServiceState, string> = {
    running: "运行中（应用托管）",
    external: "外部实例运行中",
    starting: "正在启动…",
    stopped: "已停止",
    error: "启动失败",
    unconfigured: "未配置路径",
    port_conflict: "端口冲突",
};

export function AccountLocalServicesPane({ enabled }: { enabled: boolean }) {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [busyService, setBusyService] = useState<string | null>(null);
    const [voiceLibraryOpen, setVoiceLibraryOpen] = useState(false);
    const [museAccountsOpen, setMuseAccountsOpen] = useState(false);
    const [logsTarget, setLogsTarget] = useState<LocalServiceId | null>(null);
    const [logsText, setLogsText] = useState("");
    const [logsLoading, setLogsLoading] = useState(false);
    const [editingPaths, setEditingPaths] = useState<Record<string, { serviceDir: string; pythonPath: string; modelDir: string; profileRoot: string }>>({});

    const statusQuery = useQuery({
        queryKey: LOCAL_SERVICES_STATUS_QUERY_KEY,
        queryFn: ({ signal }) => getLocalServicesStatus(signal),
        enabled,
        refetchInterval: enabled ? 8_000 : false,
    });

    const voicesQuery = useQuery({
        queryKey: LOCAL_TTS_VOICES_QUERY_KEY,
        queryFn: ({ signal }) => listLocalTTSVoices(signal),
        enabled,
        staleTime: 5_000,
    });

    const services = statusQuery.data?.services ?? [];
    const voiceCount = voicesQuery.data?.voices?.length ?? 0;

    const runAction = async (id: LocalServiceId, label: string, action: () => Promise<unknown>) => {
        if (busyService) return;
        setBusyService(id);
        try {
            await action();
            await queryClient.invalidateQueries({ queryKey: LOCAL_SERVICES_STATUS_QUERY_KEY });
            message.success(label);
        } catch (err) {
            message.error(err instanceof Error ? err.message : `${label}失败`);
        } finally {
            setBusyService(null);
        }
    };

    const toggleAutoStart = async (svc: LocalServiceStatus, checked: boolean) => {
        await runAction(svc.id, checked ? `已开启 ${svc.id} 随软件自动启动` : `已关闭 ${svc.id} 自动启动`, () =>
            updateLocalServicesConfig({ [svc.id]: { autoStart: checked } }),
        );
    };

    const savePaths = async (svc: LocalServiceStatus) => {
        const draft = editingPaths[svc.id];
        if (!draft) return;
        await runAction(svc.id, "服务路径已保存", () =>
            updateLocalServicesConfig({
                [svc.id]: {
                    serviceDir: draft.serviceDir,
                    pythonPath: draft.pythonPath,
                    ...(svc.id === "indextts2" ? { modelDir: draft.modelDir } : { profileRoot: draft.profileRoot }),
                },
            }),
        );
        setEditingPaths((prev) => {
            const next = { ...prev };
            delete next[svc.id];
            return next;
        });
    };

    const openLogs = async (id: LocalServiceId) => {
        setLogsTarget(id);
        setLogsLoading(true);
        try {
            const content = await getLocalServiceLogs(id);
            setLogsText(content || "（暂无日志输出）");
        } catch (err) {
            setLogsText(err instanceof Error ? err.message : "读取日志失败");
        } finally {
            setLogsLoading(false);
        }
    };

    return (
        <div className="space-y-4">
            <div className="account-setting-row">
                <div>
                    <h3>本地 IndexTTS2 音色库</h3>
                    <p>已保存 {voiceCount} 个参考音色，支持在软件内直接导入、试听原声、重命名与删除，画布音频节点即时生效。</p>
                </div>
                <Button type="primary" icon={<FileAudio className="size-4" />} onClick={() => setVoiceLibraryOpen(true)}>
                    管理音色库
                </Button>
            </div>

            <div className="flex items-center justify-between pt-2">
                <h3 className="m-0 text-sm font-medium" style={{ color: "var(--user-ink)" }}>
                    自动启动伴生服务
                </h3>
                <Button size="small" icon={<RefreshCw className="size-3.5" />} loading={statusQuery.isFetching} onClick={() => void statusQuery.refetch()}>
                    刷新状态
                </Button>
            </div>

            {statusQuery.error ? (
                <p role="alert" className="account-setting-error">
                    读取本地服务状态失败：{statusQuery.error instanceof Error ? statusQuery.error.message : "请重试"}
                </p>
            ) : null}

            <div className="space-y-3">
                {services.map((svc) => {
                    const isRunning = svc.state === "running" || svc.state === "external";
                    const isBusy = busyService === svc.id || svc.state === "starting";
                    const pathDraft = editingPaths[svc.id];
                    return (
                        <div
                            key={svc.id}
                            className="rounded-xl border p-4"
                            style={{ borderColor: "var(--user-border)", background: "var(--user-surface-muted)" }}
                        >
                            <div className="flex flex-wrap items-start justify-between gap-3">
                                <div className="min-w-0 flex-1">
                                    <div className="flex flex-wrap items-center gap-2">
                                        <span className="text-sm font-medium" style={{ color: "var(--user-ink)" }}>
                                            {svc.label}
                                        </span>
                                        <span
                                            className="rounded-full px-2 py-0.5 text-xs"
                                            style={{ background: "var(--user-surface)", color: "var(--user-ink-muted)" }}
                                        >
                                            {STATE_LABELS[svc.state] || svc.state}
                                        </span>
                                        <span className="text-xs tabular-nums" style={{ color: "var(--user-ink-soft)" }}>
                                            127.0.0.1:{svc.port}
                                            {svc.cdpPort ? ` · CDP ${svc.cdpPort}` : ""}
                                        </span>
                                    </div>
                                    {svc.id === "indextts2" && svc.weightsReady !== undefined ? (
                                        <p className="mt-1 mb-0 text-xs" style={{ color: "var(--user-ink-muted)" }}>
                                            权重状态：{svc.weightsReady ? "已就绪" : "缺失"} · 推理引擎：
                                            {svc.modelLoaded ? `已加载（${svc.device || "local"}）` : svc.modelLoading ? "加载中…" : "待首次合成时加载"}
                                        </p>
                                    ) : null}
                                    {svc.warning ? (
                                        <p className="mt-1 mb-0 text-xs" style={{ color: "var(--user-ink-muted)" }}>
                                            {svc.warning}
                                        </p>
                                    ) : null}
                                    {svc.lastError ? (
                                        <p role="alert" className="account-setting-error mt-1 mb-0 text-xs">
                                            {svc.lastError}
                                        </p>
                                    ) : null}
                                </div>

                                <div className="flex shrink-0 flex-wrap items-center gap-2">
                                    <label className="inline-flex items-center gap-1.5 text-xs" style={{ color: "var(--user-ink-muted)" }}>
                                        <span>自动启动</span>
                                        <Switch
                                            size="small"
                                            checked={svc.autoStart}
                                            disabled={isBusy}
                                            aria-label={`${svc.label} 自动启动`}
                                            onChange={(checked) => void toggleAutoStart(svc, checked)}
                                        />
                                    </label>
                                    {!isRunning ? (
                                        <Button
                                            size="small"
                                            type="primary"
                                            icon={<Play className="size-3.5" />}
                                            loading={isBusy}
                                            onClick={() => void runAction(svc.id, `已启动 ${svc.id}`, () => startLocalService(svc.id))}
                                        >
                                            启动
                                        </Button>
                                    ) : (
                                        <>
                                            {svc.owned ? (
                                                <>
                                                    <Button
                                                        size="small"
                                                        icon={<RotateCw className="size-3.5" />}
                                                        loading={isBusy}
                                                        onClick={() => void runAction(svc.id, `已重启 ${svc.id}`, () => restartLocalService(svc.id))}
                                                    >
                                                        重启
                                                    </Button>
                                                    <Button
                                                        size="small"
                                                        icon={<Square className="size-3" />}
                                                        loading={isBusy}
                                                        onClick={() => void runAction(svc.id, `已停止 ${svc.id}`, () => stopLocalService(svc.id))}
                                                    >
                                                        停止
                                                    </Button>
                                                </>
                                            ) : null}
                                        </>
                                    )}
                                    {svc.id === "muse2api" ? (
                                        <Button size="small" type="primary" onClick={() => setMuseAccountsOpen(true)}>管理 / 添加账号</Button>
                                    ) : svc.adminUrl && isRunning ? (
                                        <a href={svc.adminUrl} target="_blank" rel="noopener noreferrer">
                                            <Button size="small" icon={<ExternalLink className="size-3.5" />}>
                                                管理页 / 账号
                                            </Button>
                                        </a>
                                    ) : null}
                                    <Button size="small" icon={<FileText className="size-3.5" />} onClick={() => void openLogs(svc.id)}>
                                        日志
                                    </Button>
                                </div>
                            </div>

                            <details className="mt-3">
                                <summary className="cursor-pointer text-xs" style={{ color: "var(--user-ink-soft)" }}>
                                    路径配置
                                </summary>
                                <div className="mt-2 grid gap-2">
                                    <Input
                                        size="small"
                                        addonBefore="服务目录"
                                        value={pathDraft ? pathDraft.serviceDir : svc.serviceDir}
                                        onChange={(e) =>
                                            setEditingPaths((prev) => ({
                                                ...prev,
                                                [svc.id]: {
                                                    serviceDir: e.target.value,
                                                    pythonPath: prev[svc.id]?.pythonPath ?? svc.pythonPath,
                                                    modelDir: prev[svc.id]?.modelDir ?? (svc.modelDir || ""),
                                                    profileRoot: prev[svc.id]?.profileRoot ?? (svc.profileRoot || ""),
                                                },
                                            }))
                                        }
                                    />
                                    <Input
                                        size="small"
                                        addonBefore="Python 路径"
                                        value={pathDraft ? pathDraft.pythonPath : svc.pythonPath}
                                        onChange={(e) =>
                                            setEditingPaths((prev) => ({
                                                ...prev,
                                                [svc.id]: {
                                                    serviceDir: prev[svc.id]?.serviceDir ?? svc.serviceDir,
                                                    pythonPath: e.target.value,
                                                    modelDir: prev[svc.id]?.modelDir ?? (svc.modelDir || ""),
                                                    profileRoot: prev[svc.id]?.profileRoot ?? (svc.profileRoot || ""),
                                                },
                                            }))
                                        }
                                    />
                                    {pathDraft ? (
                                        <div className="flex justify-end gap-2">
                                            <Button
                                                size="small"
                                                onClick={() =>
                                                    setEditingPaths((prev) => {
                                                        const next = { ...prev };
                                                        delete next[svc.id];
                                                        return next;
                                                    })
                                                }
                                            >
                                                取消
                                            </Button>
                                            <Button size="small" type="primary" loading={isBusy} onClick={() => void savePaths(svc)}>
                                                保存路径
                                            </Button>
                                        </div>
                                    ) : null}
                                </div>
                            </details>
                        </div>
                    );
                })}
            </div>

            {logsTarget ? (
                <div className="rounded-xl border p-3" style={{ borderColor: "var(--user-border)", background: "var(--user-surface)" }}>
                    <div className="mb-2 flex items-center justify-between">
                        <span className="text-xs font-medium" style={{ color: "var(--user-ink)" }}>
                            {logsTarget} 服务日志
                        </span>
                        <div className="flex gap-1.5">
                            <Button size="small" loading={logsLoading} onClick={() => void openLogs(logsTarget)}>
                                刷新
                            </Button>
                            <Button size="small" onClick={() => setLogsTarget(null)}>
                                关闭
                            </Button>
                        </div>
                    </div>
                    <pre
                        className="m-0 max-h-48 overflow-auto whitespace-pre-wrap text-xs"
                        style={{ fontFamily: "var(--font-mono)", color: "var(--user-ink-muted)" }}
                    >
                        {logsText}
                    </pre>
                </div>
            ) : null}

            <MuseAccountModal open={enabled && museAccountsOpen} onClose={() => setMuseAccountsOpen(false)} service={services.find((svc) => svc.id === "muse2api")} />
            <LocalVoiceLibraryModal open={voiceLibraryOpen} onClose={() => setVoiceLibraryOpen(false)} />
        </div>
    );
}
