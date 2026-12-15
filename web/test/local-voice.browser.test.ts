import { afterAll, beforeAll, expect, test } from "bun:test";
import { existsSync } from "node:fs";
import { chromium, type Browser, type Page } from "playwright";

let browser: Browser;
let page: Page;
let server: ReturnType<typeof Bun.serve>;

beforeAll(async () => {
    const build = await Bun.build({
        entrypoints: [import.meta.dir + "/fixtures/local-voice-harness.tsx"],
        target: "browser",
        format: "esm",
        define: {
            "import.meta.env.DEV": "false",
            "import.meta.env.PROD": "true",
            "import.meta.env.MODE": '"production"',
            "import.meta.env.VITE_CANVAS_LOCAL_MODE": '"true"',
            "import.meta.env.VITE_CANVAS_BACKEND_URL": '"/api"',
            "process.env.NODE_ENV": '"production"',
        },
        plugins: [
            {
                name: "stub-vite-glob",
                setup(builder) {
                    builder.onResolve({ filter: /model-logo$/ }, () => ({ path: "model-logo", namespace: "test-icons" }));
                    builder.onResolve({ filter: /^@\// }, (args) => ({
                        path: Bun.resolveSync("../src/" + args.path.slice(2), import.meta.dir),
                    }));
                    builder.onLoad({ filter: /.*/, namespace: "test-icons" }, () => ({
                        contents: "export function ModelLogo() { return null; }",
                        loader: "js",
                    }));
                },
            },
        ],
    });
    if (!build.success) throw new Error(build.logs.join("\n"));
    const script = await build.outputs.find((output) => output.path.endsWith(".js"))!.text();
    const css = (await build.outputs.find((output) => output.path.endsWith(".css"))?.text()) || "";

    server = Bun.serve({
        hostname: "127.0.0.1", port: 0,
        fetch(request) {
            const path = new URL(request.url).pathname;
            if (path === "/voice.wav") {
                // Two seconds of silent PCM so the real browser decoder and play() run.
                const wav = Buffer.alloc(44 + 32000);
                wav.write("RIFF"); wav.writeUInt32LE(wav.length - 8, 4);
                wav.write("WAVEfmt ", 8); wav.writeUInt32LE(16, 16);
                wav.writeUInt16LE(1, 20); wav.writeUInt16LE(1, 22);
                wav.writeUInt32LE(8000, 24); wav.writeUInt32LE(16000, 28);
                wav.writeUInt16LE(2, 32); wav.writeUInt16LE(16, 34);
                wav.write("data", 36); wav.writeUInt32LE(32000, 40);
                return new Response(wav, { headers: { "Content-Type": "audio/wav" } });
            }
            if (path === "/app.js") return new Response(script, { headers: { "Content-Type": "text/javascript" } });
            if (path === "/app.css") return new Response(css, { headers: { "Content-Type": "text/css" } });
            return new Response(
                '<!doctype html><html><head><style>:root{--z-dialog-popover:1100}</style><meta charset="utf-8"><link rel="stylesheet" href="/app.css"></head><body><div id="root"></div><script type="module" src="/app.js"></script></body></html>',
                { headers: { "Content-Type": "text/html; charset=utf-8" } },
            );
        },
    });

    const executablePath = [process.env.CHROME_PATH, "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"].find(
        (path): path is string => Boolean(path && existsSync(path)),
    );
    browser = await chromium.launch({ headless: true, executablePath });
    page = await browser.newPage({ viewport: { width: 1280, height: 800 } });
    page.setDefaultTimeout(5000);
    page.on("pageerror", err => console.error(err.message));
    await page.goto(server.url.toString(), { waitUntil: "domcontentloaded" });
}, 120_000);

afterAll(async () => {
    await browser?.close();
    server?.stop(true);
});

test("select voice, preview, keep library mounted and switch voice", async () => {
    const button = (name: string) => page.getByRole("button", { name, exact: true });
    await page.getByRole("button", { name: /高级设置/ }).click();
    await button("音色甲").click();
    expect(await button("音色甲").getAttribute("aria-pressed")).toBe("true");
    await button("试听原声").click();
    await button("停止试听").waitFor();
    await page.locator('body[data-played$="/qVoice_A/audio"]').waitFor();
    await button("管理本地音色库").click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("button", { name: "试听原声" }).last().click();
    await dialog.getByRole("button", { name: "停止", exact: true }).waitFor();
    await page.locator('body[data-played$="/qVoice_B/audio"]').waitFor();
    await dialog.getByRole("button", { name: /选 *用/ }).click();
    await dialog.waitFor({state:"hidden"});
    expect(await button("音色乙").getAttribute("aria-pressed")).toBe("true");
}, 25000);
