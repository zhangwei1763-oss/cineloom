import { describe, expect, test } from "bun:test";

import {
    buildVideoPlotAnalysisPrompt,
    parseVideoPlotAnalysisResponse,
} from "../src/lib/canvas/canvas-video-plot-analysis";
import {
    buildSplitReplicateGraph,
    buildSplitReplicateSegmentPrompt,
    clampSplitReplicateSeconds,
    inferSplitReplicateRatio,
} from "../src/lib/canvas/canvas-video-split-replicate";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

describe("canvas video split replicate helpers", () => {
    test("infers standard aspect ratios from source dimensions", () => {
        expect(inferSplitReplicateRatio(720, 1280)).toBe("9:16");
        expect(inferSplitReplicateRatio(1920, 1080)).toBe("16:9");
        expect(inferSplitReplicateRatio(1080, 1080)).toBe("1:1");
        expect(inferSplitReplicateRatio(900, 1200)).toBe("3:4");
        expect(inferSplitReplicateRatio(1200, 900)).toBe("4:3");
        expect(inferSplitReplicateRatio(undefined, undefined)).toBe("9:16");
    });

    test("clamps segment seconds to 4-10s", () => {
        expect(clampSplitReplicateSeconds(1800)).toBe("4");
        expect(clampSplitReplicateSeconds(6400)).toBe("6");
        expect(clampSplitReplicateSeconds(14500)).toBe("10");
    });

    test("builds prompt with @视频1, optional @图片1, dialogue, and audio strategy", () => {
        const promptWithAudio = buildSplitReplicateSegmentPrompt({
            index: 1,
            total: 3,
            dialogue: "三秒教你把废片救活",
            userInstruction: "把主角换成穿白衬衫的女生",
            hasReferenceImage: true,
            generateAudio: true,
        });
        expect(promptWithAudio).toContain("@视频1");
        expect(promptWithAudio).toContain("@图片1");
        expect(promptWithAudio).toContain("三秒教你把废片救活");
        expect(promptWithAudio).toContain("把主角换成穿白衬衫的女生");
        expect(promptWithAudio).toContain("同步生成清晰自然的人声对白");

        const promptMuted = buildSplitReplicateSegmentPrompt({
            index: 2,
            total: 3,
            dialogue: "",
            hasReferenceImage: false,
            generateAudio: false,
        });
        expect(promptMuted).toContain("@视频1");
        expect(promptMuted).not.toContain("@图片1");
        expect(promptMuted).toContain("静音出片");
    });

    test("builds connected two-column graph with optional reference image edges", () => {
        const sourceNode: CanvasNodeData = {
            id: "src-video-1",
            type: CanvasNodeType.Video,
            title: "爆款原片",
            position: { x: 100, y: 200 },
            width: 320,
            height: 480,
            metadata: {
                storageKey: "resource:res-src",
                naturalWidth: 720,
                naturalHeight: 1280,
                durationMs: 14000,
            },
        };
        const segments = [
            {
                index: 1,
                startMs: 0,
                endMs: 7000,
                durationMs: 7000,
                dialogue: "开场第一句钩子台词",
                resource: {
                    id: "res-seg-1",
                    kind: "video" as const,
                    status: "ready" as const,
                    mimeType: "video/mp4",
                    size: 102400,
                    width: 720,
                    height: 1280,
                    durationMs: 7000,
                    createdAt: "2026-12-03T00:00:00Z",
                },
            },
            {
                index: 2,
                startMs: 7000,
                endMs: 14000,
                durationMs: 7000,
                dialogue: "反转和结尾引导",
                resource: {
                    id: "res-seg-2",
                    kind: "video" as const,
                    status: "ready" as const,
                    mimeType: "video/mp4",
                    size: 102400,
                    width: 720,
                    height: 1280,
                    durationMs: 7000,
                    createdAt: "2026-12-03T00:00:00Z",
                },
            },
        ];

        const graph = buildSplitReplicateGraph(
            sourceNode,
            segments,
            {
                mode: "scenes",
                segmentSeconds: 8,
                maxSegments: 10,
                model: "muse-video",
                ratio: "9:16",
                referenceImageNodeId: "img-ref-1",
                generateAudio: true,
                includeTranscript: true,
                userInstruction: "保留原片运镜",
                autoGenerate: false,
            },
            true,
        );

        expect(graph.segmentNodes).toHaveLength(2);
        expect(graph.replicateNodes).toHaveLength(2);
        expect(graph.nodes).toHaveLength(4);
        // Per segment: source->seg, seg->rep, refImg->rep = 3 edges * 2 = 6 edges.
        expect(graph.connections).toHaveLength(6);

        expect(graph.segmentNodes[0].metadata?.storageKey).toBe("resource:res-seg-1");
        expect(graph.replicateNodes[0].metadata?.model).toBe("muse-video");
        expect(graph.replicateNodes[0].metadata?.size).toBe("9:16");
        expect(graph.replicateNodes[0].metadata?.seconds).toBe("7");
        expect(graph.replicateNodes[0].metadata?.generateAudio).toBe("true");
        expect(graph.replicateNodes[0].metadata?.prompt).toContain("开场第一句钩子台词");
        expect(graph.replicateNodes[0].metadata?.prompt).toContain("@图片1");
        expect(graph.replicateNodes[1].metadata?.prompt).toContain("反转和结尾引导");
        expect(graph.replicateNodes[0].position.x).toBeGreaterThan(graph.segmentNodes[0].position.x);
        expect(graph.replicateNodes[1].position.y).toBeGreaterThan(graph.replicateNodes[0].position.y);
    });

    test("fidelity mode extracts opening frame nodes, isolates start_frame from source video, and picks representative shot", () => {
        const sourceNode: CanvasNodeData = {
            id: "src-video-fid",
            type: CanvasNodeType.Video,
            title: "实拍样片",
            position: { x: 0, y: 0 },
            width: 320,
            height: 480,
            metadata: { storageKey: "resource:res-fid", naturalWidth: 720, naturalHeight: 1280, durationMs: 14000 },
        };
        const segments = [
            {
                index: 1,
                startMs: 0,
                endMs: 7000,
                durationMs: 7000,
                startKind: "start" as const,
                openingFrame: {
                    timeMs: 250,
                    resource: {
                        id: "res-open-1",
                        userId: "u1",
                        kind: "image" as const,
                        status: "ready" as const,
                        provider: "local",
                        endpoint: "",
                        bucket: "",
                        objectKey: "",
                        publicUrl: "/api/resources/res-open-1/file",
                        mimeType: "image/png",
                        size: 51200,
                        width: 720,
                        height: 1280,
                        createdAt: "2026-12-04T00:00:00Z",
                        updatedAt: "2026-12-04T00:00:00Z",
                    },
                },
                resource: {
                    id: "res-seg-1",
                    userId: "u1",
                    kind: "video" as const,
                    status: "ready" as const,
                    provider: "local",
                    endpoint: "",
                    bucket: "",
                    objectKey: "",
                    publicUrl: "/api/resources/res-seg-1/file",
                    mimeType: "video/mp4",
                    size: 102400,
                    width: 720,
                    height: 1280,
                    durationMs: 7000,
                    createdAt: "2026-12-04T00:00:00Z",
                    updatedAt: "2026-12-04T00:00:00Z",
                },
            },
            {
                index: 2,
                startMs: 7000,
                endMs: 14000,
                durationMs: 7000,
                startKind: "scene_cut" as const,
                openingFrame: {
                    timeMs: 7250,
                    resource: {
                        id: "res-open-2",
                        userId: "u1",
                        kind: "image" as const,
                        status: "ready" as const,
                        provider: "local",
                        endpoint: "",
                        bucket: "",
                        objectKey: "",
                        publicUrl: "/api/resources/res-open-2/file",
                        mimeType: "image/png",
                        size: 51200,
                        width: 720,
                        height: 1280,
                        createdAt: "2026-12-04T00:00:00Z",
                        updatedAt: "2026-12-04T00:00:00Z",
                    },
                },
                resource: {
                    id: "res-seg-2",
                    userId: "u1",
                    kind: "video" as const,
                    status: "ready" as const,
                    provider: "local",
                    endpoint: "",
                    bucket: "",
                    objectKey: "",
                    publicUrl: "/api/resources/res-seg-2/file",
                    mimeType: "video/mp4",
                    size: 102400,
                    width: 720,
                    height: 1280,
                    durationMs: 7000,
                    createdAt: "2026-12-04T00:00:00Z",
                    updatedAt: "2026-12-04T00:00:00Z",
                },
            },
        ];

        const graph = buildSplitReplicateGraph(
            sourceNode,
            segments,
            {
                workflowMode: "fidelity",
                mode: "scenes",
                segmentSeconds: 8,
                maxSegments: 10,
                model: "muse-video",
                ratio: "9:16",
                fidelityReferenceMode: "start_frame",
                replaceSubject: false,
                replaceStyle: false,
                sharedVisualBible: "冷调日光院落实拍质感",
                representativeShotIndex: 2,
                generateAudio: true,
                includeTranscript: true,
                userInstruction: "",
                autoGenerate: true,
                representativeOnly: true,
            },
            false,
        );

        expect(graph.openingFrameNodes).toHaveLength(2);
        expect(graph.representativeNode?.id).toBe(graph.replicateNodes[1].id);
        expect(graph.replicateNodes[1].metadata?.videoFidelityMeta?.representative).toBe(true);
        expect(graph.replicateNodes[1].metadata?.videoFidelityMeta?.boundaryKind).toBe("scene_cut");
        expect(graph.replicateNodes[0].metadata?.videoStartFrameNodeId).toBe(graph.openingFrameNodes[0].id);
        // Must NOT connect source segment video directly to replicate node in start_frame mode.
        const badVideoEdge = graph.connections.find(
            (c) => c.fromNodeId === graph.segmentNodes[0].id && c.toNodeId === graph.replicateNodes[0].id,
        );
        expect(badVideoEdge).toBeUndefined();
        expect(graph.replicateNodes[0].metadata?.prompt).toContain("冷调日光院落实拍质感");
        expect(graph.replicateNodes[0].metadata?.prompt).toContain("【附件角色 · 保真开场】@图片1");
    });

    test("parses multimodal 4-beat plot + entity bible JSON and wires storyboard grid + entity reference frames into prompts", () => {
        const rawModelOutput = `<think>analyze shots and cast</think>
\`\`\`json
{
  "overallPlot": "古装女侠在青石院落中打开牛皮纸包给流浪猫喂小鱼干，双方从警惕走向亲近。",
  "sharedVisualBible": "阴天冷调日光青石古院，实拍电影质感，35mm 自然景深，汉服侠客与橘白猫。",
  "entities": [
    {
      "kind": "character",
      "name": "青衣女侠",
      "appearance": "二十余岁女子，高马尾束发，穿黛青色交领布衣配窄袖护腕，腰系素布带",
      "roleInPlot": "投喂者，神情克制温柔",
      "bestShotIndex": 1,
      "bestTileIndex": 1
    },
    {
      "kind": "animal",
      "name": "橘白流浪猫",
      "appearance": "瘦小中华田园橘白花猫，白胸白爪，橘色虎斑背毛，耳朵略警觉后压",
      "roleInPlot": "受喂对象，从戒备到靠近",
      "bestShotIndex": 1,
      "bestTileIndex": 7
    },
    {
      "kind": "scene",
      "name": "青石古院",
      "appearance": "潮湿青石板台阶、灰砖矮墙、廊下石台与几株稀疏翠竹，阴天冷调柔光",
      "roleInPlot": "主场景",
      "bestShotIndex": 1,
      "bestTileIndex": 1
    },
    {
      "kind": "prop",
      "name": "牛皮纸小鱼干包",
      "appearance": "粗糙褶皱牛皮纸包，展开后露出数尾银白干瘪小鱼干",
      "roleInPlot": "推进互动的核心道具",
      "bestShotIndex": 1,
      "bestTileIndex": 2
    }
  ],
  "shots": [
    {
      "index": 1,
      "sceneSummary": "中景镜头，青衣女侠半蹲在石阶前，石台上坐着一只警觉的橘白猫。",
      "beats": {
        "beat1Start": "青衣女侠半蹲在青石阶前，双手轻按怀中纸包，抬头望向石台。",
        "beat2EarlyMid": "女侠缓缓展开牛皮纸小鱼干包，指尖捏起一尾小鱼干递向石台。",
        "beat3LateMid": "橘白流浪猫从石台边缘探出头来，先缩耳观望随后向前轻嗅小鱼干。",
        "beat4End": "橘白猫低头贴近小鱼干，女侠嘴角微扬注视，画面稳在双人中近景。"
      },
      "characterActions": [
        {
          "actor": "青衣女侠",
          "actionDetail": "双膝半蹲重心前倾，双手拇指与食指缓慢掀开牛皮纸折角，右手捏起小鱼干稳稳向前伸出至石台边缘，动作轻缓克制，目光始终柔和锁定橘白猫。"
        },
        {
          "actor": "橘白流浪猫",
          "actionDetail": "原本缩耳弓背蹲坐，闻到气味后先微抬下巴轻嗅，随后前爪试探性向前挪出半步，脖子前伸贴近女侠指尖的小鱼干。"
        }
      ],
      "cameraPlan": {
        "startShot": "中景略低平视，右侧青衣女侠占画面右半，左侧石台与橘白猫居左三分线",
        "movementTrajectory": "0–2秒保持固定稳定机位，第2秒起沿中轴缓慢平稳向前推进并轻微向左横摇，跟随递出小鱼干的手臂轨迹",
        "lensAndFocus": "35mm 电影浅景深，焦点先锁在女侠手部纸包，随递出动作平滑移焦至橘白猫探头瞬间",
        "endShot": "落幅为双人中近景，前景右侧女侠手递鱼干与左侧橘白猫低头轻嗅形成近距离互动构图"
      },
      "dialogueLines": [
        {
          "speaker": "青衣女侠",
          "text": "别怕，给你带了小鱼干。",
          "beat": "第2拍",
          "delivery": "声线轻柔安抚，说话时嘴角微扬、眼神含笑看向左侧橘白猫，伴随展开纸包动作"
        }
      ],
      "actionProgression": "女侠从怀里掏出牛皮纸包缓缓展开，拿出一尾小鱼干递向石台，橘白猫先缩耳观望随后探头轻嗅。",
      "featuredEntities": ["青衣女侠", "橘白流浪猫", "青石古院", "牛皮纸小鱼干包"],
      "cameraMovement": "缓慢平稳推近至双人中近景",
      "endState": "橘白猫低头贴近小鱼干，女侠微笑注视，人物面向画面右侧"
    }
  ]
}
\`\`\``;
        const parsed = parseVideoPlotAnalysisResponse(rawModelOutput);
        expect(parsed.overallPlot).toContain("古装女侠");
        expect(parsed.sharedVisualBible).toContain("青石古院");
        expect(parsed.entities).toHaveLength(4);
        expect(parsed.entities.find((e) => e.kind === "animal")?.name).toBe("橘白流浪猫");
        expect(parsed.shots).toHaveLength(1);
        expect(parsed.shots[0].beats?.beat3LateMid).toContain("橘白流浪猫");

        const sourceNode: CanvasNodeData = {
            id: "src-plot-1",
            type: CanvasNodeType.Video,
            title: "喂猫原片",
            position: { x: 0, y: 0 },
            width: 320,
            height: 180,
            metadata: { storageKey: "resource:res-plot-src", naturalWidth: 1280, naturalHeight: 720, durationMs: 8000 },
        };
        const segments = [
            {
                index: 1,
                startMs: 0,
                endMs: 8000,
                durationMs: 8000,
                startKind: "start" as const,
                dialogue: "别怕，给你带了小鱼干。",
                openingFrame: {
                    timeMs: 250,
                    resource: {
                        id: "res-open-plot-1",
                        kind: "image" as const,
                        status: "ready" as const,
                        mimeType: "image/png",
                        size: 40000,
                        width: 1280,
                        height: 720,
                        createdAt: "2026-12-04T00:00:00Z",
                    },
                },
                storyboardSheet: {
                    timeMs: 400,
                    resource: {
                        id: "res-sb-plot-1",
                        kind: "image" as const,
                        status: "ready" as const,
                        mimeType: "image/jpeg",
                        size: 65000,
                        width: 964,
                        height: 544,
                        createdAt: "2026-12-04T00:00:00Z",
                    },
                },
                resource: {
                    id: "res-seg-plot-1",
                    kind: "video" as const,
                    status: "ready" as const,
                    mimeType: "video/mp4",
                    size: 120000,
                    width: 1280,
                    height: 720,
                    durationMs: 8000,
                    createdAt: "2026-12-04T00:00:00Z",
                },
            },
        ];

        const analysisPrompt = buildVideoPlotAnalysisPrompt({
            segments,
            totalSegments: 1,
            userInstruction: "保留动作节奏",
        });
        expect(analysisPrompt).toContain("3×3 九宫格故事板图");
        expect(analysisPrompt).toContain("别怕，给你带了小鱼干。");

        const plotMap = new Map(parsed.shots.map((s) => [s.index, s]));
        const catEntity = parsed.entities.find((e) => e.kind === "animal")!;
        const graph = buildSplitReplicateGraph(
            sourceNode,
            segments,
            {
                workflowMode: "fidelity",
                mode: "scenes",
                segmentSeconds: 8,
                maxSegments: 10,
                model: "muse-video",
                ratio: "16:9",
                fidelityReferenceMode: "start_and_storyboard",
                replaceSubject: false,
                replaceStyle: false,
                sharedVisualBible: "",
                representativeShotIndex: 1,
                generateAudio: true,
                includeTranscript: true,
                analyzePlot: true,
                userInstruction: "",
                autoGenerate: false,
            },
            false,
            {
                overallPlot: parsed.overallPlot,
                sharedVisualBible: parsed.sharedVisualBible,
                entities: parsed.entities,
                shots: plotMap,
                modelUsed: "gpt-6.2-sol",
            },
            [
                {
                    entity: catEntity,
                    shotIndex: 1,
                    tileIndex: 3,
                    frame: {
                        timeMs: 5200,
                        resource: {
                            id: "res-cat-ref-1",
                            kind: "image" as const,
                            status: "ready" as const,
                            mimeType: "image/png",
                            size: 42000,
                            width: 1280,
                            height: 720,
                            createdAt: "2026-12-04T00:00:00Z",
                        },
                    },
                },
            ],
        );

        expect(graph.storyboardNodes).toHaveLength(1);
        expect(graph.entityAssetNodes).toHaveLength(2); // 1 bible card + 1 cat reference frame
        const rep = graph.replicateNodes[0];
        expect(rep.metadata?.videoStartFrameNodeId).toBe(graph.openingFrameNodes[0].id);
        expect(rep.metadata?.videoReferenceOrder).toEqual([
            graph.openingFrameNodes[0].id,
            graph.storyboardNodes[0].id,
            graph.entityAssetNodes[1].id,
        ]);

        const repPrompt = rep.metadata?.prompt || "";
        expect(repPrompt).toContain("【附件角色 · 开场帧 + 九宫格动作推演】");
        expect(repPrompt).toContain("【开场首帧硬锚定（第 0–1.5 秒）】");
        expect(repPrompt).toContain("【九宫格用法铁律】");
        expect(repPrompt).toContain("严禁输出九宫格、四宫格、分屏");
        expect(repPrompt).toContain("@图片3 为本镜中途登场的关键形象高清参考帧（动物·橘白流浪猫）");
        expect(repPrompt).toContain("【九宫格动作推进时间轴（第1段锁死 @图片1 起势，随后严格沿 @图片2 九宫格 2→3→4→5→6→7→8→9 演绎全过程）】");
        expect(repPrompt).toContain("高潮转折（对应 @图片2 格5–格7）");
        expect(repPrompt).toContain("【每个角色的精准动作指令（必须逐一精准执行）】");
        expect(repPrompt).toContain("角色【青衣女侠】的动作：双膝半蹲重心前倾");
        expect(repPrompt).toContain("角色【橘白流浪猫】的动作：原本缩耳弓背蹲坐");
        expect(repPrompt).toContain("【运镜设计（镜头怎么走）】");
        expect(repPrompt).toContain("运镜轨迹与速度（格1→格9）：0–2秒保持固定稳定机位");
        expect(repPrompt).toContain("焦段与焦点变化：35mm 电影浅景深");
        expect(repPrompt).toContain("【角色对白与精准归属（必须严格按指定角色发声，严禁张冠李戴）】");
        expect(repPrompt).toContain("[第2拍] 由「青衣女侠」开口说出：“别怕，给你带了小鱼干。”");
        expect(repPrompt).toContain("此时其他角色（「橘白流浪猫」）保持闭口听话或做反应动作，严禁把这句台词分配给「橘白流浪猫」说出");
        expect(repPrompt).toContain("【本镜登场形象与参考锚点】");
        expect(repPrompt).toContain("[人物] 青衣女侠");
        expect(repPrompt).toContain("[动物] 橘白流浪猫");
        expect(repPrompt).toContain("[场景] 青石古院");
        expect(repPrompt).toContain("[道具] 牛皮纸小鱼干包");
        expect(repPrompt).toContain("【共享视觉设定】阴天冷调日光青石古院");
        expect(rep.metadata?.videoFidelityMeta?.plotSummary?.endState).toContain("橘白猫低头贴近小鱼干");
    });

    test("never emits generic speaker placeholder and locks animal speaker against other actors", () => {
        // 1. When plot analysis is unavailable, never emit 「画内主讲角色」
        const fallbackPrompt = buildSplitReplicateSegmentPrompt({
            index: 1,
            total: 2,
            dialogue: "接下来我就不客气了",
            generateAudio: true,
        });
        expect(fallbackPrompt).not.toContain("画内主讲角色");
        expect(fallbackPrompt).not.toContain("画内角色");
        expect(fallbackPrompt).toContain("原台词：“接下来我就不客气了”");

        // 2. Explicit 「橘白猫：...」 prefix attributes cleanly even without VLM
        const explicitPrompt = buildSplitReplicateSegmentPrompt({
            index: 1,
            total: 2,
            dialogue: "橘白猫：接下来我就不客气了",
            generateAudio: true,
        });
        expect(explicitPrompt).toContain("由「橘白猫」开口说出：“接下来我就不客气了”");
        expect(explicitPrompt).not.toContain("画内主讲角色");

        // 3. Animal speaker from VLM explicitly keeps human heroine silent
        const parsed = parseVideoPlotAnalysisResponse(JSON.stringify({
            overallPlot: "黑衣斗笠女侠与橘白猫对峙互呛。",
            sharedVisualBible: "古风院落实拍。",
            entities: [
                { kind: "character", name: "黑衣斗笠女侠", appearance: "黑衣竹笠", bestShotIndex: 1, bestTileIndex: 1 },
                { kind: "animal", name: "橘白猫", appearance: "橘白虎斑猫", bestShotIndex: 1, bestTileIndex: 7 },
            ],
            shots: [
                {
                    index: 1,
                    sceneSummary: "女侠与橘白猫交锋对峙。",
                    characterActions: [
                        { actor: "黑衣斗笠女侠", actionDetail: "举剑戒备后退半步" },
                        { actor: "橘白猫", actionDetail: "从尘雾中跃出抬爪亮牙挑衅" },
                    ],
                    dialogueLines: [
                        { speaker: "橘白猫", text: "接下来我就不客气了", beat: "格6-格8", delivery: "气势汹汹张嘴开口" },
                    ],
                },
                {
                    index: 2,
                    sceneSummary: "测试过滤笼统占位词。",
                    characterActions: [],
                    dialogueLines: [
                        { speaker: "画内主讲角色", text: "你能怎么不客气", beat: "格2-格4" },
                    ],
                },
            ],
        }));
        expect(parsed.shots[0].dialogueLines[0].speaker).toBe("橘白猫");
        expect(parsed.shots[1].dialogueLines[0].speaker).toBe("");

        const catSpeechPrompt = buildSplitReplicateSegmentPrompt({
            index: 1,
            total: 2,
            dialogue: "接下来我就不客气了",
            generateAudio: true,
            plot: parsed.shots[0],
            entities: parsed.entities,
        });
        expect(catSpeechPrompt).toContain("[格6-格8] 由「橘白猫」开口说出：“接下来我就不客气了”");
        expect(catSpeechPrompt).toContain("其他角色（「黑衣斗笠女侠」）保持闭口听话或做反应动作，严禁把这句台词分配给「黑衣斗笠女侠」说出");
        expect(catSpeechPrompt).not.toContain("画内主讲角色");

        // 4. Cue timestamps map directly to 9-grid tiles in VLM prompt
        const cuePrompt = buildVideoPlotAnalysisPrompt({
            segments: [
                {
                    index: 1,
                    startMs: 0,
                    endMs: 7400,
                    durationMs: 7400,
                    startKind: "start",
                    dialogue: "接下来我就不客气了",
                    dialogueCues: [{ startMs: 4400, endMs: 6400, text: "接下来我就不客气了" }],
                    resource: {
                        id: "res-cue-1",
                        kind: "video",
                        status: "ready",
                        mimeType: "video/mp4",
                        size: 1000,
                        createdAt: "2026-12-04T00:00:00Z",
                    },
                },
            ],
            totalSegments: 2,
        });
        expect(cuePrompt).toContain("[段内 4.4s–6.4s · 对应格6-格8] “接下来我就不客气了”");
    });
});

test("adaptive video seconds use the next supported value without clipping", () => {
    expect(clampSplitReplicateSeconds(24000, [8, 24, 30])).toBe("24");
    expect(clampSplitReplicateSeconds(24100, [8, 24, 30])).toBe("30");
    expect(() => clampSplitReplicateSeconds(30100, [8, 24, 30])).toThrow();
});
