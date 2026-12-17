import { registerDesktopUpdatePreparation, DesktopUpdateSaveInProgressError } from "@/services/desktop-update-preparation";
import { useCallback, useEffect, useRef, useState } from "react";

import { exportTimelineFcpxmlPackage } from "@/lib/timeline/timeline-fcpxml";
import { downloadOwnedOrBrowserMedia, isWailsNativeShell, saveOwnedOrBrowserVideoBlob, saveTimelineRenderToDownloads } from "@/services/desktop-media-save";
import type { CanvasNodeData } from "@/types/canvas";
import type { TimelineProject } from "@/types/timeline";

import { executeTimelineRender, type TimelineRenderOutcome } from "./canvas-timeline-export";

export type AssembledResourceNodeInput = {
    resourceId: string;
    title: string;
    durationMs?: number;
    width?: number;
    height?: number;
    size?: number;
    mimeType?: string;
};

type UseTimelineExportActionsOptions = {
    open: boolean;
    projectId?: string;
    draft: TimelineProject;
    nodes: CanvasNodeData[];
    defaultBaseTitle: string;
    message: { success: (text: string) => void; error: (text: string) => void };
    onCreateAssembledNode: (blob: Blob, title: string) => Promise<CanvasNodeData | null>;
    onCreateAssembledNodeFromResource?: (input: AssembledResourceNodeInput) => Promise<CanvasNodeData | null>;
};

