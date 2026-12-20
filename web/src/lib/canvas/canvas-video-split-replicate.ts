import { nanoid } from "nanoid";

import { NODE_DEFAULT_SIZE } from "@/constant/canvas";
import { imageMetadata, videoMetadata } from "@/lib/canvas/canvas-generation-task-sync";
import { fitNodeSize, VIDEO_NODE_MAX_SIZE } from "@/lib/canvas/canvas-node-size";
import { mediaResultMetadata } from "@/lib/canvas/canvas-node-semantics";
import { resourceFileUrl, resourceStorageKey, type SplitResourceVideoSegmentItem } from "@/services/api/resources";
import {
    CanvasNodeType,
    type CanvasConnection,
    type CanvasNodeData,
    type CanvasVideoEditOperation,
    type CanvasVideoFidelityMeta,
    type CanvasVideoFidelityReferenceMode,
} from "@/types/canvas";
import {
    entityKindLabel,
    formatEntityBibleMarkdown,
    isGenericSpeakerPlaceholder,
    type ExtractedEntityFrameRef,
    type VideoExtractedEntity,
    type VideoPlotAnalysisResult,
    type VideoShotPlotAnalysis,
} from "@/lib/canvas/canvas-video-plot-analysis";

export type VideoSplitReplicateWorkflowMode = "fidelity" | "fast";

export type VideoSplitReplicateOptions = {
    /** 默认由弹窗建议 "fidelity"（保真复刻）；旧调用省略时按 "fast" 兼容。 */
    workflowMode?: VideoSplitReplicateWorkflowMode;
    mode: "scenes" | "fixed";
    segmentSeconds: number;
    supportedSeconds?: number[];
    maxSegments: number;
    model: string;
    ratio: string;
    referenceImageNodeId?: string;
    /** 保真复刻下分离「换主体」与「换画风」，默认全保留原片。 */
    replaceSubject?: boolean;
    replaceStyle?: boolean;
    /** 保真复刻的显式参考策略，禁止把强起始图与原视频混送。 */
    fidelityReferenceMode?: CanvasVideoFidelityReferenceMode;
    /** 共享视觉设定（跨镜锁定场景、光影、画风，禁止各镜重写）。 */
    sharedVisualBible?: string;
    /** 1-based 代表镜序号（默认第 1 镜）；代表镜通过后再继续后续镜。 */
    representativeShotIndex?: number;
    generateAudio: boolean;
    includeTranscript: boolean;
    /** 是否用多模态模型先理解原片画面、剧情与每镜动作再编译提示词（默认开启）。 */
    analyzePlot?: boolean;
    /** 多模态剧情理解模型（留空则自动使用全局默认文本/视觉模型）。 */
    plotAnalysisModel?: string;
    userInstruction: string;
    autoGenerate: boolean;
    /** 为 true 时仅排队代表镜，不一次性批量扣费提交全部镜。 */
    representativeOnly?: boolean;
};

export type SplitReplicateGraphResult = {
    batchId: string;
    segmentNodes: CanvasNodeData[];
    openingFrameNodes: CanvasNodeData[];
    storyboardNodes: CanvasNodeData[];
    entityAssetNodes: CanvasNodeData[];
    replicateNodes: CanvasNodeData[];
    representativeNode?: CanvasNodeData;
    nodes: CanvasNodeData[];
    connections: CanvasConnection[];
};

export function inferSplitReplicateRatio(width?: number, height?: number): string {
    if (!width || !height || width <= 0 || height <= 0) return "9:16";
    const ratio = width / height;
    if (ratio < 0.68) return "9:16";
    if (ratio < 0.9) return "3:4";
    if (ratio <= 1.12) return "1:1";
    if (ratio <= 1.48) return "4:3";
    return "16:9";
}

function resolveShotEntities(
    shotIndex: number,
    plot: VideoShotPlotAnalysis | undefined,
    allEntities: VideoExtractedEntity[] | undefined,
): VideoExtractedEntity[] {
    if (!allEntities || allEntities.length === 0) return [];
    const featured = new Set((plot?.featuredEntities || []).map((n) => n.trim().toLowerCase()).filter(Boolean));
    if (featured.size > 0) {
        const matched = allEntities.filter(
            (e) => featured.has(e.name.trim().toLowerCase()) || e.bestShotIndex === shotIndex,
        );
        if (matched.length > 0) return matched;
    }
    const byShot = allEntities.filter((e) => e.bestShotIndex === shotIndex);
    return byShot.length > 0 ? byShot : allEntities.slice(0, 6);
}

function formatStoryboardBeatsLines(plot: VideoShotPlotAnalysis | undefined, hasStoryboardImage: boolean): string[] {
    const beats = plot?.beats;
    const lines: string[] = [];
    if (beats && (beats.beat1Start || beats.beat2EarlyMid || beats.beat3LateMid || beats.beat4End)) {
        const header = hasStoryboardImage
            ? "【九宫格动作推进时间轴（第1段锁死 @图片1 起势，随后严格沿 @图片2 九宫格 2→3→4→5→6→7→8→9 演绎全过程）】"
            : "【分阶段动作推进时间轴（按时间顺序演绎）】";
        lines.push(header);
        if (beats.beat1Start) {
            lines.push(hasStoryboardImage
                ? `- 起势阶段（0–1.5秒·锁死 @图片1 原构图起势，对应格1–格2）：${beats.beat1Start}`
                : `- 起势阶段（格1–格2）：${beats.beat1Start}`);
        }
        if (beats.beat2EarlyMid) lines.push(`- 展开阶段（对应 @图片2 格3–格4）：${beats.beat2EarlyMid}`);
        if (beats.beat3LateMid) lines.push(`- 高潮转折（对应 @图片2 格5–格7）：${beats.beat3LateMid}`);
        if (beats.beat4End) lines.push(`- 收尾落点（对应 @图片2 格8–格9）：${beats.beat4End}`);
    } else if (plot?.actionProgression) {
        lines.push(`【本镜剧情与动作推进】${plot.actionProgression}`);
    }
    return lines;
}

