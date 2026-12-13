import { runBackendGenerationTask } from "@/services/api/generation-task";
import {
    extractResourceVideoFrames,
    resourceFileUrl,
    resourceStorageKey,
    type ExtractedVideoFrameItem,
    type SplitResourceVideoSegmentItem,
} from "@/services/api/resources";
import { selectableModelsByCapability, type AiConfig } from "@/stores/use-config-store";
import type { ReferenceImage } from "@/types/image";

export type VideoExtractedEntityKind = "character" | "animal" | "scene" | "prop";

export type StoryboardTileIndex = 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9;

export type VideoExtractedEntity = {
    kind: VideoExtractedEntityKind;
    name: string;
    appearance: string;
    roleInPlot?: string;
    bestShotIndex: number;
    bestTileIndex: StoryboardTileIndex;
};

export type VideoShotStoryboardBeats = {
    beat1Start: string;
    beat2EarlyMid: string;
    beat3LateMid: string;
    beat4End: string;
};

export type VideoShotCharacterAction = {
    actor: string;
    actionDetail: string;
};

export type VideoShotCameraPlan = {
    startShot: string;
    movementTrajectory: string;
    lensAndFocus: string;
    endShot: string;
};

export type VideoShotDialogueLine = {
    speaker: string;
    text: string;
    beat?: string;
    delivery?: string;
};

export type VideoShotPlotAnalysis = {
    index: number;
    sceneSummary: string;
    actionProgression: string;
    beats?: VideoShotStoryboardBeats;
    characterActions: VideoShotCharacterAction[];
    cameraPlan?: VideoShotCameraPlan;
    dialogueLines: VideoShotDialogueLine[];
    featuredEntities: string[];
    cameraMovement: string;
    endState: string;
};

export type VideoPlotAnalysisResult = {
    overallPlot: string;
    sharedVisualBible: string;
    entities: VideoExtractedEntity[];
    shots: Map<number, VideoShotPlotAnalysis>;
    modelUsed: string;
};

export type ExtractedEntityFrameRef = {
    entity: VideoExtractedEntity;
    shotIndex: number;
    tileIndex: StoryboardTileIndex;
    frame: ExtractedVideoFrameItem;
};

const MAX_STORYBOARD_IMAGES_PER_BATCH = 6;
const STORYBOARD_TILE_RATIOS: Record<StoryboardTileIndex, number> = {
    1: 0.04,
    2: 0.15,
    3: 0.26,
    4: 0.38,
    5: 0.50,
    6: 0.62,
    7: 0.74,
    8: 0.85,
    9: 0.94,
};

const GENERIC_SPEAKER_RE = /^(画内主讲角色|画内角色|主讲角色|画内人物|画内主角|主角|主要人物|人物|角色|说话人|说话角色|发言人|配音角色|未知|未知角色|未指定|不详|speaker|unknown|character|actor|narrator)$/i;

export function isGenericSpeakerPlaceholder(name: string | undefined): boolean {
    const cleaned = (name || "").trim();
    if (!cleaned) return true;
    return GENERIC_SPEAKER_RE.test(cleaned);
}