export function useTimelineExportActions({
    open,
    projectId,
    draft,
    nodes,
    defaultBaseTitle,
    message,
    onCreateAssembledNode,
    onCreateAssembledNodeFromResource,
}: UseTimelineExportActionsOptions) {
    const [exporting, setExporting] = useState(false);
    const [finalizingExport, setFinalizingExport] = useState(false);
    const [exportPercent, setExportPercent] = useState(0);
    const [exportDetail, setExportDetail] = useState("");
    const [savedPath, setSavedPath] = useState("");
    const [unsavedRender, setUnsavedRender] = useState<{ draft: TimelineProject; nodes: CanvasNodeData[]; projectId?: string; result: TimelineRenderOutcome } | null>(null);
    const finalizingExportRef = useRef(false);
    const exportControllerRef = useRef<AbortController | null>(null);
    useEffect(() => {
        const busy = () => Boolean(exportControllerRef.current || finalizingExportRef.current);
        return registerDesktopUpdatePreparation(() => {
            if (busy()) throw new DesktopUpdateSaveInProgressError();
        }, busy);
    }, []);
    const reusableRender = unsavedRender?.draft === draft && unsavedRender.nodes === nodes && unsavedRender.projectId === projectId ? unsavedRender.result : null;

    useEffect(() => {
        if (!open) {
            exportControllerRef.current?.abort();
            setSavedPath("");
            setUnsavedRender(null);
        }
        return () => exportControllerRef.current?.abort();
    }, [open]);

    const finishExport = useCallback(() => {
        exportControllerRef.current = null;
        finalizingExportRef.current = false;
        setExporting(false);
        setFinalizingExport(false);
        setExportPercent(0);
        setExportDetail("");
    }, []);

    const runRender = useCallback(async (): Promise<TimelineRenderOutcome> => {
        if (exportControllerRef.current) throw new Error("正在导出，请等待当前操作完成");
        setExporting(true);
        const controller = new AbortController();
        exportControllerRef.current = controller;
        setExportPercent(0);
        setExportDetail("准备导出");
        return executeTimelineRender({
            projectId,
            draft,
            nodes,
            controller,
            onProgress: (percent, detail) => {
                setExportPercent(percent);
                setExportDetail(detail);
            },
        });
    }, [draft, nodes, projectId]);

    const handleExport = useCallback(async (saveAs = false) => {
        if (exportControllerRef.current) return;
        setSavedPath("");
        try {
            if (reusableRender) {
                exportControllerRef.current = new AbortController();
                setExporting(true);
            }
            const outcome = reusableRender ?? await runRender();
            if (exportControllerRef.current?.signal.aborted) return;
            setUnsavedRender({ draft, nodes, projectId, result: outcome });
            finalizingExportRef.current = true;
            setFinalizingExport(true);
            setExportPercent(100);
            const fileName = `${defaultBaseTitle}.mp4`;
            const directSave = outcome.mode === "native" && !saveAs
                ? saveTimelineRenderToDownloads(fileName, outcome.resourceId, defaultBaseTitle)
                : null;
            if (directSave) {
                setExportDetail("渲染完成，正在写入下载目录…");
                const result = await directSave;
                setSavedPath(result.savedPath);
                setUnsavedRender(null);
                message.success("成片已保存到下载目录");
                return;
            }
            setExportDetail(isWailsNativeShell()
                ? "渲染完成，请在系统保存窗口选择位置；取消可重新保存，不用重新渲染"
                : "渲染完成，正在下载成片…");
            const saved = outcome.mode === "native"
                ? await downloadOwnedOrBrowserMedia({ fileName, resourceId: outcome.resourceId })
                : await saveOwnedOrBrowserVideoBlob(fileName, outcome.blob);
            if (saved === "saved") {
                setUnsavedRender(null);
                message.success("成片导出完成");
            }
        } catch (error) {
            if (!(error instanceof DOMException && error.name === "AbortError")) {
                message.error(error instanceof Error ? error.message : "导出失败");
            }
        } finally {
            finishExport();
        }
    }, [defaultBaseTitle, draft, finishExport, message, nodes, projectId, reusableRender, runRender]);

    const handleExportFcpxml = useCallback(async () => {
        if (exportControllerRef.current) return;
        const controller = new AbortController();
        exportControllerRef.current = controller;
        setExporting(true);
        setExportPercent(5);
        setExportDetail("准备剪辑工程包…");
        try {
            const outcome = await exportTimelineFcpxmlPackage({
                draft,
                nodes,
                title: defaultBaseTitle,
                signal: controller.signal,
                onProgress: (percent, detail) => {
                    setExportPercent(percent);
                    setExportDetail(detail);
                },
                onSaving: () => {
                    finalizingExportRef.current = true;
                    setFinalizingExport(true);
                },
            });
            if (outcome.status === "saved") {
                message.success(`剪辑工程包已导出（${outcome.mediaCount} 个素材${outcome.subtitleCount ? `、${outcome.subtitleCount} 条字幕` : ""}），可导入达芬奇 / FCP / Premiere`);
            }
        } catch (error) {
            if (!(error instanceof DOMException && error.name === "AbortError")) {
                message.error(error instanceof Error ? error.message : "剪辑工程包导出失败");
            }
        } finally {
            finishExport();
        }
    }, [defaultBaseTitle, draft, finishExport, message, nodes]);

    const handleCreateAssembledNode = useCallback(async () => {
        if (exportControllerRef.current) return;
        try {
            const outcome = await runRender();
            finalizingExportRef.current = true;
            setFinalizingExport(true);
            setExportDetail("正在保存新片段");
            const nextTitle = `${defaultBaseTitle}-新片段`;
            let created: CanvasNodeData | null = null;
            if (outcome.mode === "native") {
                if (!onCreateAssembledNodeFromResource) throw new Error("当前视图不支持直接绑定渲染结果");
                created = await onCreateAssembledNodeFromResource({
                    resourceId: outcome.resourceId,
                    title: nextTitle,
                    durationMs: outcome.durationMs,
                    width: outcome.width,
                    height: outcome.height,
                    size: outcome.size,
                });
            } else {
                created = await onCreateAssembledNode(outcome.blob, nextTitle);
            }
            if (created) message.success("已生成新视频片段并放到画布，可继续编辑字幕与样式");
        } catch (error) {
            if (!(error instanceof DOMException && error.name === "AbortError")) {
                message.error(error instanceof Error ? error.message : "生成新片段失败");
            }
        } finally {
            finishExport();
        }
    }, [defaultBaseTitle, finishExport, message, onCreateAssembledNode, onCreateAssembledNodeFromResource, runRender]);

    const abortExport = useCallback(() => {
        if (!finalizingExportRef.current) exportControllerRef.current?.abort();
    }, []);

    return {
        exporting,
        finalizingExport,
        exportPercent,
        exportDetail,
        savedPath,
        hasUnsavedRender: Boolean(reusableRender),
        canSaveRenderAs: isWailsNativeShell(),
        isExportBusy: () => Boolean(exportControllerRef.current),
        isFinalizingExport: () => finalizingExportRef.current,
        abortExport,
        handleExport,
        handleExportFcpxml,
        handleCreateAssembledNode,
    };
}
