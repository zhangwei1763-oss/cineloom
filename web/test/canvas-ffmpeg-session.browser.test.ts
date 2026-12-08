import { afterAll, beforeAll, expect, test } from "bun:test";
import { chromium, type Browser, type Page } from "playwright";
import { build } from "vite";
import { existsSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve, sep } from "node:path";
import { spawnSync } from "node:child_process";

const enabled = process.env.BEEFTV_BROWSER_WORKER_TEST === "1";
let browser: Browser, server: ReturnType<typeof Bun.serve>, dir: string, base: string;

const run = (args: string[]) => {
    const result = spawnSync("ffmpeg", ["-hide_banner", "-y", ...args], { cwd: dir, maxBuffer: 16 * 1024 * 1024 });
    if (result.status !== 0) throw new Error(result.stderr.toString());
    return result.stdout;
};

beforeAll(async () => {
    if (!enabled) return;
    dir = mkdtempSync(join(tmpdir(), "beeftv-canvas-ffmpeg-"));
    run(["-f", "lavfi", "-i", "color=red:s=160x90:r=25:d=0.4", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-an", "v0.mp4"]);
    run(["-f", "lavfi", "-i", "color=green:s=90x160:r=30:d=0.4", "-itsoffset", "0.10", "-f", "lavfi", "-i", "sine=f=880:r=44100:d=0.3", "-c:a", "aac", "-c:v", "libx264", "-pix_fmt", "yuv420p", "v1.mp4"]);
    run(["-f", "lavfi", "-i", "color=blue:s=160x90:r=25:d=0.4", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-an", "v2.mp4"]);
    run(["-f", "lavfi", "-i", "sine=f=440:r=48000:d=0.6", "voice.wav"]);
    const dist = join(dir, "dist");
    await build({
        configFile: false,
        root: resolve(import.meta.dir, ".."),
        cacheDir: join(dir, "vite-cache"),
        publicDir: false,
        logLevel: "error",
        define: { __BEEFTV_HEAVY_MEDIA_ENABLED__: "true", __APP_VERSION__: '"test"', __APP_CHANGELOG__: '""' },
        resolve: { alias: { "@": resolve(import.meta.dir, "../src") } },
        build: { outDir: dist, emptyOutDir: true, rolldownOptions: { input: resolve(import.meta.dir, "fixtures/canvas-ffmpeg-session-harness.html") } },
    });
    server = Bun.serve({
        hostname: "127.0.0.1",
        port: 0,
        fetch(request) {
            const path = new URL(request.url).pathname;
            if (/^\/fixtures\/(?:v[012]\.mp4|voice\.wav)$/.test(path)) return new Response(Bun.file(join(dir, path.split("/").pop()!)));
            const file = path === "/" ? join(dist, "test/fixtures/canvas-ffmpeg-session-harness.html") : resolve(dist, "." + path);
            return file.startsWith(dist + sep) ? new Response(Bun.file(file)) : new Response("Not found", { status: 404 });
        },
    });
    base = server.url.toString();
    const executablePath = [process.env.CHROME_PATH, "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"].find((path): path is string => Boolean(path && existsSync(path)));
    browser = await chromium.launch({ executablePath, headless: true });
}, 90_000);

afterAll(async () => {
    await browser?.close();
    server?.stop(true);
    if (dir) rmSync(dir, { recursive: true, force: true });
});

async function pageFor(cancelOnFirstExec = false) {
    const page = await browser.newPage();
    page.on("pageerror", (error) => console.error("fixture page error:", error.message));
    await page.route("**/*", (route) => new URL(route.request().url()).hostname === "127.0.0.1" ? route.continue() : route.abort());
    await page.addInitScript((cancelOnFirstExec) => {
        const receipt = { started: 0, terminated: 0, exec: 0 };
        const NativeWorker = window.Worker;
        window.Worker = class extends NativeWorker {
            constructor(url: string | URL, options?: WorkerOptions) { super(url, options); receipt.started += 1; }
            postMessage(message: unknown, transfer: Transferable[] = []) {
                const isExec = message && typeof message === "object" && (message as { type?: string }).type === "EXEC";
                if (isExec) receipt.exec += 1;
                super.postMessage(message, transfer);
                if (isExec && cancelOnFirstExec && receipt.exec === 1) {
                    // Abort in this turn, before the tiny fixture can finish encoding.
                    queueMicrotask(() => (window as unknown as { canvasFfmpeg: { cancel: () => void } }).canvasFfmpeg.cancel());
                }
            }
            terminate() { receipt.terminated += 1; super.terminate(); }
        };
        Object.assign(window, { workerReceipt: receipt });
    }, cancelOnFirstExec);
    await page.goto(base);
    await page.waitForFunction(() => Boolean((window as { canvasFfmpeg?: unknown }).canvasFfmpeg));
    return page;
}

async function receipt(page: Page) {
    return page.evaluate(() => ({
        ...(window as unknown as { workerReceipt: { started: number; terminated: number; exec: number } }).workerReceipt,
        ...(window as unknown as { canvasFfmpeg: { receipt: { error: string; done: boolean; bytes: number; queuedAborted: boolean } } }).canvasFfmpeg.receipt,
    }));
}

test.skipIf(!enabled)("real merge worker cancel terminates and retry succeeds", async () => {
    const page = await pageFor(true);
    try {
        const error = await page.evaluate(() => (window as unknown as { canvasFfmpeg: { run: () => Promise<number> } }).canvasFfmpeg.run()
            .then(() => "", (cause: unknown) => (cause as Error).name));
        expect(error).toBe("AbortError");
        expect((await receipt(page)).terminated).toBeGreaterThanOrEqual(1);
        const retry = page.evaluate(() => (window as unknown as { canvasFfmpeg: { run: () => Promise<number> } }).canvasFfmpeg.run());
        const bytes = await retry;
        expect(bytes).toBeGreaterThan(1000);
        const value = await receipt(page);
        expect(value.done).toBe(true);
        expect(value.terminated).toBeGreaterThanOrEqual(1);
        expect(value.started).toBeGreaterThanOrEqual(2);
    } finally {
        await page.close();
    }
}, 120_000);

test.skipIf(!enabled)("real queued merge cancel leaves the active worker running", async () => {
    const page = await pageFor();
    try {
        const bytes = await page.evaluate(() => (window as unknown as { canvasFfmpeg: { runQueuedCancel: () => Promise<number> } }).canvasFfmpeg.runQueuedCancel());
        expect(bytes).toBeGreaterThan(1000);
        const value = await receipt(page);
        expect(value.queuedAborted).toBe(true);
        expect(value.done).toBe(true);
        expect(value.error).toBe("");
    } finally {
        await page.close();
    }
}, 120_000);

function toneAt(pcm: Buffer, frequency: number, second: number) {
    const rate = 48_000;
    let real = 0;
    let imaginary = 0;
    const window = 2_400;
    for (let i = 0; i < window; i += 1) {
        const sample = pcm.readInt16LE((Math.round(second * rate) + i) * 2) / 32768;
        const angle = 2 * Math.PI * i * frequency / rate;
        real += sample * Math.cos(angle);
        imaginary += sample * Math.sin(angle);
    }
    return Math.hypot(real, imaginary) * 2 / window;
}

test.skipIf(!enabled)("WASM MP4 composition aligns linked, native and silent audio with picture boundaries", async () => {
    const page = await pageFor();
    try {
        for (const single of [false, true]) {
            const bytes = await page.evaluate((one) => (window as unknown as { canvasFfmpeg: { renderMixed: (single: boolean) => Promise<number[]> } }).canvasFfmpeg.renderMixed(one), single);
            const output = single ? "single.mp4" : "mixed.mp4";
            writeFileSync(join(dir, output), Buffer.from(bytes));
            const probe = spawnSync("ffprobe", ["-v", "error", "-show_entries", "stream=codec_name,width,height,duration", "-of", "json", output], { cwd: dir });
            expect(probe.status).toBe(0);
            const { streams } = JSON.parse(probe.stdout.toString());
            expect(streams.map(({ codec_name }: { codec_name: string }) => codec_name)).toEqual(["h264", "aac"]);
            expect(streams[0]).toMatchObject(single ? { width: 90, height: 160 } : { width: 160, height: 90 });
            expect(Number(streams[0].duration)).toBeCloseTo(single ? 0.4 : 1.2, 2);
            const pcm = run(["-i", output, "-vn", "-f", "s16le", "-ac", "1", "-ar", "48000", "pipe:1"]);
            expect(pcm.length / (2 * 48_000)).toBeCloseTo(single ? 0.4 : 1.2, 1);
            if (single) {
                // The export mixes both sources and truncates the longer linked track.
                expect(toneAt(pcm, 440, 0.15)).toBeGreaterThan(0.035);
                expect(toneAt(pcm, 880, 0.15)).toBeGreaterThan(0.035);
            } else {
                expect(toneAt(pcm, 440, 0.10)).toBeGreaterThan(0.035);
                expect(toneAt(pcm, 440, 0.33)).toBeLessThan(0.01);
                expect(toneAt(pcm, 880, 0.41)).toBeLessThan(0.01);
                expect(toneAt(pcm, 880, 0.55)).toBeGreaterThan(0.035);
                expect(toneAt(pcm, 440, 0.45)).toBeLessThan(0.01);
                expect(toneAt(pcm, 880, 0.90)).toBeLessThan(0.01);
            }
        }
    } finally {
        await page.close();
    }
}, 120_000);