function formatShotEntitiesBlock(
    entities: VideoExtractedEntity[],
    replaceSubject: boolean,
): string {
    if (entities.length === 0) return "";
    const rows = entities.map((e) => {
        const tag = entityKindLabel(e.kind);
        const role = e.roleInPlot ? `（${e.roleInPlot}）` : "";
        return `- [${tag}] ${e.name}${role}：${e.appearance}`;
    });
    const note = replaceSubject
        ? "（主角外观改按替换参考图，其余配角、动物、场景与核心道具严格保持上述形象与材质）"
        : "（所有人物、动物、场景与核心道具的外观、配色与材质严格保持一致，不漂移不换装）";
    return `【本镜登场形象与参考锚点】${note}\n${rows.join("\n")}`;
}

function formatCharacterActionsBlock(
    plot: VideoShotPlotAnalysis | undefined,
    entities: VideoExtractedEntity[] | undefined,
): string {
    const actions = plot?.characterActions || [];
    if (actions.length > 0) {
        const rows = actions.map((item) => `- 角色【${item.actor}】的动作：${item.actionDetail}`);
        return `【每个角色的精准动作指令（必须逐一精准执行）】\n${rows.join("\n")}`;
    }
    const actors = (entities || []).filter((e) => e.kind === "character" || e.kind === "animal");
    if (actors.length > 0 && plot?.actionProgression) {
        const names = actors.map((a) => `【${a.name}】`).join("、");
        return `【每个角色的精准动作指令（必须逐一精准执行）】\n- 登场角色 ${names} 按以下轨迹协作完成动作：${plot.actionProgression}`;
    }
    return "";
}

function formatCameraPlanBlock(plot: VideoShotPlotAnalysis | undefined): string {
    const plan = plot?.cameraPlan;
    if (plan && (plan.startShot || plan.movementTrajectory || plan.lensAndFocus || plan.endShot)) {
        const rows: string[] = [];
        if (plan.startShot) rows.push(`- 起幅机位与景别：${plan.startShot}`);
        if (plan.movementTrajectory) rows.push(`- 运镜轨迹与速度（格1→格9）：${plan.movementTrajectory}`);
        if (plan.lensAndFocus) rows.push(`- 焦段与焦点变化：${plan.lensAndFocus}`);
        if (plan.endShot) rows.push(`- 落幅构图（格9）：${plan.endShot}`);
        return `【运镜设计（镜头怎么走）】\n${rows.join("\n")}`;
    }
    if (plot?.cameraMovement) {
        return `【运镜】${plot.cameraMovement}`;
    }
    return "";
}

function splitDialogueSentences(raw: string): string[] {
    const cleaned = raw.replace(/\s+/g, " ").trim();
    if (!cleaned) return [];
    const matched = cleaned.match(/[^。！？!?；;]+[。！？!?；;]*/gu) || [];
    const parts = matched.map((s) => s.trim()).filter(Boolean);
    return parts.length > 0 ? parts : [cleaned];
}

