import { expect, test } from "bun:test";
import { canComposeSelectedImages, CONTACT_SHEET_TOOL_ID, orderContactSheetSelection, suggestContactSheetColumns } from "@/lib/canvas/contact-sheet-selection";
import { selectionToolbarTools } from "@/lib/canvas/tool-registry/definitions/selection-toolbar-tools";
import { migrateToolbarPrefs } from "@/lib/canvas/tool-registry/tool-persistence";
import type { ToolContext } from "@/lib/canvas/tool-registry";
import type { CanvasNodeData } from "@/types/canvas";

const image = (id: string, title: string) => ({
    id, title, type: "image", metadata: { status: "success", storageKey: `resource:${id}` },
}) as CanvasNodeData;

test("the context icon follows batch connect and is scoped to multi-selected ready images", () => {
    const grid = selectionToolbarTools.find(tool => tool.id === CONTACT_SHEET_TOOL_ID)!;
    const connect = selectionToolbarTools.find(tool => tool.id === "selection-batch-connect")!;
    expect(grid.defaultOrder).toBe(connect.defaultOrder + 1);
    const prefs = { order: [connect.id, "selection-merge-videos"], hidden: [] };
    expect(migrateToolbarPrefs("selection", prefs).order).toEqual([connect.id, grid.id, "selection-merge-videos"]);
    const selectedNodes = [image("one", "镜 1"), image("two", "镜 2")];
    const ctx = { selectedCount: 2, selectedNodes, handlers: { onComposeContactSheet: () => {} } } as ToolContext;
    expect(grid.applicable?.(ctx)).toBe(true);
    expect(grid.applicable?.({ ...ctx, selectedCount: 1 })).toBe(false);
    expect(grid.applicable?.({ ...ctx, handlers: {} as ToolContext["handlers"] })).toBe(false);
    expect(canComposeSelectedImages([selectedNodes[0], { ...selectedNodes[1], type: "video" }])).toBe(false);
    expect(canComposeSelectedImages([selectedNodes[0], { ...selectedNodes[1], metadata: { status: "loading" } }])).toBe(false);
});

test("six ready images choose three columns and recognizable shot numbers are taken in order", () => {
    expect(suggestContactSheetColumns(6)).toBe(3);
    const nodes = [image("b", "镜 5｜换品试样"), image("a", "分镜 2｜换品"), image("c", "第 1 镜｜换品")];
    expect(orderContactSheetSelection(nodes, ["b", "a", "c"]).map(n => n.id)).toEqual(["c", "a", "b"]);
    const other = [image("b", "参考图 B"), image("a", "参考图 A")];
    expect(orderContactSheetSelection(other, ["a", "b"]).map(n => n.id)).toEqual(["a", "b"]);
});
