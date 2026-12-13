import { describe, expect, it } from "bun:test";

import { executeCanvasUiCommand, type CanvasUiCommandBridgeTarget } from "@/pages/canvas/use-canvas-ui-command-bridge";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

function makeTarget(nodes: CanvasNodeData[], readOnly = false) {
    let openedDirectorNodeId: string | null = null;
    const noop = () => {};
    const target: CanvasUiCommandBridgeTarget = {
        readOnly,
        nodesRef: { current: nodes },
        selectedNodeIdsRef: { current: new Set() },
        pageUi: {
            getState: () => ({
                setSelectedNodeIds: noop,
                setSelectedConnectionId: noop,
                setContextMenu: noop,
                setDialogNodeId: noop,
            }),
        } as unknown as CanvasUiCommandBridgeTarget["pageUi"],
        viewportController: {
            focusCanvasNode: noop,
            fitCanvasContent: () => true,
            fitCanvasSelection: () => true,
            setZoomScale: noop,
        },
        dialogs: {
            setTimelineOpen: noop,
            setTimelineNodeId: noop,
            setPreviewNodeId: noop,
            setInfoNodeId: noop,
            setSubtitleNodeId: noop,
            setTextEditorNodeId: noop,
            setCharacterReferenceNodeId: noop,
            setScriptEditorNodeId: noop,
            setDirectorNodeId: (id) => {
                openedDirectorNodeId = id;
            },
            setDrawingNodeId: noop,
            setGenerationHistoryOpen: noop,
            setStylePickerOpen: noop,
            setNodeSearchOpen: noop,
            openTextNodeEditor: noop,
            openDrawingNode: noop,
        },
        mediaTools: {
            setSubtitleEraseNodeId: noop,
            setFrameDialogNodeId: noop,
            closeFrameDialog: noop,
            setMaskEditNodeId: noop,
            setCropNodeId: noop,
            setAnnotationNodeId: noop,
            setAngleNodeId: noop,
            setLightingNodeId: noop,
            setEmotionNodeId: noop,
            setUpscaleNodeId: noop,
        },
        requestTimelineSeek: noop,
    };
    return { target, getOpenedDirectorNodeId: () => openedDirectorNodeId };
}

describe("canvas director UI command bridge", () => {
    it("opens director workbench and dispatches capture event for director node", () => {
        const directorNode: CanvasNodeData = {
            id: "dir-1",
            type: CanvasNodeType.Director,
            title: "3D 导演台",
            position: { x: 0, y: 0 },
            width: 360,
            height: 250,
            metadata: { directorSceneId: "scene-42" },
        };
        const { target, getOpenedDirectorNodeId } = makeTarget([directorNode]);

        const dispatched: unknown[] = [];
        const prevWindow = (globalThis as { window?: unknown }).window;
        const fakeWindow: Record<string, unknown> = {
            dispatchEvent: (event: unknown) => {
                dispatched.push(event);
                return true;
            },
        };
        (globalThis as { window?: unknown }).window = fakeWindow;
        try {
            const ok = executeCanvasUiCommand(
                { id: "cmd-capture-1", action: "capture_director_shot", nodeId: "dir-1" },
                target,
            );
            expect(ok).toBe(true);
            expect(getOpenedDirectorNodeId()).toBe("dir-1");
            expect(fakeWindow.__cineloomPendingDirectorCapture).toEqual({
                nodeId: "dir-1",
                sceneId: "scene-42",
                commandId: "cmd-capture-1",
            });
            expect(dispatched.length).toBe(1);
        } finally {
            (globalThis as { window?: unknown }).window = prevWindow;
        }
    });

    it("rejects capture_director_shot on non-director nodes or read-only canvas", () => {
        const imageNode: CanvasNodeData = {
            id: "img-1",
            type: CanvasNodeType.Image,
            title: "图",
            position: { x: 0, y: 0 },
            width: 300,
            height: 200,
        };
        const directorNode: CanvasNodeData = {
            id: "dir-1",
            type: CanvasNodeType.Director,
            title: "导演台",
            position: { x: 0, y: 0 },
            width: 360,
            height: 250,
        };
        const { target: writableTarget } = makeTarget([imageNode, directorNode], false);
        expect(
            executeCanvasUiCommand({ id: "cmd-2", action: "capture_director_shot", nodeId: "img-1" }, writableTarget),
        ).toBe(false);

        const { target: readOnlyTarget } = makeTarget([directorNode], true);
        expect(
            executeCanvasUiCommand({ id: "cmd-3", action: "capture_director_shot", nodeId: "dir-1" }, readOnlyTarget),
        ).toBe(false);
    });
});