const PLOT_ANALYSIS_SYSTEM_PROMPT = [
    "你是一位专业的影视分镜拆解导演、动作指导、摄影指导与视觉理解助手。",
    "你会看到按时间顺序排列的视频分段 3×3 九宫格故事板图（每张图按行从左到右、角标 1→2→3→4→5→6→7→8→9 依次对应全段 4%/15%/26%/38%/50%/62%/74%/85%/94% 的连续关键帧），以及每段起止时间、Whisper 识别出的原台词与句级时间点。",
    "你的输出将直接编译为下游 AI 视频模型（Muse / Seedance）的拍摄提示词，必须满足四项硬性标准：",
    "1. 【全片形象档案 entities】：提取视频中出现的所有主要人物、配角、动物/生物、关键场景与核心道具，写出精确外观锚点（服化道颜色材质、发型年龄、动物毛色花纹体型、场景建筑光影、道具材质），并标出最清晰出现的镜号(bestShotIndex)与九宫格号(bestTileIndex: 1..9)。",
    "2. 【每句对白必须明确归属具体角色 dialogueLines（最高优先级硬要求）】：只要该段有原台词，必须把原台词逐句拆入 dialogueLines 数组。每一句的 speaker 必须直接填写 entities[].name 中具体可辨识的角色或动物名称（如「橘白猫」「黑衣斗笠女侠」），绝对禁止填写「画内主讲角色 / 画内角色 / 主角 / 人物 / 角色 / 说话人」等笼统占位词！判定谁说话时必须严格遵守三条铁律：① 动物/宠物/非人生物在奇幻/古风/萌宠短片中极常开口说人话，绝对不能默认台词一定由人类角色说出！② 优先查看该句台词时间点对应的九宫格（例如格6-格8）里是谁处于前景焦点、张嘴/抬爪/挑衅或面向对手发声；③ 结合跨镜对话轮换关系判定（例如第1镜放狠话、第2镜反呛，通常是交锋双方轮流开口，而不是同一人自言自语）；若用户在补充指令中已指定谁说哪句台词，无条件以用户指定为准。仅确属全片解说旁白时才写「旁白/画外音」。",
    "3. 【每个登场角色的精准动作拆解 characterActions（硬要求）】：本镜所有出镜的人物与动物，每一个都必须在 characterActions 里有独立条目！必须沿着九宫格 1→9 的完整变化，精准描述每个角色的肢体动作是怎么做的：起始姿势、手/臂/肩/头/躯干/步伐/爪尾的运动方向与幅度、快慢顿挫节奏、交互接触点、眼神表情变化以及衣袂/毛发/道具/特效的物理反馈，严禁笼统概括。",
    "4. 【运镜是如何做的 cameraPlan】：用精确电影摄影语言写出：①起幅机位高度/角度与景别；②沿着格1→格9的运镜轨迹、方向与快慢速度曲线；③焦段景深与移焦对象；④落幅景别与构图。",
    "要求：只输出合法 JSON，不要输出任何额外说明或注释；描述必须具体、可视化、可直接指导视频拍摄。",
].join("\n");

export function resolveVideoPlotAnalysisModel(config: AiConfig, preferredModel?: string): string {
    const explicit = (preferredModel || "").trim();
    if (explicit) return explicit;
    const textDefault = (config.textModel || "").trim();
    if (textDefault) return textDefault;
    const candidates = selectableModelsByCapability(config, "text");
    if (candidates.length > 0) return candidates[0];
    return (config.model || "").trim();
}

export function tileIndexToSegmentTimeMs(durationMs: number, tileIndex: StoryboardTileIndex): number {
    const safeDur = Math.max(200, durationMs || 5000);
    const ratio = STORYBOARD_TILE_RATIOS[tileIndex] ?? 0.38;
    const raw = Math.round(safeDur * ratio);
    return Math.max(0, Math.min(safeDur - 40, raw));
}

export function entityKindLabel(kind: VideoExtractedEntityKind): string {
    switch (kind) {
        case "character":
            return "人物";
        case "animal":
            return "动物";
        case "scene":
            return "场景";
        case "prop":
            return "道具";
    }
}

function msToNearestTileIndex(relMs: number, durationMs: number): StoryboardTileIndex {
    const safeDur = Math.max(200, durationMs || 5000);
    const ratio = Math.max(0, Math.min(1, relMs / safeDur));
    let best: StoryboardTileIndex = 1;
    let bestDist = Number.POSITIVE_INFINITY;
    ([1, 2, 3, 4, 5, 6, 7, 8, 9] as StoryboardTileIndex[]).forEach((idx) => {
        const d = Math.abs(ratio - STORYBOARD_TILE_RATIOS[idx]);
        if (d < bestDist) {
            bestDist = d;
            best = idx;
        }
    });
    return best;
}