function parseExplicitSpeakerPrefix(sentence: string): { speaker: string; text: string } | null {
    const bracketed = sentence.match(/^【([^】]{1,24})】\s*[：:]?\s*(.+)$/);
    if (bracketed) {
        const speaker = bracketed[1].trim();
        const text = bracketed[2].trim();
        if (speaker && text && !isGenericSpeakerPlaceholder(speaker)) {
            return { speaker, text };
        }
    }
    const colon = sentence.match(/^([^\s：:「」“”"']{1,16})[：:]\s*(.+)$/);
    if (colon) {
        const speaker = colon[1].trim();
        const text = colon[2].trim();
        if (speaker && text && !isGenericSpeakerPlaceholder(speaker)) {
            return { speaker, text };
        }
    }
    return null;
}

function collectActingEntityNames(
    plot: VideoShotPlotAnalysis | undefined,
    entities: VideoExtractedEntity[] | undefined,
): string[] {
    const names: string[] = [];
    const seen = new Set<string>();
    const push = (raw: string | undefined) => {
        const name = (raw || "").trim();
        if (!name || isGenericSpeakerPlaceholder(name)) return;
        const key = name.toLowerCase();
        if (seen.has(key)) return;
        seen.add(key);
        names.push(name);
    };
    for (const ent of entities || []) {
        if (ent.kind === "character" || ent.kind === "animal") push(ent.name);
    }
    for (const act of plot?.characterActions || []) {
        push(act.actor);
    }
    return names;
}

function formatAttributedDialogueRow(input: {
    speaker: string;
    text: string;
    beat?: string;
    delivery?: string;
    otherActors: string[];
}): string {
    const beatTag = input.beat ? `[${input.beat}] ` : "";
    const delivery = input.delivery ? `（${input.delivery}）` : "";
    if (/旁白|画外音/.test(input.speaker)) {
        return `- ${beatTag}由「${input.speaker}」画外音配音：“${input.text}”${delivery}（画面内角色保持闭口，不配说话口型）`;
    }
    const silentGuard = input.otherActors.length > 0
        ? `；此时其他角色（${input.otherActors.map((n) => `「${n}」`).join("、")}）保持闭口听话或做反应动作，严禁把这句台词分配给${input.otherActors.map((n) => `「${n}」`).join("或")}说出`
        : `；必须由「${input.speaker}」本人开口、口型与台词逐字同步，严禁改成画外音`;
    return `- ${beatTag}由「${input.speaker}」开口说出：“${input.text}”${delivery}${silentGuard}`;
}

function formatDialogueLinesBlock(
    plot: VideoShotPlotAnalysis | undefined,
    fallbackDialogue: string | undefined,
    entities: VideoExtractedEntity[] | undefined,
): string {
    const actingNames = collectActingEntityNames(plot, entities);
    const singleActingName = actingNames.length === 1 ? actingNames[0] : "";
    const lines = plot?.dialogueLines || [];
    if (lines.length > 0) {
        const rows = lines.map((item) => {
            const explicit = parseExplicitSpeakerPrefix(item.text);
            const rawSpeaker = !isGenericSpeakerPlaceholder(item.speaker)
                ? item.speaker.trim()
                : (explicit?.speaker || singleActingName);
            const cleanText = explicit ? explicit.text : item.text;
            if (rawSpeaker) {
                const otherActors = actingNames.filter((n) => n !== rawSpeaker);
                return formatAttributedDialogueRow({
                    speaker: rawSpeaker,
                    text: cleanText,
                    beat: item.beat,
                    delivery: item.delivery,
                    otherActors,
                });
            }
            const beatTag = item.beat ? `[${item.beat}] ` : "";
            const delivery = item.delivery ? `（${item.delivery}）` : "";
            return `- ${beatTag}原台词：“${cleanText}”${delivery}——请严格对应原片该时间点实际张嘴/发声的角色（人物或动物）开口配口型，切勿误配给沉默角色`;
        });
        const allAttributed = lines.every((item) => {
            const explicit = parseExplicitSpeakerPrefix(item.text);
            return !isGenericSpeakerPlaceholder(item.speaker) || Boolean(explicit?.speaker || singleActingName);
        });
        const header = allAttributed
            ? "【角色对白与精准归属（必须严格按指定角色发声，严禁张冠李戴）】"
            : "【本镜原台词与对白表演（请核对具体说话角色）】";
        return `${header}\n${rows.join("\n")}`;
    }
    const dialogue = (fallbackDialogue || "").trim();
    if (dialogue) {
        const sentences = splitDialogueSentences(dialogue);
        let attributedCount = 0;
        const rows = sentences.map((sentence) => {
            const explicit = parseExplicitSpeakerPrefix(sentence);
            const speaker = explicit?.speaker || singleActingName;
            const text = explicit ? explicit.text : sentence;
            if (speaker) {
                attributedCount += 1;
                const otherActors = actingNames.filter((n) => n !== speaker);
                return formatAttributedDialogueRow({ speaker, text, otherActors });
            }
            return `- 原台词：“${text}”——请结合原片画面中实际张嘴/发声的角色（人物或动物）开口说出并同步口型，切勿误配给其他沉默角色（可在生成前改写为「具体角色名：台词」以强制锁定说话人）`;
        });
        const header = attributedCount === sentences.length
            ? "【角色对白与精准归属（必须严格按指定角色发声，严禁张冠李戴）】"
            : "【本镜原台词（尚未解析出具体说话角色，生成前可注明「角色名：台词」）】";
        return `${header}\n${rows.join("\n")}`;
    }
    return "";
}

export function buildSplitReplicateSegmentPrompt(input: {
    index: number;
    total: number;
    dialogue?: string;
    userInstruction?: string;
    hasReferenceImage?: boolean;
    generateAudio: boolean;
    overallPlot?: string;
    plot?: VideoShotPlotAnalysis;
    entities?: VideoExtractedEntity[];
}): string {
    const parts: string[] = [];
    if (input.hasReferenceImage) {
        parts.push(`参考 @视频1 的动作表演、运镜节奏与剪辑节拍（第 ${input.index}/${input.total} 段），将主体人物/产品与视觉风格替换为 @图片1。`);
    } else {
        parts.push(`参考 @视频1 的镜头构图、人物动作、运镜节奏与情绪张力（第 ${input.index}/${input.total} 段）进行高还原复刻。`);
    }
    const overallPlot = (input.overallPlot || "").trim();
    if (overallPlot) {
        parts.push(`【全片剧情】${overallPlot}`);
    }
    if (input.plot?.sceneSummary) {
        parts.push(`【本段画面】${input.plot.sceneSummary}`);
    }
    parts.push(...formatStoryboardBeatsLines(input.plot, false));
    const actionsBlock = formatCharacterActionsBlock(input.plot, input.entities);
    if (actionsBlock) {
        parts.push(actionsBlock);
    }
    const entitiesBlock = formatShotEntitiesBlock(input.entities || [], Boolean(input.hasReferenceImage));
    if (entitiesBlock) {
        parts.push(entitiesBlock);
    }
    const cameraBlock = formatCameraPlanBlock(input.plot);
    if (cameraBlock) {
        parts.push(cameraBlock);
    }
    const extra = (input.userInstruction || "").trim();
    if (extra) {
        parts.push(extra.endsWith("。") || extra.endsWith(".") ? extra : `${extra}。`);
    }
    const dialogueBlock = formatDialogueLinesBlock(input.plot, input.dialogue, input.entities);
    if (dialogueBlock) {
        parts.push(dialogueBlock);
    }
    if (input.generateAudio) {
        parts.push("同步生成清晰自然的人声对白、动作音效与环境氛围声。");
    } else {
        parts.push("仅生成纯画面，无需配音与对白（静音出片，便于后期叠原片音轨）。");
    }
    return parts.join("\n");
}

export function resolveFidelityLockAndReplace(input: {
    replaceSubject: boolean;
    replaceStyle: boolean;
    hasHelperImage: boolean;
}): { lockedItems: string[]; replacedItems: string[] } {
    const lockedItems: string[] = [];
    const replacedItems: string[] = [];
    if (input.replaceSubject) {
        replacedItems.push(input.hasHelperImage ? "主体人物/产品（按参考图替换）" : "主体人物/产品");
    } else {
        lockedItems.push("原片主体与服化道");
    }
    lockedItems.push("原片布景与机位构图");
    if (input.replaceStyle) {
        replacedItems.push(input.hasHelperImage ? "画风与影调（按参考图替换）" : "画风与影调");
    } else {
        lockedItems.push("原片光影、色调与画风");
    }
    lockedItems.push("原片画幅与动作节奏");
    return { lockedItems, replacedItems };
}

/**
 * Deterministic prompt compiler for「保真复刻」shots.
 * Explicitly numbers attached media roles so each shot shares one visual bible
 * and never rewrites style independently.
 */
export function compileFidelityShotPrompt(input: {
    index: number;
    total: number;
    rangeLabel: string;
    targetClipDurationMs: number;
    boundaryKind: "start" | "scene_cut" | "duration_split";
    referenceMode: CanvasVideoFidelityReferenceMode;
    hasOpeningFrame: boolean;
    hasStoryboardImage?: boolean;
    hasHelperImage: boolean;
    entityReferenceLabel?: string;
    replaceSubject: boolean;
    replaceStyle: boolean;
    sharedVisualBible?: string;
    overallPlot?: string;
    plot?: VideoShotPlotAnalysis;
    entities?: VideoExtractedEntity[];
    dialogue?: string;
    userInstruction?: string;
    generateAudio: boolean;
}): string {
    const { lockedItems, replacedItems } = resolveFidelityLockAndReplace({
        replaceSubject: input.replaceSubject,
        replaceStyle: input.replaceStyle,
        hasHelperImage: input.hasHelperImage,
    });
    const parts: string[] = [];
    const boundaryText = input.boundaryKind === "scene_cut"
        ? "硬切新机位（以本镜开场画面起拍，不承接上一镜尾帧）"
        : input.boundaryKind === "duration_split"
            ? "连续动作拆段（建议待前一段通过后用真尾帧接力）"
            : "开场第一镜";
    parts.push(`【镜头计划 · 第 ${input.index}/${input.total} 镜｜原片 ${input.rangeLabel}｜目标剪辑约 ${(input.targetClipDurationMs / 1000).toFixed(1)}s】${boundaryText}。`);

    const usesStoryboard = input.referenceMode === "start_and_storyboard" && Boolean(input.hasStoryboardImage);

    if (input.referenceMode === "video_motion_ref") {
        parts.push("【附件角色 · 原片动作参考】@视频1 为本段原片动作与运镜参考（未启用首帧约束）。");
        if (input.hasHelperImage) {
            const roleDesc = input.replaceSubject && !input.replaceStyle
                ? "仅用于替换主体外观，保持原片布景与光影"
                : !input.replaceSubject && input.replaceStyle
                    ? "仅用于参考画风与色调，保持原片主体与布景"
                    : "作为主体/风格参考";
            parts.push(`@图片1 ${roleDesc}。`);
        }
    } else if (input.hasOpeningFrame && usesStoryboard) {
        parts.push("【附件角色 · 开场帧 + 九宫格动作推演】@图片1 为本镜唯一开场首帧（硬锚定），@图片2 为按行从左到右 1→2→3→4→5→6→7→8→9 排列的 3×3 九宫格连续动作推演图，用于完整还原全段每个角色的精细动作过程、镜头运动及中途入画的人物/动物/场景/道具外观。");
        parts.push("【开场首帧硬锚定（第 0–1.5 秒）】视频第 1 帧必须 100% 锁死 @图片1 的原构图、景别、人脸/动物五官、服化道与光影布局；前 1–1.5 秒严格停留在 @图片1 的当前画面内自然展开起始微动作，严禁跳过 @图片1 直接切到 @图片2 第 1 格或更换主体服饰/镜头景别！起势完成后，再依次沿 @图片2 九宫格 2→3→4→5→6→7→8→9 完整推进动作全过程。");
        parts.push("【九宫格用法铁律】@图片2 仅作 1→9 动作轨迹与登场形象的外观参考，严禁输出九宫格、四宫格、分屏、画中画、黑边网格线或 1–9 数字角标！最终视频必须是单一全屏连续实拍画面，从 @图片1 的单帧画面自然展开。");
        if (input.hasHelperImage) {
            const roleDesc = input.replaceSubject && !input.replaceStyle
                ? "仅作主体外观替换参考（只换主角，保留 @图片1/@图片2 中的配角、动物、原布景和打光）"
                : !input.replaceSubject && input.replaceStyle
                    ? "仅作画风与色彩参考（保留 @图片1/@图片2 的人物、动物、空间与动作）"
                    : "作为主体/画风辅助参考图";
            parts.push(`@图片3 ${roleDesc}。`);
        } else if (input.entityReferenceLabel) {
            parts.push(`@图片3 为本镜中途登场的关键形象高清参考帧（${input.entityReferenceLabel}），确保该形象入画时外貌、毛色/服饰与原片高度一致。`);
        }
    } else if (input.hasOpeningFrame) {
        parts.push("【附件角色 · 保真开场】@图片1 为本镜起始开场画面，严格贴合该画面的布景、光影、机位与人物位置自然展开动作，不要突然跳切或重画背景。");
        if (input.referenceMode === "start_and_references" && input.hasHelperImage) {
            const roleDesc = input.replaceSubject && !input.replaceStyle
                ? "仅作主体外观参考（只换人物/产品，不要破坏 @图片1 的原布景和打光）"
                : !input.replaceSubject && input.replaceStyle
                    ? "仅作画风与色彩参考（保留 @图片1 的主体与空间结构）"
                    : "作为辅助参考图";
            parts.push(`@图片2 ${roleDesc}。`);
        } else if (input.entityReferenceLabel) {
            parts.push(`@图片2 为本镜登场关键形象参考帧（${input.entityReferenceLabel}），确保该人物/动物/场景的外观与原片一致。`);
        }
    } else if (input.hasHelperImage) {
        parts.push("【附件角色 · 仅参考图】@图片1 为画面参考图（未锁定首帧）。");
    }

    const overallPlot = (input.overallPlot || "").trim();
    if (overallPlot) {
        parts.push(`【全片剧情脉络】${overallPlot}`);
    }
    if (input.plot?.sceneSummary) {
        parts.push(`【本镜画面与构图】${input.plot.sceneSummary}`);
    }
    parts.push(...formatStoryboardBeatsLines(input.plot, usesStoryboard));
    const actionsBlock = formatCharacterActionsBlock(input.plot, input.entities);
    if (actionsBlock) {
        parts.push(actionsBlock);
    }
    const cameraBlock = formatCameraPlanBlock(input.plot);
    if (cameraBlock) {
        parts.push(cameraBlock);
    }
    const dialogueBlock = formatDialogueLinesBlock(input.plot, input.dialogue, input.entities);
    if (dialogueBlock) {
        parts.push(dialogueBlock);
    }
    const entitiesBlock = formatShotEntitiesBlock(input.entities || [], input.replaceSubject);
    if (entitiesBlock) {
        parts.push(entitiesBlock);
    }
    if (input.plot?.endState) {
        parts.push(`【本镜收尾状态】${input.plot.endState}`);
    }

    parts.push(`【锁定项】${lockedItems.join("、")}。`);
    if (replacedItems.length > 0) {
        parts.push(`【替换项】${replacedItems.join("、")}。`);
    }
    const bible = (input.sharedVisualBible || "").trim();
    if (bible) {
        parts.push(`【共享视觉设定】${bible}`);
    }
    const extra = (input.userInstruction || "").trim();
    if (extra) {
        parts.push(`【本镜补充要求】${extra.endsWith("。") || extra.endsWith(".") ? extra : `${extra}。`}`);
    }
    if (input.generateAudio) {
        parts.push("【声音】同步生成自然清晰的人声、动作音效与环境氛围声。");
    } else {
        parts.push("【声音】仅生成纯画面，不生成对白、配音或音效（便于后期叠原片音轨）。");
    }
    return parts.join("\n");
}

function formatRangeLabel(startMs: number, endMs: number): string {
    const startSec = (startMs / 1000).toFixed(1);
    const endSec = (endMs / 1000).toFixed(1);
    return `${startSec}s–${endSec}s`;
}

export function clampSplitReplicateSeconds(durationMs: number, supportedSeconds?: number[]): string {
    if (supportedSeconds?.length) {
        const legal = supportedSeconds.find(seconds => seconds * 1000 >= durationMs);
        if (!legal) throw new Error("片段超出模型时长上限，请重新拆段");
        return String(legal);
    }
    const rounded = Math.round((durationMs || 5000) / 1000);
    const clamped = Math.max(4, Math.min(10, rounded));
    return String(clamped);
}

/**
 * Builds the connected graph to the right of `sourceNode`:
 * - Fast mode: sourceNode -> 第 N 段原片 (segmentNode) -> 第 N 段复刻 (replicateNode)
 * - Fidelity mode:
 *     sourceNode -> 第 N 段原片 (segmentNode) -> [第 N 镜开场帧 (openingFrameNode)] -> 第 N 镜保真复刻 (replicateNode)
 *   Never mixes start_frame + source segment video in the same request.
 */
export function buildSplitReplicateGraph(
    sourceNode: CanvasNodeData,
    segments: SplitResourceVideoSegmentItem[],
    options: VideoSplitReplicateOptions,
    hasReferenceImage: boolean,
    plotAnalysis?: VideoPlotAnalysisResult | null,
    entityFrameRefs: ExtractedEntityFrameRef[] = [],
): SplitReplicateGraphResult {
    const workflowMode: VideoSplitReplicateWorkflowMode = options.workflowMode || "fast";
    const batchId = `rep-${nanoid(8)}`;
    const segmentNodes: CanvasNodeData[] = [];
    const openingFrameNodes: CanvasNodeData[] = [];
    const storyboardNodes: CanvasNodeData[] = [];
    const entityAssetNodes: CanvasNodeData[] = [];
    const replicateNodes: CanvasNodeData[] = [];
    const connections: CanvasConnection[] = [];

    const total = segments.length;
    const baseWidth = sourceNode.metadata?.naturalWidth || sourceNode.width || 720;
    const baseHeight = sourceNode.metadata?.naturalHeight || sourceNode.height || 1280;
    const nodeSize = fitNodeSize(baseWidth, baseHeight, VIDEO_NODE_MAX_SIZE.width, VIDEO_NODE_MAX_SIZE.height);
    const frameSize = fitNodeSize(baseWidth, baseHeight, VIDEO_NODE_MAX_SIZE.width * 0.72, VIDEO_NODE_MAX_SIZE.height * 0.72);
    const hasAnyStoryboard = workflowMode === "fidelity" && segments.some((s) => Boolean(s.storyboardSheet?.resource?.id));

    const colGap = 100;
    const rowGap = 48;
    const col1X = sourceNode.position.x + sourceNode.width + colGap;
    const colFrameX = col1X + nodeSize.width + colGap;
    const colStoryboardX = colFrameX + frameSize.width + colGap;
    const colRepX = workflowMode === "fidelity"
        ? (hasAnyStoryboard ? colStoryboardX + frameSize.width + colGap : colFrameX + frameSize.width + colGap)
        : col1X + nodeSize.width + colGap;
    const baseTitle = (sourceNode.title || "视频").slice(0, 16);

    const replaceSubject = Boolean(options.replaceSubject);
    const replaceStyle = Boolean(options.replaceStyle);
    const repShotIndex = Math.max(1, Math.min(total || 1, options.representativeShotIndex || 1));
    const effectiveVisualBible = (options.sharedVisualBible || "").trim() || (plotAnalysis?.sharedVisualBible || "").trim();
    const overallPlot = (plotAnalysis?.overallPlot || "").trim();

    // Materialize extracted character/animal/scene/prop bible & clean reference frames in a neat top shelf.
    const entityNodeByShot = new Map<number, { node: CanvasNodeData; label: string }>();
    if (plotAnalysis && (plotAnalysis.entities.length > 0 || plotAnalysis.overallPlot)) {
        const bibleContent = formatEntityBibleMarkdown(plotAnalysis);
        const textSpec = NODE_DEFAULT_SIZE[CanvasNodeType.Text];
        const shelfY = sourceNode.position.y - Math.max(textSpec.height, frameSize.height) - 88;
        let shelfX = col1X;
        if (bibleContent) {
            const bibleId = nanoid();
            const bibleNode: CanvasNodeData = {
                id: bibleId,
                type: CanvasNodeType.Text,
                title: `${baseTitle} · 原片剧情与形象参考档案`,
                position: { x: shelfX, y: shelfY },
                width: Math.max(textSpec.width, 360),
                height: Math.max(textSpec.height, 260),
                metadata: {
                    content: bibleContent,
                    status: "success",
                    fontSize: 13,
                    generatedFromNodeId: sourceNode.id,
                },
            };
            entityAssetNodes.push(bibleNode);
            connections.push({ id: nanoid(), fromNodeId: sourceNode.id, toNodeId: bibleId });
            shelfX += bibleNode.width + 48;
        }
        for (const ref of entityFrameRefs) {
            const res = ref.frame.resource;
            if (!res?.id) continue;
            const entNodeId = nanoid();
            const label = `${entityKindLabel(ref.entity.kind)}·${ref.entity.name}`;
            const entNode: CanvasNodeData = {
                id: entNodeId,
                type: CanvasNodeType.Image,
                title: `形象参考 · ${label}（第${ref.shotIndex}镜·格${ref.tileIndex}）`,
                position: { x: shelfX, y: shelfY },
                width: frameSize.width,
                height: frameSize.height,
                metadata: mediaResultMetadata("derived", {
                    ...imageMetadata({
                        url: res.publicUrl || resourceFileUrl(res.id),
                        storageKey: resourceStorageKey(res.id),
                        bytes: res.size || 0,
                        mimeType: res.mimeType || "image/png",
                        width: res.width || baseWidth,
                        height: res.height || baseHeight,
                    }),
                    status: "success",
                    prompt: `[${entityKindLabel(ref.entity.kind)}] ${ref.entity.name}：${ref.entity.appearance}`,
                    generatedFromNodeId: sourceNode.id,
                }),
            };
            entityAssetNodes.push(entNode);
            connections.push({ id: nanoid(), fromNodeId: sourceNode.id, toNodeId: entNodeId });
            // Attach non-opening entity frames (e.g. animal or second character entering mid-shot) to that shot.
            if (ref.tileIndex > 1 && !entityNodeByShot.has(ref.shotIndex)) {
                entityNodeByShot.set(ref.shotIndex, { node: entNode, label });
            }
            shelfX += frameSize.width + 36;
        }
    }

    let representativeNode: CanvasNodeData | undefined;

    segments.forEach((seg, idx) => {
        const y = sourceNode.position.y + idx * (Math.max(nodeSize.height, frameSize.height) + rowGap);
        const segId = nanoid();
        const repId = nanoid();
        const rangeLabel = formatRangeLabel(seg.startMs, seg.endMs);
        const segResource = seg.resource;
        const segUploaded = {
            url: segResource.publicUrl || resourceFileUrl(segResource.id),
            storageKey: resourceStorageKey(segResource.id),
            bytes: segResource.size || 0,
            mimeType: segResource.mimeType || "video/mp4",
            width: segResource.width || baseWidth,
            height: segResource.height || baseHeight,
            durationMs: segResource.durationMs || seg.durationMs,
        };
        const segDialogue = (seg.dialogue || "").trim();
        const boundaryKind = seg.startKind || (idx === 0 ? "start" : options.mode === "fixed" ? "duration_split" : "scene_cut");
        const targetClipDurationMs = seg.durationMs || segResource.durationMs || 5000;
        const shotPlot = plotAnalysis?.shots.get(seg.index);
        const shotEntities = resolveShotEntities(seg.index, shotPlot, plotAnalysis?.entities);
        const plotSummaryMeta = shotPlot || overallPlot
            ? {
                overallPlot: overallPlot || undefined,
                sceneSummary: shotPlot?.sceneSummary || undefined,
                actionProgression: shotPlot?.actionProgression || undefined,
                beats: shotPlot?.beats,
                characterActions: shotPlot?.characterActions?.length ? shotPlot.characterActions : undefined,
                cameraPlan: shotPlot?.cameraPlan,
                dialogueLines: shotPlot?.dialogueLines?.length ? shotPlot.dialogueLines : undefined,
                featuredEntities: shotPlot?.featuredEntities?.length ? shotPlot.featuredEntities : undefined,
                cameraMovement: shotPlot?.cameraMovement || undefined,
                endState: shotPlot?.endState || undefined,
                analyzedByModel: plotAnalysis?.modelUsed || undefined,
            }
            : undefined;

        const segPromptParts: string[] = [];
        if (shotPlot?.actionProgression) {
            segPromptParts.push(`剧情动作：${shotPlot.actionProgression}`);
        } else if (shotPlot?.sceneSummary) {
            segPromptParts.push(`画面：${shotPlot.sceneSummary}`);
        }
        if (segDialogue) {
            segPromptParts.push(`原台词：${segDialogue}`);
        }
        const segmentNode: CanvasNodeData = {
            id: segId,
            type: CanvasNodeType.Video,
            title: `${baseTitle} · 第 ${seg.index} 段原片 (${rangeLabel})`,
            position: { x: col1X, y },
            width: nodeSize.width,
            height: nodeSize.height,
            metadata: mediaResultMetadata("derived", {
                ...videoMetadata(segUploaded),
                status: "success",
                prompt: segPromptParts.length > 0 ? segPromptParts.join("\n") : `原片第 ${seg.index} 段（${rangeLabel}）`,
                generatedFromNodeId: sourceNode.id,
                videoSegmentSourceNodeId: sourceNode.id,
                videoSegmentStartMs: seg.startMs,
                videoSegmentEndMs: seg.endMs,
                videoSegmentIndex: seg.index,
            }),
        };
        segmentNodes.push(segmentNode);
        connections.push({ id: nanoid(), fromNodeId: sourceNode.id, toNodeId: segId });

        if (workflowMode === "fast") {
            const prompt = buildSplitReplicateSegmentPrompt({
                index: seg.index,
                total,
                dialogue: segDialogue,
                userInstruction: options.userInstruction,
                hasReferenceImage,
                generateAudio: options.generateAudio,
                overallPlot,
                plot: shotPlot,
                entities: shotEntities,
            });
            const fidelityMeta: CanvasVideoFidelityMeta = {
                workflowMode: "fast",
                batchId,
                shotIndex: seg.index,
                shotTotal: total,
                sourceVideoNodeId: sourceNode.id,
                sourceSegmentNodeId: segId,
                sourceRangeMs: { startMs: seg.startMs, endMs: seg.endMs },
                targetClipDurationMs,
                boundaryKind,
                referenceMode: "video_motion_ref",
                lockedItems: ["原片动作与运镜节奏"],
                replacedItems: hasReferenceImage ? ["按参考图替换主体与画风"] : [],
                sentImageNodeIds: hasReferenceImage && options.referenceImageNodeId ? [options.referenceImageNodeId] : [],
                sharedVisualBible: effectiveVisualBible || undefined,
                reviewState: "pending",
                ...(plotSummaryMeta ? { plotSummary: plotSummaryMeta } : {}),
            };
            const replicateNode: CanvasNodeData = {
                id: repId,
                type: CanvasNodeType.Video,
                title: `第 ${seg.index} 段复刻 (${rangeLabel})`,
                position: { x: colRepX, y },
                width: nodeSize.width,
                height: nodeSize.height,
                metadata: {
                    status: "idle",
                    prompt,
                    composerContent: prompt,
                    model: options.model,
                    size: options.ratio,
                    seconds: clampSplitReplicateSeconds(targetClipDurationMs, options.supportedSeconds),
                    generateAudio: options.generateAudio ? "true" : "false",
                    watermark: "false",
                    draft: "false",
                    generationMode: "video",
                    generatedFromNodeId: segId,
                    videoFidelityMeta: fidelityMeta,
                },
            };
            replicateNodes.push(replicateNode);
            connections.push({ id: nanoid(), fromNodeId: segId, toNodeId: repId });
            if (hasReferenceImage && options.referenceImageNodeId) {
                connections.push({ id: nanoid(), fromNodeId: options.referenceImageNodeId, toNodeId: repId });
            }
            if (seg.index === repShotIndex) representativeNode = replicateNode;
            return;
        }

        // Fidelity mode: create opening frame + 2x2 storyboard grid nodes and wire strict, non-conflicting roles.
        let openingFrameNode: CanvasNodeData | null = null;
        if (seg.openingFrame?.resource?.id) {
            const frameRes = seg.openingFrame.resource;
            const frameId = nanoid();
            openingFrameNode = {
                id: frameId,
                type: CanvasNodeType.Image,
                title: `第 ${seg.index} 镜原片开场帧`,
                position: { x: colFrameX, y },
                width: frameSize.width,
                height: frameSize.height,
                metadata: mediaResultMetadata("derived", {
                    ...imageMetadata({
                        url: frameRes.publicUrl || resourceFileUrl(frameRes.id),
                        storageKey: resourceStorageKey(frameRes.id),
                        bytes: frameRes.size || 0,
                        mimeType: frameRes.mimeType || "image/png",
                        width: frameRes.width || baseWidth,
                        height: frameRes.height || baseHeight,
                    }),
                    status: "success",
                    prompt: `第 ${seg.index} 镜开场锚点帧（${(seg.openingFrame.timeMs / 1000).toFixed(2)}s）`,
                    videoFrameSourceNodeId: segId,
                    videoFrameTimeMs: seg.openingFrame.timeMs,
                    generatedFromNodeId: segId,
                }),
            };
            openingFrameNodes.push(openingFrameNode);
            connections.push({ id: nanoid(), fromNodeId: segId, toNodeId: frameId });
        }

        let storyboardNode: CanvasNodeData | null = null;
        if (seg.storyboardSheet?.resource?.id) {
            const sbRes = seg.storyboardSheet.resource;
            const sbId = nanoid();
            storyboardNode = {
                id: sbId,
                type: CanvasNodeType.Image,
                title: `第 ${seg.index} 镜九宫格剧情图`,
                position: { x: colStoryboardX, y },
                width: frameSize.width,
                height: frameSize.height,
                metadata: mediaResultMetadata("derived", {
                    ...imageMetadata({
                        url: sbRes.publicUrl || resourceFileUrl(sbRes.id),
                        storageKey: resourceStorageKey(sbRes.id),
                        bytes: sbRes.size || 0,
                        mimeType: sbRes.mimeType || "image/jpeg",
                        width: sbRes.width || baseWidth,
                        height: sbRes.height || baseHeight,
                    }),
                    status: "success",
                    prompt: `第 ${seg.index} 镜 3×3 九宫格动作推演图（按 1→9 时间顺序展示完整动作过程与登场形象，严禁输出分屏）`,
                    videoFrameSourceNodeId: segId,
                    generatedFromNodeId: segId,
                }),
            };
            storyboardNodes.push(storyboardNode);
            connections.push({ id: nanoid(), fromNodeId: segId, toNodeId: sbId });
        }

        const requestedMode = options.fidelityReferenceMode
            || (storyboardNode ? "start_and_storyboard" : hasReferenceImage ? "start_and_references" : "start_frame");
        let effectiveMode: CanvasVideoFidelityReferenceMode = requestedMode;
        if (effectiveMode === "start_and_storyboard" && !storyboardNode) {
            effectiveMode = hasReferenceImage ? "start_and_references" : "start_frame";
        }
        if (effectiveMode !== "video_motion_ref" && !openingFrameNode) {
            effectiveMode = hasReferenceImage ? "reference_only" : "video_motion_ref";
        }
        if (effectiveMode === "start_and_references" && !hasReferenceImage) {
            effectiveMode = "start_frame";
        }

        const shotEntityRef = entityNodeByShot.get(seg.index);
        const attachHelperImage = hasReferenceImage && Boolean(options.referenceImageNodeId)
            && (effectiveMode === "start_and_storyboard" || effectiveMode === "start_and_references" || effectiveMode === "reference_only" || effectiveMode === "video_motion_ref");
        const attachShotEntityRef = !attachHelperImage
            && Boolean(shotEntityRef)
            && (effectiveMode === "start_and_storyboard" || effectiveMode === "start_frame");

        const { lockedItems, replacedItems } = resolveFidelityLockAndReplace({
            replaceSubject,
            replaceStyle,
            hasHelperImage: attachHelperImage,
        });
        const prompt = compileFidelityShotPrompt({
            index: seg.index,
            total,
            rangeLabel,
            targetClipDurationMs,
            boundaryKind,
            referenceMode: effectiveMode,
            hasOpeningFrame: Boolean(openingFrameNode),
            hasStoryboardImage: Boolean(storyboardNode) && effectiveMode === "start_and_storyboard",
            hasHelperImage: attachHelperImage,
            entityReferenceLabel: attachShotEntityRef ? shotEntityRef?.label : undefined,
            replaceSubject,
            replaceStyle,
            sharedVisualBible: effectiveVisualBible,
            overallPlot,
            plot: shotPlot,
            entities: shotEntities,
            dialogue: segDialogue,
            userInstruction: options.userInstruction,
            generateAudio: options.generateAudio,
        });

        const sentImageNodeIds: string[] = [];
        let videoStartFrameNodeId: string | undefined;
        let videoEditOperation: CanvasVideoEditOperation | undefined;

        if (effectiveMode === "video_motion_ref") {
            videoEditOperation = "reference_to_video";
            connections.push({ id: nanoid(), fromNodeId: segId, toNodeId: repId });
            if (attachHelperImage && options.referenceImageNodeId) {
                connections.push({ id: nanoid(), fromNodeId: options.referenceImageNodeId, toNodeId: repId });
                sentImageNodeIds.push(options.referenceImageNodeId);
            }
        } else if (openingFrameNode && effectiveMode === "start_and_storyboard" && storyboardNode) {
            videoStartFrameNodeId = openingFrameNode.id;
            videoEditOperation = "image_to_video";
            connections.push({ id: nanoid(), fromNodeId: openingFrameNode.id, toNodeId: repId });
            sentImageNodeIds.push(openingFrameNode.id);
            connections.push({ id: nanoid(), fromNodeId: storyboardNode.id, toNodeId: repId });
            sentImageNodeIds.push(storyboardNode.id);
            if (attachHelperImage && options.referenceImageNodeId) {
                connections.push({ id: nanoid(), fromNodeId: options.referenceImageNodeId, toNodeId: repId });
                sentImageNodeIds.push(options.referenceImageNodeId);
            } else if (attachShotEntityRef && shotEntityRef) {
                connections.push({ id: nanoid(), fromNodeId: shotEntityRef.node.id, toNodeId: repId });
                sentImageNodeIds.push(shotEntityRef.node.id);
            }
        } else if (openingFrameNode && (effectiveMode === "start_frame" || effectiveMode === "start_and_references")) {
            videoStartFrameNodeId = openingFrameNode.id;
            videoEditOperation = "image_to_video";
            connections.push({ id: nanoid(), fromNodeId: openingFrameNode.id, toNodeId: repId });
            sentImageNodeIds.push(openingFrameNode.id);
            if (effectiveMode === "start_and_references" && attachHelperImage && options.referenceImageNodeId) {
                connections.push({ id: nanoid(), fromNodeId: options.referenceImageNodeId, toNodeId: repId });
                sentImageNodeIds.push(options.referenceImageNodeId);
            } else if (attachShotEntityRef && shotEntityRef) {
                connections.push({ id: nanoid(), fromNodeId: shotEntityRef.node.id, toNodeId: repId });
                sentImageNodeIds.push(shotEntityRef.node.id);
            }
        } else if (attachHelperImage && options.referenceImageNodeId) {
            connections.push({ id: nanoid(), fromNodeId: options.referenceImageNodeId, toNodeId: repId });
            sentImageNodeIds.push(options.referenceImageNodeId);
        }

        const isRepresentative = seg.index === repShotIndex;
        const fidelityMeta: CanvasVideoFidelityMeta = {
            workflowMode: "fidelity",
            batchId,
            shotIndex: seg.index,
            shotTotal: total,
            sourceVideoNodeId: sourceNode.id,
            sourceSegmentNodeId: segId,
            sourceRangeMs: { startMs: seg.startMs, endMs: seg.endMs },
            targetClipDurationMs,
            boundaryKind,
            referenceMode: effectiveMode,
            lockedItems,
            replacedItems,
            sentImageNodeIds,
            sharedVisualBible: effectiveVisualBible || undefined,
            representative: isRepresentative,
            reviewState: "pending",
            ...(plotSummaryMeta ? { plotSummary: plotSummaryMeta } : {}),
        };

        const repTitlePrefix = isRepresentative ? "★ 代表镜 · " : "";
        const replicateNode: CanvasNodeData = {
            id: repId,
            type: CanvasNodeType.Video,
            title: `${repTitlePrefix}第 ${seg.index} 镜保真复刻 (${rangeLabel})`,
            position: { x: colRepX, y },
            width: nodeSize.width,
            height: nodeSize.height,
            metadata: {
                status: "idle",
                prompt,
                composerContent: prompt,
                model: options.model,
                size: options.ratio,
                seconds: clampSplitReplicateSeconds(targetClipDurationMs, options.supportedSeconds),
                generateAudio: options.generateAudio ? "true" : "false",
                watermark: "false",
                draft: "false",
                generationMode: "video",
                generatedFromNodeId: segId,
                ...(videoStartFrameNodeId ? { videoStartFrameNodeId } : {}),
                ...(videoEditOperation ? { videoEditOperation } : {}),
                ...(sentImageNodeIds.length > 0 ? { videoReferenceOrder: sentImageNodeIds } : {}),
                videoFidelityMeta: fidelityMeta,
            },
        };
        replicateNodes.push(replicateNode);
        if (isRepresentative) representativeNode = replicateNode;
    });

    return {
        batchId,
        segmentNodes,
        openingFrameNodes,
        storyboardNodes,
        entityAssetNodes,
        replicateNodes,
        representativeNode,
        nodes: [...entityAssetNodes, ...segmentNodes, ...openingFrameNodes, ...storyboardNodes, ...replicateNodes],
        connections,
    };
}
