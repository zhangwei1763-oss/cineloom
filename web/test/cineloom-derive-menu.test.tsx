import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { CanvasNodeContextMenu } from "../src/components/canvas/canvas-context-menu";
import { CanvasNodeType } from "../src/types/canvas";

function render(type: string) {
    const props = {
        menu: { type: "node", nodeId: "source", x: 30, y: 60 },
        selectedCount: 1,
        node: { type, id: "source", title: "素材", metadata: { content: "local" } },
        onCard: type === CanvasNodeType.Image ? () => {} : undefined,
        onDerive: () => {},
    } as Parameters<typeof CanvasNodeContextMenu>[0];
    return renderToStaticMarkup(<CanvasNodeContextMenu {...props} />);
}

test("video exposes split and multi-format analysis without grid", () => {
    const html = render(CanvasNodeType.Video);
    expect(html).toContain("自动拆镜");
    expect(html).toContain("视频反推 · 多格式");
    expect(html).not.toContain("宫格拆图");
});
test("image exposes grid without video actions", () => {
    const html = render(CanvasNodeType.Image);
    expect(html).toContain("宫格拆图");
    expect(html).toContain("保存为主体卡");
    expect(html).not.toContain("自动拆镜");
    expect(html).not.toContain("视频反推 · 多格式");
});
