import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { CanvasAssistantHeader } from "@/pages/canvas/canvas-assistant-header";
import { CanvasAssistantPageLaunchpad } from "@/pages/canvas/canvas-assistant-page-launchpad";

const noop = () => {};

test("canvas header and assistant introduction use cineloom agent", () => {
    const header = renderToStaticMarkup(
        <MemoryRouter>
            <CanvasAssistantHeader
                isPage={false} canvasId="canvas" canvasTitle="我的画布" streaming={false}
                sessions={[]} sessionId={null} sessionsDisabled={false} sessionsMenuOpen={false}
                onSessionsMenuOpenChange={noop} onOpenBible={noop} onStartNewSession={noop}
                onActivateSession={noop} onDeleteSession={noop} onCloseSidebar={noop}
            />
        </MemoryRouter>,
    );
    const launchpad = renderToStaticMarkup(
        <CanvasAssistantPageLaunchpad activeStarterId={null} selectedSkills={[]} onSelectStarter={noop}
            notice={null} composer={null} error={null}
        />,
    );
    expect(header).toContain("<h2>cineloom agent</h2>");
    expect(launchpad).toContain("交给 cineloom agent 完成");
    expect(header + launchpad).not.toContain("BeefTV Agent");
});