function formatSegmentDialogueMeta(seg: SplitResourceVideoSegmentItem): string {
    const cues = (seg.dialogueCues || []).filter((c) => c && c.text.trim());
    if (cues.length > 0) {
        const segDur = seg.durationMs || Math.max(200, seg.endMs - seg.startMs);
        const parts = cues.map((cue) => {
            const s = (cue.startMs / 1000).toFixed(1);
            const e = (cue.endMs / 1000).toFixed(1);
            const t1 = msToNearestTileIndex(cue.startMs, segDur);
            const t2 = msToNearestTileIndex(cue.endMs, segDur);
            const beat = t1 === t2 ? `格${t1}` : `格${t1}-格${t2}`;
            return `[段内 ${s}s–${e}s · 对应${beat}] “${cue.text.trim()}”`;
        });
        return `｜原台词时间轴：${parts.join("；")}`;
    }
    const dialogue = (seg.dialogue || "").trim();
    return dialogue ? `｜原台词：“${dialogue}”` : "｜无明确识别台词";
}

export function buildVideoPlotAnalysisPrompt(input: {
    segments: SplitResourceVideoSegmentItem[];
    totalSegments: number;
    userInstruction?: string;
    previousPlotContext?: string;
    previousEndState?: string;
    knownEntities?: VideoExtractedEntity[];
}): string {
    const lines: string[] = [];
    lines.push(`请按顺序仔细观察随附的 ${input.segments.length} 张 3×3 九宫格故事板图（第 1 张图对应下方第一段，依此类推；每张图按行从左到右角标 1→2→3→4→5→6→7→8→9 依次对应全段 4%→94% 的完整动作帧）。`);
    if (input.previousPlotContext) {
        lines.push(`前序段落已知剧情脉络：${input.previousPlotContext}`);
    }
    if (input.previousEndState) {
        lines.push(`上一镜结束状态：${input.previousEndState}`);
    }
    if (input.knownEntities && input.knownEntities.length > 0) {
        lines.push("前序已建档的视觉形象（若本批再次出现请沿用同一名称，如有新人物/动物/场景/道具请补充）：");
        for (const ent of input.knownEntities.slice(0, 12)) {
            lines.push(`  - [${entityKindLabel(ent.kind)}] ${ent.name}：${ent.appearance}`);
        }
    }
    lines.push("各段元信息与原台词（请重点核对每句台词对应格位里是谁在张嘴/聚焦/挑衅，以及相邻镜头的对话轮换；动物/宠物也可能说人话，切勿盲目默认由人类角色说出）：");
    input.segments.forEach((seg, idx) => {
        const startSec = (seg.startMs / 1000).toFixed(1);
        const endSec = (seg.endMs / 1000).toFixed(1);
        const kindLabel = seg.startKind === "scene_cut"
            ? "硬切新机位"
            : seg.startKind === "duration_split"
                ? "连续动作拆段"
                : "开场第一镜";
        lines.push(
            `- 图 ${idx + 1} -> 第 ${seg.index}/${input.totalSegments} 镜（${startSec}s–${endSec}s，${kindLabel}）${formatSegmentDialogueMeta(seg)}`,
        );
    });
    const extra = (input.userInstruction || "").trim();
    if (extra) {
        lines.push(`用户补充指令（若其中指定了某句台词的说话角色或动作重点，请作为最高优先级事实严格遵循）：${extra}`);
    }
    lines.push("");
    lines.push("请严格输出如下 JSON 结构（不要输出 JSON 以外的解释文字）：");
    lines.push(JSON.stringify({
        overallPlot: "整支视频的核心剧情、人物/动物关系与因果推进（1-2句，50-120字）",
        sharedVisualBible: "全片统一的场景环境、光影色调、时代风格、镜头质感与画风（用于跨镜锁死，50-130字）",
        entities: [
            {
                kind: "character | animal | scene | prop（四选一，覆盖视频中所有出现的主要人物、配角、动物、场景与核心道具）",
                name: "简洁稳定的形象名称（如：青衣女侠、橘白猫、青石院落、牛皮纸鱼干包）",
                appearance: "精确外观锚点：人物写年龄/发型/服饰颜色材质；动物写品种/毛色花纹/体型神态；场景写空间陈设/建筑材质/光线；道具写形状颜色材质（35-90字）",
                roleInPlot: "在剧情中的角色关系或作用（10-30字）",
                bestShotIndex: input.segments[0]?.index ?? 1,
                bestTileIndex: 1,
            },
        ],
        shots: input.segments.map((seg) => ({
            index: seg.index,
            sceneSummary: "本镜画面构图、景别、主体站位、前景中景后景层次与光影氛围（45-90字）",
            beats: {
                beat1Start: "对应九宫格 格1–格2（起势）：精确起势姿势、手脚/头部位置、表情眼神与机位状态（40-90字）",
                beat2EarlyMid: "对应九宫格 格3–格4（展开）：动作如何触发推进、肢体轨迹与速度、互动或新形象入画（40-90字）",
                beat3LateMid: "对应九宫格 格5–格7（高潮转折）：连续动作中段与高潮峰值、力度/神态变化、道具或特效物理反应（50-110字）",
                beat4End: "对应九宫格 格8–格9（收束落点）：动作收尾姿势、主体朝向、情绪落点与画面定格状态（40-80字）",
            },
            characterActions: [
                {
                    actor: "必须为本镜每一个出场的人物和动物各写一条（名称与 entities[].name 严格一致）",
                    actionDetail: "沿着九宫格 格1→格9 精准拆解该角色/动物的动作是怎么做的：起势站姿→格2-格4手/臂/肩/头/腿/爪的具体发力与移动轨迹→格5-格7幅度与快慢顿挫→格8-格9落定姿势、眼神神态变化及衣袖/毛发/道具物理带动（70-180字）",
                },
            ],
            cameraPlan: {
                startShot: "起幅机位高度、角度、景别与主体在画框中的位置（25-60字）",
                movementTrajectory: "沿着格1→格9运镜具体怎么走：是否先静止稳住、何时开始推/拉/摇/移/跟拍/升降、运动方向与快慢速度曲线（40-100字）",
                lensAndFocus: "焦段质感、景深虚实、焦点起始位置与移焦对象（20-50字）",
                endShot: "格9落幅景别、主体站位与最终构图关系（20-50字）",
            },
            dialogueLines: [
                {
                    speaker: "【必填】具体说话角色名称（必须写明是哪个人物/动物，与 entities[].name 严格一致；仅确属画外音时写「旁白/画外音」）",
                    text: "该角色说的单句台词原文（多句对白请拆成多条，逐句标明说话角色；本镜无台词返回 []）",
                    beat: "说话发生的九宫格区间（如：格1-格3 / 格4-格6 / 格7-格9）",
                    delivery: "说话时的语气声线、面部表情、口型张合、视线朝向与伴随动作（25-65字）",
                },
            ],
            actionProgression: "把格1→格9完整剧情与动作连贯串成一段导演执行描述（70-160字）",
            featuredEntities: ["本镜实际出镜的形象名称数组，需与 entities[].name 一致"],
            cameraMovement: "一句精炼运镜概括（20-50字）",
            endState: "第 9 格结尾时人物/动物姿势、视线方向与画面状态（25-60字）",
        })),
    }, null, 2));
    return lines.join("\n");
}

