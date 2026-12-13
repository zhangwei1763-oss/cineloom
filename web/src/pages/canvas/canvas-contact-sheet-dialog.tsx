import { Alert, App, Button, Select } from "antd";
import { ArrowDown, ArrowUp } from "lucide-react";
import { useRef, useState } from "react";
import { AppModal } from "@/components/ui/product/app-modal";
import { suggestContactSheetColumns, validContactSheetColumns } from "@/lib/canvas/contact-sheet-selection";
import { createClientId } from "@/lib/client-id";
import { executeWorkspaceOperation } from "@/services/api/operations";
import { refreshLocalCanvasProjectIfChanged, syncLocalCanvasProjectToBackend } from "@/services/local-workspace-repository";
import { flushCanvasStorePersistence } from "@/stores/canvas/use-canvas-store";
import type { CanvasNodeData } from "@/types/canvas";

export function CanvasContactSheetDialog({ canvasId, images, onClose, onCreated }: {
    canvasId: string;
    images: CanvasNodeData[];
    onClose: () => void;
    onCreated: (id: string) => void;
}) {
    const { message } = App.useApp();
    const [ordered, setOrdered] = useState(images);
    const [columns, setColumns] = useState(() => suggestContactSheetColumns(images.length));
    const [busy, setBusy] = useState(false);
    const running = useRef(false);
    const attempt = useRef<{ key: string; id: string } | null>(null);
    const [error, setError] = useState("");
    const rows = Math.ceil(ordered.length / columns);

    function move(index: number, to: number) {
        setOrdered((previous) => {
            const next = [...previous];
            [next[index], next[to]] = [next[to], next[index]];
            return next;
        });
    }

    async function compose() {
        if (running.current) return;
        running.current = true;
        setBusy(true);
        setError("");
        try {
            await flushCanvasStorePersistence();
            await syncLocalCanvasProjectToBackend(canvasId);
            const { result } = await executeWorkspaceOperation<{ revision: number }>("canvas.digest", { params: { canvasId } });
            const args = { canvasId, nodeIds: ordered.map(node => node.id), columns, rows, expectedRevision: result.revision };
            const key = JSON.stringify(args);
            if (attempt.current?.key !== key) attempt.current = { key, id: `contact-sheet:${createClientId()}` };
            const { result: grid } = await executeWorkspaceOperation<{ nodeId: string }>(
                "canvas.image.contact_sheet", { opId: attempt.current.id, params: args },
            );
            // The server receipt is authoritative even if refreshing the local view fails.
            try {
                await refreshLocalCanvasProjectIfChanged(canvasId);
                onCreated(grid.nodeId);
                message.success("宫格图已保存到画布");
            } catch {
                message.info("宫格图已保存，重新打开画布即可查看");
            }
            onClose();
        } catch (err) {
            setError(err instanceof Error ? err.message : "拼接失败，请重试");
        } finally {
            running.current = false;
            setBusy(false);
        }
    }

    return <AppModal open title="拼接宫格图" width={460} scrollBody
        onCancel={() => { if (!running.current) onClose(); }} onOk={() => void compose()}
        okText="拼接并保存" cancelText="取消" confirmLoading={busy} cancelButtonProps={{ disabled: busy }}
        closable={!busy} keyboard={!busy} mask={{ closable: !busy }}>
        <div className="flex items-center gap-3">
            <label htmlFor="contact-sheet-columns">列数</label>
            <Select id="contact-sheet-columns" className="w-24" value={columns} disabled={busy} onChange={setColumns}
                options={validContactSheetColumns(ordered.length).map(value => ({ value, label: `${value} 列` }))} />
            <span className="text-muted-foreground">{columns} 列 × {rows} 行 · {ordered.length} 张</span>
        </div>
        <p className="mt-3 text-muted-foreground">按下列顺序，从左到右、从上到下无损拼成 PNG。</p>
        <ol className="mt-2 list-none p-0">
            {ordered.map((node, index) => <li key={node.id} className="flex min-w-0 items-center gap-2 py-1">
                <span className="w-6 shrink-0 tabular-nums">{index + 1}.</span>
                <span className="min-w-0 flex-1 truncate" title={node.title}>{node.title || "未命名图片"}</span>
                <Button type="text" size="small" aria-label={`上移第 ${index + 1} 张`} icon={<ArrowUp size={15} />}
                    disabled={busy || index === 0} onClick={() => move(index, index - 1)} />
                <Button type="text" size="small" aria-label={`下移第 ${index + 1} 张`} icon={<ArrowDown size={15} />}
                    disabled={busy || index === ordered.length - 1} onClick={() => move(index, index + 1)} />
            </li>)}
        </ol>
        {error ? <Alert className="mt-2" showIcon type="error" message={error} /> : null}
    </AppModal>;
}
