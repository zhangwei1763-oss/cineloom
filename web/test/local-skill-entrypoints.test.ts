import { describe, expect, test } from "bun:test";
import { Form } from "antd";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { SkillInstallForm, type InstallFormValues } from "../src/pages/skills/skill-install-form";
import { installMarketRelease } from "../src/services/api/skill-market";
import { apiClient } from "../src/services/api/request";
import { installGitHubSkill, locateInstalledSkill, syncSkill } from "../src/services/api/skills";

function LocalGitHubForm() {
    const [form] = Form.useForm<InstallFormValues>();
    return createElement(SkillInstallForm, {
        form,
        id: "local-gh",
        mode: "github",
        installing: false,
        localRuntime: true,
        onFinish: () => undefined,
    });
}

describe("local skill entrypoints", () => {
    test("renders GitHub installation fields in the local runtime and calls GitHub install/sync endpoints", async () => {
        const html = renderToStaticMarkup(createElement(LocalGitHubForm));
        for (const field of ["url", "ref", "subdir"]) {
            expect(html).toContain(`id="local-gh_${field}"`);
        }
        expect(html).toContain('aria-label="自动同步"');

        const original = apiClient.request;
        const calls: Array<{ method?: string; url?: string; timeout?: number }> = [];
        apiClient.request = (async (config) => {
            calls.push({ method: config.method, url: config.url, timeout: config.timeout });
            return { data: { code: 0, data: { skill: { skillId: "gh-1" } }, msg: "ok" }, status: 200, headers: {} };
        }) as typeof apiClient.request;
        try {
            await installGitHubSkill({ url: "https://github.com/example/skills", subdir: "demo", tag: "others", isPrivate: true, autoUpdate: true });
            await syncSkill("gh-1");
            await installMarketRelease("demo", "v1");
            expect(calls).toEqual([
                { method: "post", url: "/skills/install/github", timeout: 120_000 },
                { method: "post", url: "/skills/gh-1/sync", timeout: 120_000 },
                { method: "post", url: "/skills/market/install", timeout: 120_000 },
            ]);
        } finally {
            apiClient.request = original;
        }
    });
});

test("installation readback finds exact ID across pages and rejects missing records without posting", async () => {
    const original = apiClient.request;
    const methods: string[] = [];
    apiClient.request = (async (config) => {
        methods.push(config.method!);
        const params = new URL(config.url!, "http://localhost").searchParams;
        expect(params.get("scope")).toBe("mine");
        const first = params.get("page") === "1";
        const skill = { skillId: first ? "other" : "installed", skillName: "ai-image-generation" };
        return { data: { code: 0, data: { skills: [skill], hasMore: first } }, status: 200, headers: {} };
    }) as typeof apiClient.request;
    try {
        expect((await locateInstalledSkill("installed", 1)).page).toBe(2);
        await expect(locateInstalledSkill("missing", 1)).rejects.toThrow("尚未找到安装记录");
        expect(methods).toEqual(["get", "get", "get", "get"]);
    } finally {
        apiClient.request = original;
    }
});