function cleanString(value: unknown, maxLen = 400): string {
    if (typeof value !== "string") return "";
    const trimmed = value.replace(/\s+/g, " ").trim();
    return trimmed.length > maxLen ? `${trimmed.slice(0, maxLen)}…` : trimmed;
}

function normalizeEntityKind(value: unknown): VideoExtractedEntityKind | null {
    const raw = String(value || "").trim().toLowerCase();
    if (raw === "character" || raw === "person" || raw === "human" || raw === "人物" || raw === "角色") return "character";
    if (raw === "animal" || raw === "creature" || raw === "pet" || raw === "动物" || raw === "生物") return "animal";
    if (raw === "scene" || raw === "location" || raw === "environment" || raw === "background" || raw === "场景" || raw === "环境") return "scene";
    if (raw === "prop" || raw === "object" || raw === "item" || raw === "道具" || raw === "物品") return "prop";
    return null;
}

function normalizeTileIndex(value: unknown): StoryboardTileIndex {
    const n = Math.round(Number(value));
    if (n >= 1 && n <= 9) return n as StoryboardTileIndex;
    return 1;
}

export function parseVideoPlotAnalysisResponse(rawText: string): {
    overallPlot: string;
    sharedVisualBible: string;
    entities: VideoExtractedEntity[];
    shots: VideoShotPlotAnalysis[];
} {
    const stripped = String(rawText || "")
        .replace(/<think>[\s\S]*?<\/think>/gi, "")
        .replace(/^```(?:json)?\s*/i, "")
        .replace(/\s*```\s*$/i, "")
        .trim();

    let jsonSlice = stripped;
    const firstBrace = stripped.indexOf("{");
    const lastBrace = stripped.lastIndexOf("}");
    if (firstBrace >= 0 && lastBrace > firstBrace) {
        jsonSlice = stripped.slice(firstBrace, lastBrace + 1);
    }

    const parsed = JSON.parse(jsonSlice) as Record<string, unknown>;
    const overallPlot = cleanString(parsed.overallPlot, 280);
    const sharedVisualBible = cleanString(parsed.sharedVisualBible, 300);

    const rawEntities = Array.isArray(parsed.entities) ? parsed.entities : [];
    const entities: VideoExtractedEntity[] = [];
    const seenEntityKey = new Set<string>();
    for (const item of rawEntities) {
        if (!item || typeof item !== "object") continue;
        const rec = item as Record<string, unknown>;
        const kind = normalizeEntityKind(rec.kind);
        const name = cleanString(rec.name, 48);
        const appearance = cleanString(rec.appearance, 240);
        if (!kind || !name || !appearance) continue;
        const dedupeKey = `${kind}:${name.toLowerCase()}`;
        if (seenEntityKey.has(dedupeKey)) continue;
        seenEntityKey.add(dedupeKey);
        const bestShotRaw = Math.round(Number(rec.bestShotIndex));
        entities.push({
            kind,
            name,
            appearance,
            roleInPlot: cleanString(rec.roleInPlot, 80) || undefined,
            bestShotIndex: Number.isInteger(bestShotRaw) && bestShotRaw > 0 ? bestShotRaw : 1,
            bestTileIndex: normalizeTileIndex(rec.bestTileIndex),
        });
    }

    const rawShots = Array.isArray(parsed.shots) ? parsed.shots : [];
    const shots: VideoShotPlotAnalysis[] = [];
    for (const item of rawShots) {
        if (!item || typeof item !== "object") continue;
        const rec = item as Record<string, unknown>;
        const index = Number(rec.index);
        if (!Number.isInteger(index) || index <= 0) continue;
        const sceneSummary = cleanString(rec.sceneSummary, 280);
        const rawBeats = rec.beats && typeof rec.beats === "object" ? (rec.beats as Record<string, unknown>) : null;
        const beat1Start = rawBeats ? cleanString(rawBeats.beat1Start, 240) : "";
        const beat2EarlyMid = rawBeats ? cleanString(rawBeats.beat2EarlyMid, 240) : "";
        const beat3LateMid = rawBeats ? cleanString(rawBeats.beat3LateMid, 280) : "";
        const beat4End = rawBeats ? cleanString(rawBeats.beat4End, 240) : "";
        const beats: VideoShotStoryboardBeats | undefined = (beat1Start || beat2EarlyMid || beat3LateMid || beat4End)
            ? { beat1Start, beat2EarlyMid, beat3LateMid, beat4End }
            : undefined;

        const characterActions: VideoShotCharacterAction[] = [];
        if (Array.isArray(rec.characterActions)) {
            for (const entry of rec.characterActions) {
                if (!entry || typeof entry !== "object") continue;
                const aRec = entry as Record<string, unknown>;
                const actor = cleanString(aRec.actor, 48);
                const actionDetail = cleanString(aRec.actionDetail, 420);
                if (actor && actionDetail) {
                    characterActions.push({ actor, actionDetail });
                }
            }
        }

        const rawCam = rec.cameraPlan && typeof rec.cameraPlan === "object" ? (rec.cameraPlan as Record<string, unknown>) : null;
        const startShot = rawCam ? cleanString(rawCam.startShot, 160) : "";
        const movementTrajectory = rawCam ? cleanString(rawCam.movementTrajectory, 220) : "";
        const lensAndFocus = rawCam ? cleanString(rawCam.lensAndFocus, 140) : "";
        const endShot = rawCam ? cleanString(rawCam.endShot, 160) : "";
        const cameraPlan: VideoShotCameraPlan | undefined = (startShot || movementTrajectory || lensAndFocus || endShot)
            ? { startShot, movementTrajectory, lensAndFocus, endShot }
            : undefined;

        const dialogueLines: VideoShotDialogueLine[] = [];
        if (Array.isArray(rec.dialogueLines)) {
            for (const entry of rec.dialogueLines) {
                if (!entry || typeof entry !== "object") continue;
                const dRec = entry as Record<string, unknown>;
                const rawSpeaker = cleanString(dRec.speaker, 48);
                const text = cleanString(dRec.text, 240);
                if (!text) continue;
                dialogueLines.push({
                    speaker: isGenericSpeakerPlaceholder(rawSpeaker) ? "" : rawSpeaker,
                    text,
                    beat: cleanString(dRec.beat, 32) || undefined,
                    delivery: cleanString(dRec.delivery, 160) || undefined,
                });
            }
        }

        let actionProgression = cleanString(rec.actionProgression, 420);
        if (!actionProgression && beats) {
            actionProgression = [beats.beat1Start, beats.beat2EarlyMid, beats.beat3LateMid, beats.beat4End]
                .filter(Boolean)
                .join("；");
        }
        const featuredEntities = Array.isArray(rec.featuredEntities)
            ? Array.from(new Set(rec.featuredEntities.map((v) => cleanString(v, 48)).filter(Boolean)))
            : [];
        const cameraMovement = cleanString(rec.cameraMovement, 180) || movementTrajectory;
        const endState = cleanString(rec.endState, 180) || beat4End;
        if (!sceneSummary && !actionProgression && characterActions.length === 0) continue;
        shots.push({
            index,
            sceneSummary,
            actionProgression,
            beats,
            characterActions,
            cameraPlan,
            dialogueLines,
            featuredEntities,
            cameraMovement,
            endState,
        });
    }
    return { overallPlot, sharedVisualBible, entities, shots };
}

