import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { cineloomDisplayText } from "@/lib/cineloom-brand";
import { PluginCard } from "@/pages/plugins/plugin-card";
import { PluginMarkdown } from "@/pages/plugins/plugin-markdown";

test("market card rebrands remote descriptions without renaming the package", () => {
    const desc = "把 ComfyUI 接进 BeefTV：兼容 beeftv-plugin-comfyui、@beeftv/plugin-sdk 和 `beeftv plugin init`。";
    const html = renderToStaticMarkup(<PluginCard name="RunningHub" description={desc}
        sourceLabel="第三方" status="未安装" onOpen={() => {}} actions={null} />);
    expect(html).toContain("接进 CineLoom");
    expect(html).toContain("beeftv-plugin-comfyui");
    expect(html).toContain("@beeftv/plugin-sdk");
    expect(html).toContain("beeftv plugin init");
    expect(cineloomDisplayText("beeftv画布 / BeefTV. / BeefTV.app / https://github.com/org/BeefTV?host=BeefTV")).toBe(
        "CineLoom画布 / CineLoom. / BeefTV.app / https://github.com/org/BeefTV?host=BeefTV");
});

test("plugin guide rebrands prose but keeps exact links, commands and protocol", () => {
    const html = renderToStaticMarkup(<PluginMarkdown source={[
        "# 在 BeefTV 开发插件",
        "[BeefTV 说明](https://example.test/BeefTV)；使用 `beeftv plugin init` 与 `beeftv.canvas`。",
        "```sh\nbeeftv plugin init sample\n```",
    ].join("\n\n")} />);
    expect(html).toContain("在 CineLoom 开发插件");
    expect(html).toContain('href="https://example.test/BeefTV"');
    expect(html).toContain("CineLoom 说明");
    expect(html).toContain("<code>beeftv plugin init</code>");
    expect(html).toContain("<code>beeftv.canvas</code>");
    expect(html).toContain("beeftv plugin init sample");
});
