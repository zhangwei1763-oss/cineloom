import { AceStepSettings } from "@/components/local-tts/acestep-settings";
import { VoxSettings } from "@/components/local-tts/vox-settings";
import { getLocalModelConfig } from "@/services/api/workspace";
import { localWorkspaceConfig } from "@/lib/user-session";
import { normalizeConfigSnapshot, useConfigStore } from "@/stores/use-config-store";
import { flushModelConfig, getModelConfigPersistenceState, acceptExternalModelConfig, withoutModelConfigAutosave } from "@/services/model-config-repository";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Input, Progress, Switch } from "antd";
import { Download, ExternalLink, FileAudio, FileText, Play, RefreshCw, RotateCw, Square } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { MuseAccountModal } from "@/components/local-muse/muse-account-modal";
import { LocalVoiceLibraryModal } from "@/components/local-tts/local-voice-library-modal";
import {
    cancelIndexTTSInstall,
    cancelMuseInstall,
    getIndexTTSInstallStatus,
    getLocalServiceLogs,
    getLocalServicesStatus,
    getMuseInstallStatus,
    INDEX_TTS_INSTALL_QUERY_KEY,
    isIndexTTSInstallActive,
    isMuseInstallActive,
    LOCAL_SERVICES_STATUS_QUERY_KEY,
    MUSE_INSTALL_QUERY_KEY,
    restartLocalService,
    startIndexTTSInstall,
    startLocalService,
    startMuseInstall,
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
    const [portableRoot, setPortableRoot] = useState<string>();
    const [portableMessage, setPortableMessage] = useState("");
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

    const installQuery = useQuery({
        queryKey: INDEX_TTS_INSTALL_QUERY_KEY,
        queryFn: ({ signal }) => getIndexTTSInstallStatus(signal),
        enabled,
        refetchInterval: (query) => (isIndexTTSInstallActive(query.state.data) ? 1_500 : false),
    });

    const installStatus = installQuery.data;
    const isInstallingIndexTTS = isIndexTTSInstallActive(installStatus);
    const prevInstallStatusRef = useRef<string | undefined>(undefined);

    const museInstallQuery = useQuery({
        queryKey: MUSE_INSTALL_QUERY_KEY,
        queryFn: ({ signal }) => getMuseInstallStatus(signal),
        enabled,
        refetchInterval: (query) => (isMuseInstallActive(query.state.data) ? 1_500 : false),
    });

    const museInstallStatus = museInstallQuery.data;
    const isInstallingMuse = isMuseInstallActive(museInstallStatus);
    const prevMuseInstallStatusRef = useRef<string | undefined>(undefined);

    useEffect(() => {
        const cur = museInstallStatus?.status;
        if (prevMuseInstallStatusRef.current && prevMuseInstallStatusRef.current !== cur) {
            if (cur === "succeeded") {
                void queryClient.invalidateQueries({ queryKey: LOCAL_SERVICES_STATUS_QUERY_KEY });
                message.success(museInstallStatus?.message || "Muse2API 已安装并启动就绪");
            } else if (cur === "failed" && museInstallStatus?.message) {
                message.error(museInstallStatus.message);
            }
        }
        prevMuseInstallStatusRef.current = cur;
    }, [museInstallStatus?.status, museInstallStatus?.message, message, queryClient]);

    useEffect(() => {
        const cur = installStatus?.status;
        if (prevInstallStatusRef.current && prevInstallStatusRef.current !== cur) {
            if (cur === "succeeded") {
                void queryClient.invalidateQueries({ queryKey: LOCAL_SERVICES_STATUS_QUERY_KEY });
                void queryClient.invalidateQueries({ queryKey: LOCAL_TTS_VOICES_QUERY_KEY });
                message.success(installStatus?.message || "IndexTTS 2.5 已下载并启动就绪");
            } else if (cur === "failed" && installStatus?.message) {
                message.error(installStatus.message);
            }
        }
        prevInstallStatusRef.current = cur;
    }, [installStatus?.status, installStatus?.message, message, queryClient]);

    const formatBytes = (bytes?: number) => {
        if (!bytes || bytes <= 0) return "0 MB";
        if (bytes >= 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
        return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
    };

    const handleStartIndexTTSInstall = async () => {
        if (busyService || isInstallingIndexTTS) return;
        setBusyService("indextts2");
        try {
            const next = await startIndexTTSInstall();
            queryClient.setQueryData(INDEX_TTS_INSTALL_QUERY_KEY, next);
            message.info("已开始下载并安装 IndexTTS 2.5（约 8.3 GB，支持断点续传）");
        } catch (err) {
            message.error(err instanceof Error ? err.message : "启动 IndexTTS 2.5 一键下载失败");
        } finally {
            setBusyService(null);
        }
    };

    const handleCancelIndexTTSInstall = async () => {
        try {
            const next = await cancelIndexTTSInstall();
            queryClient.setQueryData(INDEX_TTS_INSTALL_QUERY_KEY, next);
            message.info("已取消 IndexTTS 2.5 下载");
        } catch (err) {
            message.error(err instanceof Error ? err.message : "取消下载失败");
        }
    };

    const handleStartMuseInstall = async () => {
        if (busyService || isInstallingMuse) return;
        setBusyService("muse2api");
        try {
            const next = await startMuseInstall();
            queryClient.setQueryData(MUSE_INSTALL_QUERY_KEY, next);
            message.info("已开始一键创建 Muse2API Python 环境并安装依赖");
        } catch (err) {
            message.error(err instanceof Error ? err.message : "启动 Muse2API 一键安装失败");
        } finally {
            setBusyService(null);
        }
    };

    const handleCancelMuseInstall = async () => {
        try {
            const next = await cancelMuseInstall();
            queryClient.setQueryData(MUSE_INSTALL_QUERY_KEY, next);
            message.info("已取消 Muse2API 环境安装");
        } catch (err) {
            message.error(err instanceof Error ? err.message : "取消安装失败");
        }
    };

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

    const startPortable = async (svc: LocalServiceStatus) => {
        const root = (portableRoot ?? svc.portableDir ?? "").trim();
        if (busyService || !root || isInstallingIndexTTS) return;
        setBusyService(svc.id);
        setPortableMessage("正在检查目录、解释器和模型权重…");
        try {
            await flushModelConfig();
            const saved = getModelConfigPersistenceState();
            if (saved.status === "error" || saved.dirty) throw new Error("请先保存模型设置，再启动配音服务。");
            await updateLocalServicesConfig({ indextts2: { portableDir: root } });
            setEditingPaths(prev => { const next = {...prev}; delete next.indextts2; return next; });
            setPortableMessage("正在启动 IndexTTS 2.5…");
            const status = await startLocalService("indextts2");
            const live = status.services.find(s => s.id === "indextts2");
            if (!live?.weightsReady || live.state !== "running") throw new Error(live?.warning || live?.lastError || "服务或权重尚未就绪，请检查日志。");
            const server = await getLocalModelConfig();
            const config = localWorkspaceConfig(normalizeConfigSnapshot({ config: server.config }).config);
            if (!config.channels.some(c => c.id === "local-indextts" && c.enabled !== false)) throw new Error("服务已启动，模型渠道未启用，请检查模型配置。");
            if (!getModelConfigPersistenceState().dirty) {
                withoutModelConfigAutosave(() => useConfigStore.getState().replaceConfig(config));
                acceptExternalModelConfig(config, server.revision);
            }
            setPortableRoot(undefined);
            setPortableMessage("已启动并接入，可在画布音频节点选择本机 IndexTTS。");
        } catch (e) {
            setPortableMessage(e instanceof Error ? e.message : "启动失败，请检查整合包目录。");
        } finally {
            setBusyService(null);
            void queryClient.invalidateQueries({queryKey: LOCAL_SERVICES_STATUS_QUERY_KEY});
        }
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
                    <h3>共享参考音色库</h3>
                    <p>已保存 {voiceCount} 个参考音色，支持在软件内直接导入、试听原声、重命名与删除，画布音频节点即时生效。</p>
                </div>
                <Button type="primary" icon={<FileAudio className="size-4" />} onClick={() => setVoiceLibraryOpen(true)}>
                    管理音色库
                </Button>
            </div>

            <VoxSettings />
            <AceStepSettings />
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
                    const portable = svc.id === "indextts2" && svc.portableMode;
                    const root = portableRoot ?? svc.portableDir ?? "";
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
                                            {svc.hardware && <span className="block">{svc.hardware} · 空闲 5 分钟释放配音模型</span>}权重状态：{svc.weightsReady ? "已就绪" : "缺失"} · 推理引擎：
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
                                    {svc.id === "muse2api" && museInstallStatus && museInstallStatus.status !== "idle" ? (
                                        <div className="mt-2 rounded-lg border px-3 py-2" style={{ borderColor: "var(--user-border)", background: "var(--user-surface)" }}>
                                            <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                                                <span style={{ color: museInstallStatus.status === "failed" ? "var(--ant-color-error, #ff4d4f)" : "var(--user-ink)" }}>
                                                    {museInstallStatus.message || museInstallStatus.status}
                                                </span>
                                                {museInstallStatus.totalBytes ? (
                                                    <span className="tabular-nums" style={{ color: "var(--user-ink-soft)" }}>
                                                        {formatBytes(museInstallStatus.completedBytes)} / {formatBytes(museInstallStatus.totalBytes)}
                                                    </span>
                                                ) : null}
                                            </div>
                                            {isInstallingMuse || museInstallStatus.status === "succeeded" ? (
                                                <Progress
                                                    size="small"
                                                    percent={museInstallStatus.percent ?? 0}
                                                    status={museInstallStatus.status === "succeeded" ? "success" : "active"}
                                                    className="mt-1 mb-0"
                                                />
                                            ) : null}
                                        </div>
                                    ) : null}
                                    {svc.id === "indextts2" && installStatus && installStatus.status !== "idle" ? (
                                        <div className="mt-2 rounded-lg border px-3 py-2" style={{ borderColor: "var(--user-border)", background: "var(--user-surface)" }}>
                                            <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                                                <span style={{ color: installStatus.status === "failed" ? "var(--ant-color-error, #ff4d4f)" : "var(--user-ink)" }}>
                                                    {installStatus.message || installStatus.status}
                                                </span>
                                                {installStatus.totalBytes ? (
                                                    <span className="tabular-nums" style={{ color: "var(--user-ink-soft)" }}>
                                                        {formatBytes(installStatus.completedBytes)} / {formatBytes(installStatus.totalBytes)}
                                                    </span>
                                                ) : null}
                                            </div>
                                            {isInstallingIndexTTS || installStatus.status === "succeeded" ? (
                                                <Progress
                                                    size="small"
                                                    percent={installStatus.percent ?? 0}
                                                    status={installStatus.status === "succeeded" ? "success" : "active"}
                                                    className="mt-1 mb-0"
                                                />
                                            ) : null}
                                        </div>
                                    ) : null}
                                </div>

                                <div className="flex shrink-0 flex-wrap items-center gap-2">
                                    <label className="inline-flex items-center gap-1.5 text-xs" style={{ color: "var(--user-ink-muted)" }}>
                                        <span>自动启动</span>
                                        <Switch
                                            size="small"
                                            checked={svc.autoStart}
                                            disabled={isBusy || (svc.id === "indextts2" && isInstallingIndexTTS) || (svc.id === "muse2api" && isInstallingMuse)}
                                            aria-label={`${svc.label} 自动启动`}
                                            onChange={(checked) => void toggleAutoStart(svc, checked)}
                                        />
                                    </label>
                                    {svc.id === "indextts2" && isInstallingIndexTTS ? (
                                        <Button size="small" danger onClick={() => void handleCancelIndexTTSInstall()}>
                                            取消下载
                                        </Button>
                                    ) : svc.id === "muse2api" && isInstallingMuse ? (
                                        <Button size="small" danger onClick={() => void handleCancelMuseInstall()}>
                                            取消安装
                                        </Button>
                                    ) : !isRunning ? (
                                        <>
                                            {svc.id === "muse2api" && (svc.state === "unconfigured" || svc.state === "error" || !svc.pythonPath) ? (
                                                <Button
                                                    size="small"
                                                    type="primary"
                                                    icon={<Download className="size-3.5" />}
                                                    loading={isBusy}
                                                    onClick={() => void handleStartMuseInstall()}
                                                >
                                                    一键安装并启动
                                                </Button>
                                            ) : null}
                                            {svc.id === "indextts2" && !portable && (svc.state === "unconfigured" || !svc.serviceDir || !svc.pythonPath || svc.weightsReady === false || installStatus?.status === "cancelled" || installStatus?.status === "failed") ? (
                                                <Button
                                                    size="small"
                                                    type="primary"
                                                    icon={<Download className="size-3.5" />}
                                                    loading={isBusy}
                                                    onClick={() => void handleStartIndexTTSInstall()}
                                                >
                                                    一键下载并启动
                                                </Button>
                                            ) : null}
                                            {(!portable || (svc.serviceDir && svc.pythonPath && !svc.portableDir && !root && svc.state !== "unconfigured")) && (
                                            <Button
                                                size="small"
                                                type={
                                                    (svc.id === "indextts2" && (svc.state === "unconfigured" || !svc.serviceDir || !svc.pythonPath || svc.weightsReady === false)) ||
                                                    (svc.id === "muse2api" && (svc.state === "unconfigured" || svc.state === "error" || !svc.pythonPath))
                                                        ? "default"
                                                        : "primary"
                                                }
                                                icon={<Play className="size-3.5" />}
                                                loading={isBusy}
                                                disabled={svc.id === "indextts2" && svc.state === "unconfigured"}
                                                onClick={() => void runAction(svc.id, `已启动 ${svc.id}`, () => startLocalService(svc.id))}
                                            >
                                                启动
                                            </Button>
                                            )}
                                        </>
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
                                        <Button
                                            size="small"
                                            icon={<ExternalLink className="size-3.5" />}
                                            onClick={() => {
                                                const targetUrl = svc.adminUrl;
                                                if (!targetUrl) return;
                                                if (window.runtime?.BrowserOpenURL) {
                                                    window.runtime.BrowserOpenURL(targetUrl);
                                                    return;
                                                }
                                                window.open(targetUrl, "_blank", "noopener,noreferrer");
                                            }}
                                        >
                                            管理页 / 账号
                                        </Button>
                                    ) : null}
                                    <Button size="small" icon={<FileText className="size-3.5" />} onClick={() => void openLogs(svc.id)}>
                                        日志
                                    </Button>
                                </div>
                            </div>

                            {portable && (
                                <div className="mt-3 space-y-2 rounded-lg border p-3 text-xs" style={{borderColor:"var(--user-border)"}}>
                                    <div className="flex items-center gap-2">
                                        <strong>Windows 整合包</strong>
                                        <Button size="small" disabled={!svc.portableUrl} onClick={async () => {
                                            if (!svc.portableUrl) return;
                                            try {
                                                await navigator.clipboard.writeText(svc.portableUrl);
                                                setPortableMessage("链接已复制，请在浏览器打开并下载整合包。");
                                            } catch { setPortableMessage("请手动复制：" + svc.portableUrl); }
                                        }}>{svc.portableUrl ? "复制百度网盘链接" : "网盘链接待发布"}</Button>
                                    </div>
                                    {svc.portableUrl && new URL(svc.portableUrl).searchParams.get("pwd") && <p>提取码：<strong>{new URL(svc.portableUrl).searchParams.get("pwd")}</strong>（已包含在链接中）</p>}
                                    <p>完整解压到空间充足的磁盘，填写包含 engine、runtime、checkpoints 的目录。已有其他环境可用下方路径配置。</p>
                                    {!isRunning && <div className="flex flex-wrap gap-2">
                                        <Input className="min-w-48 flex-1" size="small" aria-label="整合包目录" placeholder="整合包目录，例如 D:\CineLoom\IndexTTS2" value={root} disabled={isBusy || isInstallingIndexTTS} onChange={e => {setPortableRoot(e.target.value); setPortableMessage("");}} />
                                        <Button type="primary" size="small" loading={isBusy} disabled={!root.trim() || isInstallingIndexTTS || Boolean(busyService)} onClick={() => void startPortable(svc)}>一键启动并接入</Button>
                                    </div>}
                                    {portableMessage && <p role="status" className="break-all">{portableMessage}</p>}
                                </div>
                            )}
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
