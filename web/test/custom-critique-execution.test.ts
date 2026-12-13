import { expect, test } from "bun:test";
import { createModelChannel, defaultConfig, encodeChannelModel } from "@/stores/use-config-store";
import { CustomCritiqueExecution, usesCustomCritiqueRoute } from "@/services/custom-critique-execution";
import type { GenerationTask, CreateTaskInput } from "@/services/api/task-center";

const model = encodeChannelModel("my-channel", "vision-model");
const config = { ...defaultConfig, model, channels: [createModelChannel({
    id: "my-channel", models: ["vision-model"], baseUrl: "https://provider.example/v1",
    apiFormat: "openai", interfaceType: "chat-completion", apiKey: "fixture-not-real",
})] };
const runId = "critique-local-abcdefghijklmnopqrstu";
const nodeId = "node-fixture";
const opts = { projectId: "canvas-fixture", runId, identity: { nodeId }, signal: new AbortController().signal };
const request = {
    config, prompt: "测试阶段", toolChoice: "auto" as const, tools: [],
    messages: [{ role: "user", content: [{ type: "image_url", image_url: { url: "resource:fixture-image" } }] }] as const,
    metadata: { source: "art-critique", nodeId, stage: "review_art_color" },
};
const createRequest = () => ({ ...request, messages: [{ ...request.messages[0], content: [...request.messages[0].content] }] });
const done = { id: "task-fixture", status: "succeeded", resultJson: JSON.stringify({ text: "fixture result", toolCalls: [] }) } as unknown as GenerationTask;

test("only the critique plugin can use its local custom route; stale selection does not fall back", () => {
    const id = "beeftv-plugin-ai-art-critique";
    expect(usesCustomCritiqueRoute(id, "art-critique", config, model)).toBe(true);
    expect(usesCustomCritiqueRoute("another-plugin", "art-critique", config, model)).toBe(false);
    expect(usesCustomCritiqueRoute(id, "art-critique", { ...config, channels: config.channels.map(c => ({ ...c, scope: "system" })) }, model)).toBe(false);
    expect(() => usesCustomCritiqueRoute(id, "art-critique", config, encodeChannelModel("wrong", "vision-model"))).toThrow("已停用或不存在");
    expect(() => new CustomCritiqueExecution({ ...opts, runId: "old-managed-receipt" }, config)).toThrow("不能换渠道续跑");
});

test("uses ordinary task queue and reuses the exact stage receipt when reopened", async () => {
    let storage: GenerationTask | undefined;
    let submitted: CreateTaskInput | undefined;
    let calls = 0;
    const api = {
        async create(input: CreateTaskInput) { calls++; submitted = input; return storage = done; },
        async find(operationId: string, canvas: string) {
            expect(operationId).toBe(`art:${runId}:${nodeId}:review_art_color`);
            expect(canvas).toBe(opts.projectId!);
            return storage;
        },
        async wait(id: string) { expect(id).toBe(done.id); return done; },
    };
    const first = new CustomCritiqueExecution(opts, config, api);
    expect((await first.execute(createRequest())).content).toBe("fixture result");
    const input = submitted?.input as Record<string, unknown>;
    expect((input.config as Record<string, unknown>).baseUrl).toBe("https://provider.example/v1");
    expect(input.referenceImages).toEqual([{ storageKey: "resource:fixture-image" }]);
    expect(submitted?.projectId).toBe(opts.projectId!);
    const second = new CustomCritiqueExecution(opts, config, api);
    expect((await second.execute(createRequest())).content).toBe("fixture result");
    expect(calls).toBe(1);
    await expect(second.execute({ ...createRequest(), metadata: { ...request.metadata, nodeId: "other-node" } })).rejects.toThrow("节点或模型已变化");
});