function buildStoryboardReferenceImage(seg: SplitResourceVideoSegmentItem): ReferenceImage | null {
    const sheet = seg.storyboardSheet?.resource?.id
        ? seg.storyboardSheet.resource
        : seg.openingFrame?.resource?.id
            ? seg.openingFrame.resource
            : null;
    if (!sheet?.id) return null;
    return {
        id: `storyboard-seg-${seg.index}-${sheet.id}`,
        name: `segment-${String(seg.index).padStart(2, "0")}-storyboard.jpg`,
        type: sheet.mimeType || "image/jpeg",
        dataUrl: "",
        url: sheet.publicUrl || resourceFileUrl(sheet.id),
        storageKey: resourceStorageKey(sheet.id),
        bytes: sheet.size,
        width: sheet.width,
        height: sheet.height,
    };
}

export function formatEntityBibleMarkdown(analysis: VideoPlotAnalysisResult): string {
    const lines: string[] = [];
    if (analysis.overallPlot) {
        lines.push(`【全片剧情脉络】\n${analysis.overallPlot}`);
    }
    if (analysis.sharedVisualBible) {
        lines.push(`【共享视觉设定】\n${analysis.sharedVisualBible}`);
    }
    const groups: Array<{ kind: VideoExtractedEntityKind; title: string }> = [
        { kind: "character", title: "人物角色档案" },
        { kind: "animal", title: "动物 / 生物档案" },
        { kind: "scene", title: "场景 / 环境档案" },
        { kind: "prop", title: "核心道具档案" },
    ];
    for (const group of groups) {
        const list = analysis.entities.filter((e) => e.kind === group.kind);
        if (list.length === 0) continue;
        const rows = list.map((e) => {
            const loc = `（参考：第${e.bestShotIndex}镜·格${e.bestTileIndex}）`;
            const role = e.roleInPlot ? `｜${e.roleInPlot}` : "";
            return `- ${e.name}${loc}${role}：${e.appearance}`;
        });
        lines.push(`【${group.title}】\n${rows.join("\n")}`);
    }
    const sortedShots = Array.from(analysis.shots.values()).sort((a, b) => a.index - b.index);
    if (sortedShots.length > 0) {
        const shotRows: string[] = [];
        for (const shot of sortedShots) {
            const parts: string[] = [`第 ${shot.index} 镜：`];
            if (shot.dialogueLines.length > 0) {
                const dlg = shot.dialogueLines
                    .map((d) => `${d.speaker}${d.beat ? `[${d.beat}]` : ""}：“${d.text}”`)
                    .join(" / ");
                parts.push(`对白(${dlg})`);
            }
            if (shot.characterActions.length > 0) {
                parts.push(`动作(${shot.characterActions.map((a) => `${a.actor}：${a.actionDetail}`).join("；")})`);
            }
            if (shot.cameraPlan?.movementTrajectory || shot.cameraMovement) {
                parts.push(`运镜(${shot.cameraPlan?.movementTrajectory || shot.cameraMovement})`);
            }
            shotRows.push(`- ${parts.join("｜")}`);
        }
        lines.push(`【分镜对白 / 动作 / 运镜速览】\n${shotRows.join("\n")}`);
    }
    return lines.join("\n\n");
}

