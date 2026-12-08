import { useCallback, useRef, useState } from "react";
import { buildCanvasMediaDownloadFileName } from "@/lib/canvas/canvas-media-download";
import { getContextResourceNodes } from "@/lib/canvas/canvas-resource-references";
import { canvasVideoCompositionInput } from "@/lib/canvas/canvas-video-linked-audio";
import { exportVideoMp4 } from "@/lib/canvas/canvas-video-merge";
import { saveOwnedOrBrowserVideoBlob } from "@/services/desktop-media-save";
import type { CanvasNodeData } from "@/types/canvas";
import type { UseCanvasVideoToolsOptions } from "./use-canvas-video-tools";

type ExportOptions = Pick<UseCanvasVideoToolsOptions, "nodesRef" | "connectionsRef" | "beginMediaOperation" | "startUploadStatus" | "message">;

export function useCanvasVideoExport({ nodesRef, connectionsRef, beginMediaOperation, startUploadStatus, message }: ExportOptions) {
    const running = useRef(false);
    const [exportingVideo, setExportingVideo] = useState(false);
    const exportVideoNode = useCallback(async (node: CanvasNodeData) => {
        if (running.current || (!node.metadata?.content && !node.metadata?.storageKey)) return;
        const operation = beginMediaOperation();
        if (!operation.isCurrent()) return;
        running.current = true;
        setExportingVideo(true);
        const progress = startUploadStatus("导出 MP4", "读取视频与连接的音频", 3);
        try {
            const upstream = getContextResourceNodes(node.id, nodesRef.current, connectionsRef.current);
            const blob = await operation.wait(exportVideoMp4(canvasVideoCompositionInput(node, upstream), (value) => {
                if (value.phase === "encoding") operation.run(() => progress.update("正在编码 MP4", 2));
            }, operation.signal));
            const fileName = buildCanvasMediaDownloadFileName(node).replace(/\.[^.]+$/, ".mp4");
            progress.update("保存 MP4 文件", 3);
            const status = await operation.wait(saveOwnedOrBrowserVideoBlob(fileName, blob));
            progress.done(status === "cancelled" ? "已取消保存" : "MP4 已导出");
        } catch (error) {
            if (!operation.isCurrent()) return;
            const reason = error instanceof Error ? error.message : "MP4 导出失败";
            progress.fail(reason);
            message.error(reason);
        } finally {
            operation.dispose();
            running.current = false;
            setExportingVideo(false);
        }
    }, [beginMediaOperation, connectionsRef, message, nodesRef, startUploadStatus]);

    return { exportingVideo, exportVideoNode };
}
