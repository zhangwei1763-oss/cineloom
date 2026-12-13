import { nanoid } from "nanoid";
import { getActiveUserScope } from "@/lib/user-scope";
import { decodeChannelModel, isBuiltinBeefTVChannel, resolveModelChannel, type AiConfig } from "@/stores/use-config-store";
import { prepareBackendToolGenerationTask, parseBackendGenerationResult, runBackendToolGenerationTask } from "./api/generation-task";
import { createGenerationTask, findGenerationTaskByOperation, waitForGenerationTask } from "./api/task-center";
import { submitGenerationCommand } from "./api/generation-submission";

const plugin = "beeftv-plugin-ai-art-critique";
const runPattern = /^critique-local-[\w-]{21}$/;
const keyPart = /^[A-Za-z0-9_-]{1,38}$/;

export function usesCustomCritiqueRoute(pluginId: string, kind: string, config: AiConfig, model: string) {
    if (pluginId !== plugin || kind !== "art-critique") return false;
    if (!model) throw new Error("请先在模型配置中选择支持图片理解的默认文本模型。");
    const channel = resolveModelChannel(config, model);
    const decoded = decodeChannelModel(model);
    if (!config.channels.some(item => item.id === channel.id) ||
        (decoded && decoded.channelId !== channel.id && !channel.legacyIds?.includes(decoded.channelId)) ||
        !channel.models.includes(decoded?.model || model) || channel.enabled === false) {
        throw new Error("当前文本模型对应的渠道已停用或不存在，请重新选择默认文本模型。");
    }
    return channel.scope !== "system" && !isBuiltinBeefTVChannel(channel);
}

type Options = {
    projectId?: string;
    runId?: string;
    identity: Record<string, string>;
    signal: AbortSignal;
    onRun?: (id: string) => void;
};
type Request = Parameters<typeof runBackendToolGenerationTask>[0];
const taskApi = { create: createGenerationTask, find: findGenerationTaskByOperation, wait: waitForGenerationTask };
export const isCustomCritiqueRun = (id?: string) => Boolean(id && runPattern.test(id));

/** Uses the same local queue as ordinary custom-channel generation. The plugin's
 * explicit Start click authorizes this analysis; each stage has one receipt. */
export class CustomCritiqueExecution {
    private run: string;
    private scope = getActiveUserScope();
    private disposed = false;
    private published = false;

    constructor(private opts: Options, private config: AiConfig, private api = taskApi) {
        if (!opts.projectId || !keyPart.test(opts.identity.nodeId || "")) throw new Error("当前画布未就绪，请重新打开画布再开始批改。");
        if (opts.runId && !isCustomCritiqueRun(opts.runId)) throw new Error("上次分析走的是受管渠道，不能换渠道续跑。请点「重新批改」开始新分析。");
        this.run = opts.runId || `critique-local-${nanoid()}`;
    }

    private isLive() {
        return !this.disposed && !this.opts.signal.aborted && this.scope === getActiveUserScope();
    }

    execute = async (request: Request) => {
        this.opts.signal.throwIfAborted();
        if (!this.isLive()) throw new DOMException("分析已停止", "AbortError");
        const meta = request.metadata;
        const stage = meta?.stage || "";
        if (!/^[A-Za-z0-9_-]{1,48}$/.test(stage) || meta?.nodeId !== this.opts.identity.nodeId ||
            request.config.model !== this.config.model) {
            throw new Error("分析的阶段、节点或模型已变化，请重新开始。");
        }
        const operationId = `art:${this.run}:${this.opts.identity.nodeId}:${stage}`;
        const projectId = this.opts.projectId!;
        if (!this.published) {
            this.published = true;
            this.opts.onRun?.(this.run);
        }
        const find = () => this.api.find(operationId, projectId, this.opts.signal);
        // Fetch prior receipts before constructing or submitting. A failed task
        // is still the authoritative receipt and is never silently replaced.
        const previous = await find();
        if (!this.isLive()) throw new DOMException("分析已停止", "AbortError");
        let task = previous;
        if (!task) {
            const prepared = prepareBackendToolGenerationTask({ ...request, config: this.config, signal: this.opts.signal });
            task = await submitGenerationCommand({
                ...prepared, projectId, input: {
                    ...prepared.input,
                    metadata: { ...meta, source: "art-critique", clientOperationId: operationId },
                },
            }, operationId, input => this.api.create(input, { signal: this.opts.signal }), find, () => this.isLive());
        }
        if (!this.isLive()) throw new DOMException("分析已停止", "AbortError");
        request.onTaskCreated?.(task);
        const done = await this.api.wait(task.id, { signal: this.opts.signal, initialTask: task, onTextDelta: request.onDelta });
        if (!this.isLive()) throw new DOMException("分析已停止", "AbortError");
        const result = parseBackendGenerationResult(done);
        return { content: result.text || "", toolCalls: result.toolCalls || [] };
    };

    dispose() { this.disposed = true; }
}