export async function analyzeSplitVideoPlot(input: {
    projectId: string;
    config: AiConfig;
    segments: SplitResourceVideoSegmentItem[];
    preferredModel?: string;
    userInstruction?: string;
    signal?: AbortSignal;
    onBatchProgress?: (batchIndex: number, batchCount: number) => void;
}): Promise<VideoPlotAnalysisResult | null> {
    const model = resolveVideoPlotAnalysisModel(input.config, input.preferredModel);
    if (!model) return null;

    const analyzable = input.segments
        .map((seg) => ({ seg, ref: buildStoryboardReferenceImage(seg) }))
        .filter((entry): entry is { seg: SplitResourceVideoSegmentItem; ref: ReferenceImage } => Boolean(entry.ref));
    if (analyzable.length === 0) return null;

    const batches: Array<typeof analyzable> = [];
    for (let i = 0; i < analyzable.length; i += MAX_STORYBOARD_IMAGES_PER_BATCH) {
        batches.push(analyzable.slice(i, i + MAX_STORYBOARD_IMAGES_PER_BATCH));
    }

    let overallPlot = "";
    let sharedVisualBible = "";
    let lastEndState = "";
    const entities: VideoExtractedEntity[] = [];
    const seenEntityKey = new Set<string>();
    const shots = new Map<number, VideoShotPlotAnalysis>();

    for (let bIdx = 0; bIdx < batches.length; bIdx += 1) {
        input.onBatchProgress?.(bIdx + 1, batches.length);
        const batch = batches[bIdx];
        const prompt = buildVideoPlotAnalysisPrompt({
            segments: batch.map((item) => item.seg),
            totalSegments: input.segments.length,
            userInstruction: input.userInstruction,
            previousPlotContext: overallPlot || undefined,
            previousEndState: lastEndState || undefined,
            knownEntities: entities,
        });
        const taskConfig: AiConfig = {
            ...input.config,
            model,
            systemPrompt: PLOT_ANALYSIS_SYSTEM_PROMPT,
        };
        const result = await runBackendGenerationTask({
            projectId: input.projectId,
            mode: "text",
            prompt,
            config: taskConfig,
            referenceImages: batch.map((item) => item.ref),
            streamText: false,
            enableThinking: false,
            timeoutMs: 90_000,
            signal: input.signal,
            metadata: {
                source: "video_split_plot_analysis",
                batchIndex: bIdx + 1,
                batchCount: batches.length,
            },
        });
        const parsed = parseVideoPlotAnalysisResponse(result.text || "");
        if (!overallPlot && parsed.overallPlot) overallPlot = parsed.overallPlot;
        if (!sharedVisualBible && parsed.sharedVisualBible) sharedVisualBible = parsed.sharedVisualBible;
        for (const ent of parsed.entities) {
            const key = `${ent.kind}:${ent.name.toLowerCase()}`;
            if (!seenEntityKey.has(key)) {
                seenEntityKey.add(key);
                entities.push(ent);
            }
        }
        for (const shot of parsed.shots) {
            shots.set(shot.index, shot);
            if (shot.endState) lastEndState = shot.endState;
        }
    }

    if (!overallPlot && !sharedVisualBible && entities.length === 0 && shots.size === 0) {
        return null;
    }
    return { overallPlot, sharedVisualBible, entities, shots, modelUsed: model };
}

const MAX_EXTRACTED_ENTITY_REFERENCE_FRAMES = 4;

/**
 * Extracts clean full-frame reference images from the split segments for key extracted
 * visual entities (characters, animals, scenes, props), prioritizing entities that
 * appear clearly in tiles 2/3/4 (not visible in the opening frame) and deduplicating
 * identical (shotIndex, tileIndex) pairs.
 */
export async function extractEntityReferenceFrames(input: {
    segments: SplitResourceVideoSegmentItem[];
    entities: VideoExtractedEntity[];
    signal?: AbortSignal;
}): Promise<ExtractedEntityFrameRef[]> {
    if (!input.entities.length || !input.segments.length) return [];
    const segByIndex = new Map<number, SplitResourceVideoSegmentItem>();
    for (const seg of input.segments) {
        segByIndex.set(seg.index, seg);
    }

    const kindPriority: Record<VideoExtractedEntityKind, number> = {
        animal: 0,
        character: 1,
        scene: 2,
        prop: 3,
    };
    const sorted = [...input.entities].sort((a, b) => {
        const aNonOpening = a.bestTileIndex > 1 ? 0 : 1;
        const bNonOpening = b.bestTileIndex > 1 ? 0 : 1;
        if (aNonOpening !== bNonOpening) return aNonOpening - bNonOpening;
        return kindPriority[a.kind] - kindPriority[b.kind];
    });

    const chosen: Array<{ entity: VideoExtractedEntity; seg: SplitResourceVideoSegmentItem; tile: StoryboardTileIndex }> = [];
    const seenSlot = new Set<string>();
    for (const entity of sorted) {
        const seg = segByIndex.get(entity.bestShotIndex) || input.segments[0];
        if (!seg?.resource?.id) continue;
        const slotKey = `${seg.index}:${entity.bestTileIndex}`;
        if (seenSlot.has(slotKey)) continue;
        seenSlot.add(slotKey);
        chosen.push({ entity, seg, tile: entity.bestTileIndex });
        if (chosen.length >= MAX_EXTRACTED_ENTITY_REFERENCE_FRAMES) break;
    }

    const results: ExtractedEntityFrameRef[] = [];
    for (const item of chosen) {
        if (input.signal?.aborted) break;
        if (item.tile === 1 && item.seg.openingFrame?.resource?.id) {
            results.push({
                entity: item.entity,
                shotIndex: item.seg.index,
                tileIndex: 1,
                frame: item.seg.openingFrame,
            });
            continue;
        }
        try {
            const timeMs = tileIndexToSegmentTimeMs(item.seg.durationMs || item.seg.resource.durationMs || 5000, item.tile);
            const resp = await extractResourceVideoFrames(
                item.seg.resource.id,
                { timesMs: [timeMs] },
                { signal: input.signal },
            );
            const frame = resp.frames?.[0];
            if (frame?.resource?.id) {
                results.push({
                    entity: item.entity,
                    shotIndex: item.seg.index,
                    tileIndex: item.tile,
                    frame,
                });
            }
        } catch {
            // Non-blocking: skip any individual frame extraction failure cleanly.
        }
    }
    return results;
}
