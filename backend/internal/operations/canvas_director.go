package operations

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	directorDefaultActorURL       = "/canvas/models/quaternius-standard-male.glb"
	directorDefaultFemaleActorURL = "/canvas/models/quaternius-standard-female.glb"
	maxDirectorSceneObjects       = 200
	maxDirectorSceneCameras       = 24
	maxDirectorSceneLights        = 24
	maxDirectorSceneShots         = 32
	maxDirectorKeyframesPerTrack  = 64
)

var (
	validDirectorPrimitives = map[string]bool{
		"box": true, "sphere": true, "cylinder": true, "torus": true,
		"cone": true, "pyramid": true, "empty": true, "plane": true, "character": true,
	}
	validDirectorActorPresets = map[string]bool{
		"standard_male": true, "standard_female": true, "athletic": true, "slim": true,
		"teen": true, "child": true, "broad": true, "chibi": true, "geometric": true,
	}
	validDirectorPoses = map[string]bool{
		"neutral": true, "stand": true, "t_pose": true, "walk": true, "run": true,
		"sit": true, "squat": true, "kneel_single": true, "kneel_double": true,
		"hands_hips": true, "lean": true, "bow": true, "think": true, "fight": true,
		"kick": true, "throw": true, "push": true, "wave": true, "reach": true,
		"arms_crossed": true, "phone": true,
	}
	validDirectorCameraMoves = map[string]bool{
		"static": true, "push_in": true, "pull_out": true, "pan_left": true,
		"pan_right": true, "tilt_up": true, "tilt_down": true,
		"orbit_left": true, "orbit_right": true, "handheld": true,
	}
	validDirectorShotSizes = map[string]bool{
		"extreme_wide": true, "wide": true, "full": true,
		"medium": true, "close_up": true, "extreme_close_up": true,
	}
	validDirectorLightTypes = map[string]bool{
		"directional": true, "point": true, "spot": true, "ambient": true,
	}
	validDirectorAspectRatios = map[string]bool{
		"adaptive": true, "16:9": true, "9:16": true, "4:3": true, "3:4": true, "1:1": true, "21:9": true,
	}
	validDirectorLookAtModes = map[string]bool{
		"coordinates": true, "rotation": true, "object": true,
	}
	validDirectorEasings = map[string]bool{
		"step": true, "linear": true, "smooth": true,
	}
)

func registerCanvasDirectorOps(r *Registry) {
	r.Register(Op{
		ID:              "canvas.director.scene.get",
		ReadOnly:        true,
		AssistantCanvas: true,
		Category:        "canvas",
		Scope:           ScopeCanvas,
		Summary:         "读取画布上 3D 导演台的完整场景数据（物体、角色姿态、灯光、机位、运镜关键帧与镜头列表）",
		Params: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` +
			`"canvasId":{"type":"string"},` +
			`"nodeId":{"type":"string","description":"可选，指定导演台节点 ID"},` +
			`"sceneId":{"type":"string","description":"可选，指定 3D 场景 ID；省略时列出全部导演台场景并在唯一时返回详情"}` +
			`},"required":["canvasId"]}`),
		Handler: opCanvasDirectorSceneGet,
	})

	r.Register(Op{
		ID:              "canvas.director.scene.create",
		ReplaySafe:      true,
		AssistantCanvas: true,
		Category:        "canvas",
		Scope:           ScopeCanvas,
		Summary:         "在画布创建新的 3D 导演台节点并初始化 3D 场景（含默认三点光、机位与可选演员）",
		Params: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` +
			`"canvasId":{"type":"string"},` +
			`"expectedRevision":{"type":"integer","minimum":0},` +
			`"title":{"type":"string","description":"导演台/镜头标题，例如「开场对峙机位」"},` +
			`"aspectRatio":{"type":"string","enum":["adaptive","16:9","9:16","4:3","3:4","1:1","21:9"]},` +
			`"background":{"type":"string","description":"十六进制背景色，默认 #060608"},` +
			`"withDefaultActor":{"type":"boolean","description":"是否放入默认演员（默认 true）"},` +
			`"position":{"type":"object","properties":{"x":{"type":"number"},"y":{"type":"number"}},"required":["x","y"]}` +
			`},"required":["canvasId","expectedRevision"]}`),
		Handler: opCanvasDirectorSceneCreate,
	})

	r.Register(Op{
		ID:              "canvas.director.scene.patch",
		ReplaySafe:      true,
		AssistantCanvas: true,
		Category:        "canvas",
		Scope:           ScopeCanvas,
		Summary:         "修改 3D 导演台场景：增删改物体/道具/图片立牌/演员与姿态、调整灯光与地面、配置机位焦距与推拉摇移环绕运镜关键帧，实时同步到打开的 3D 导演台",
		Params:          directorScenePatchSchema(),
		Handler:         opCanvasDirectorScenePatch,
	})
}

func directorScenePatchSchema() json.RawMessage {
	vec3 := map[string]any{
		"type":     "array",
		"items":    map[string]any{"type": "number"},
		"minItems": 3,
		"maxItems": 3,
	}
	schema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"canvasId":         map[string]any{"type": "string"},
			"expectedRevision": map[string]any{"type": "integer", "minimum": 0},
			"nodeId":           map[string]any{"type": "string", "description": "可选，目标导演台节点 ID；画布只有一个导演台时可省略"},
			"sceneId":          map[string]any{"type": "string", "description": "可选，目标 3D 场景 ID"},
			"scenePatch": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"title":                map[string]any{"type": "string"},
					"background":           map[string]any{"type": "string"},
					"environmentIntensity": map[string]any{"type": "number", "minimum": 0, "maximum": 5},
					"aspectRatio":          map[string]any{"type": "string", "enum": []string{"adaptive", "16:9", "9:16", "4:3", "3:4", "1:1", "21:9"}},
					"gridVisible":          map[string]any{"type": "boolean"},
					"labelsVisible":        map[string]any{"type": "boolean"},
					"activeShotId":         map[string]any{"type": "string"},
					"ground": map[string]any{
						"type":                 "object",
						"additionalProperties": false,
						"properties": map[string]any{
							"visible": map[string]any{"type": "boolean"},
							"opacity": map[string]any{"type": "number", "minimum": 0, "maximum": 1},
							"height":  map[string]any{"type": "number", "minimum": -2, "maximum": 2},
						},
					},
				},
			},
			"upsertObjects": map[string]any{
				"type":        "array",
				"description": "新增或更新物体/演员/图片立牌（按 id 匹配更新；不传 id 则按 name 匹配或新建）。Y 轴朝上，地面 y=0，1 单位≈1 米。",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"id":            map[string]any{"type": "string"},
						"name":          map[string]any{"type": "string"},
						"kind":          map[string]any{"type": "string", "enum": []string{"primitive", "actor", "billboard", "model"}},
						"primitive":     map[string]any{"type": "string", "enum": []string{"box", "sphere", "cylinder", "torus", "cone", "pyramid", "empty", "plane", "character"}},
						"actorPreset":   map[string]any{"type": "string", "enum": []string{"standard_male", "standard_female", "athletic", "slim", "teen", "child", "broad", "chibi", "geometric"}},
						"pose":          map[string]any{"type": "string", "enum": []string{"neutral", "stand", "t_pose", "walk", "run", "sit", "squat", "kneel_single", "kneel_double", "hands_hips", "lean", "bow", "think", "fight", "kick", "throw", "push", "wave", "reach", "arms_crossed", "phone"}},
						"color":         map[string]any{"type": "string"},
						"visible":       map[string]any{"type": "boolean"},
						"locked":        map[string]any{"type": "boolean"},
						"castShadow":    map[string]any{"type": "boolean"},
						"receiveShadow": map[string]any{"type": "boolean"},
						"uniformScale":  map[string]any{"type": "number", "minimum": 0.05, "maximum": 50},
						"sourceNodeId":  map[string]any{"type": "string", "description": "kind=billboard 时关联的画布图片节点 ID"},
						"position":      vec3,
						"rotation":      vec3,
						"rotationDeg":   vec3,
						"scale":         vec3,
						"keyframes": map[string]any{
							"type": "array",
							"items": map[string]any{
								"type":                 "object",
								"additionalProperties": false,
								"properties": map[string]any{
									"time":        map[string]any{"type": "number", "minimum": 0, "maximum": 120},
									"position":    vec3,
									"rotation":    vec3,
									"rotationDeg": vec3,
									"scale":       vec3,
									"easing":      map[string]any{"type": "string", "enum": []string{"step", "linear", "smooth"}},
								},
								"required": []string{"time"},
							},
						},
					},
				},
			},
			"deleteObjectIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"upsertCameras": map[string]any{
				"type":        "array",
				"description": "新增或更新摄影机位与运镜轨迹；设置 focalLength 自动换算 fov；指定 cameraMovePreset 可一键生成推拉摇移环绕关键帧。",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"id":               map[string]any{"type": "string"},
						"name":             map[string]any{"type": "string"},
						"visible":          map[string]any{"type": "boolean"},
						"position":         vec3,
						"target":           vec3,
						"lookAtMode":       map[string]any{"type": "string", "enum": []string{"coordinates", "rotation", "object"}},
						"lookAtObjectId":   map[string]any{"type": "string"},
						"followObjectId":   map[string]any{"type": "string"},
						"focalLength":      map[string]any{"type": "number", "minimum": 10, "maximum": 300},
						"fov":              map[string]any{"type": "number", "minimum": 10, "maximum": 140},
						"aperture":         map[string]any{"type": "number", "minimum": 1.0, "maximum": 22},
						"focusDistance":    map[string]any{"type": "number", "minimum": 0.1, "maximum": 500},
						"cameraMovePreset": map[string]any{"type": "string", "enum": []string{"static", "push_in", "pull_out", "pan_left", "pan_right", "tilt_up", "tilt_down", "orbit_left", "orbit_right", "handheld"}},
						"moveDistance":     map[string]any{"type": "number", "minimum": 0.2, "maximum": 30, "description": "推拉/摇移幅度（米，默认 2.5）"},
						"moveAngleDeg":     map[string]any{"type": "number", "minimum": 5, "maximum": 360, "description": "环绕/摇镜角度（度，默认 45）"},
						"moveDuration":     map[string]any{"type": "number", "minimum": 0.5, "maximum": 60, "description": "运镜总时长（秒，默认取当前镜头 duration）"},
						"keyframes": map[string]any{
							"type": "array",
							"items": map[string]any{
								"type":                 "object",
								"additionalProperties": false,
								"properties": map[string]any{
									"time":        map[string]any{"type": "number", "minimum": 0, "maximum": 120},
									"position":    vec3,
									"target":      vec3,
									"focalLength": map[string]any{"type": "number", "minimum": 10, "maximum": 300},
									"fov":         map[string]any{"type": "number", "minimum": 10, "maximum": 140},
									"easing":      map[string]any{"type": "string", "enum": []string{"step", "linear", "smooth"}},
								},
								"required": []string{"time"},
							},
						},
					},
				},
			},
			"deleteCameraIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"upsertLights": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"id":         map[string]any{"type": "string"},
						"name":       map[string]any{"type": "string"},
						"type":       map[string]any{"type": "string", "enum": []string{"directional", "point", "spot", "ambient"}},
						"position":   vec3,
						"color":      map[string]any{"type": "string"},
						"intensity":  map[string]any{"type": "number", "minimum": 0, "maximum": 20},
						"angle":      map[string]any{"type": "number", "minimum": 0.05, "maximum": 1.57},
						"penumbra":   map[string]any{"type": "number", "minimum": 0, "maximum": 1},
						"castShadow": map[string]any{"type": "boolean"},
					},
				},
			},
			"deleteLightIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"upsertShots": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"id":         map[string]any{"type": "string"},
						"name":       map[string]any{"type": "string"},
						"cameraId":   map[string]any{"type": "string"},
						"duration":   map[string]any{"type": "number", "minimum": 1, "maximum": 60},
						"fps":        map[string]any{"type": "integer", "enum": []int{24, 25, 30}},
						"shotSize":   map[string]any{"type": "string", "enum": []string{"extreme_wide", "wide", "full", "medium", "close_up", "extreme_close_up"}},
						"cameraMove": map[string]any{"type": "string", "enum": []string{"static", "push_in", "pull_out", "pan_left", "pan_right", "tilt_up", "tilt_down", "orbit_left", "orbit_right", "handheld"}},
						"prompt":     map[string]any{"type": "string"},
					},
				},
			},
			"deleteShotIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		},
		"required": []string{"canvasId", "expectedRevision"},
	}
	raw, _ := json.Marshal(schema)
	return raw
}

func opCanvasDirectorSceneGet(ctx *Context, raw json.RawMessage) (any, error) {
	var args struct {
		CanvasID string `json:"canvasId"`
		NodeID   string `json:"nodeId,omitempty"`
		SceneID  string `json:"sceneId,omitempty"`
	}
	if err := decodeParams(raw, &args); err != nil {
		return nil, err
	}
	args.CanvasID = strings.TrimSpace(args.CanvasID)
	if args.CanvasID == "" {
		return nil, InvalidArg("invalid_params", "canvasId 必填")
	}
	rawDoc, err := ctx.Domain.UserCanvasProject(ctx.UserID, args.CanvasID)
	if err != nil {
		return nil, mapDomainError(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(rawDoc, &doc); err != nil {
		return nil, AsError(err)
	}
	rev := canvasRevision(doc)
	scenes := readDirectorScenes(doc)

	// Map sceneId -> director nodeId
	sceneToNode := map[string]string{}
	for _, item := range canvasNodes(doc) {
		node, ok := item.(map[string]any)
		if !ok || strings.ToLower(strings.TrimSpace(digestString(node, "type"))) != "director" {
			continue
		}
		nid := strings.TrimSpace(digestString(node, "id"))
		meta, _ := node["metadata"].(map[string]any)
		sid := strings.TrimSpace(digestString(meta, "directorSceneId"))
		if nid != "" && sid != "" {
			sceneToNode[sid] = nid
		}
	}

	summaries := make([]map[string]any, 0, len(scenes))
	for _, sc := range scenes {
		sid := strings.TrimSpace(digestString(sc, "id"))
		objs, _ := sc["objects"].([]any)
		cams, _ := sc["cameras"].([]any)
		lights, _ := sc["lights"].([]any)
		shots, _ := sc["shots"].([]any)
		summaries = append(summaries, map[string]any{
			"sceneId":      sid,
			"nodeId":       sceneToNode[sid],
			"title":        digestString(sc, "title"),
			"aspectRatio":  digestString(sc, "aspectRatio"),
			"activeShotId": digestString(sc, "activeShotId"),
			"objectCount":  len(objs),
			"cameraCount":  len(cams),
			"lightCount":   len(lights),
			"shotCount":    len(shots),
		})
	}

	out := map[string]any{
		"canvasId": args.CanvasID,
		"revision": rev,
		"scenes":   summaries,
	}
	if strings.TrimSpace(args.NodeID) != "" || strings.TrimSpace(args.SceneID) != "" || len(scenes) == 1 {
		sc, nid, _, findErr := findDirectorTarget(doc, args.NodeID, args.SceneID)
		if findErr != nil {
			return nil, findErr
		}
		out["nodeId"] = nid
		out["sceneId"] = digestString(sc, "id")
		out["scene"] = sc
	}
	return out, nil
}

func opCanvasDirectorSceneCreate(ctx *Context, raw json.RawMessage) (any, error) {
	var args struct {
		CanvasID         string `json:"canvasId"`
		ExpectedRevision *int64 `json:"expectedRevision"`
		Title            string `json:"title,omitempty"`
		AspectRatio      string `json:"aspectRatio,omitempty"`
		Background       string `json:"background,omitempty"`
		WithDefaultActor *bool  `json:"withDefaultActor,omitempty"`
		Position         *struct {
			X float64 `json:"x"`
			Y float64 `json:"y"`
		} `json:"position,omitempty"`
	}
	if err := decodeParams(raw, &args); err != nil {
		return nil, err
	}
	args.CanvasID = strings.TrimSpace(args.CanvasID)
	if args.CanvasID == "" || args.ExpectedRevision == nil || *args.ExpectedRevision < 0 {
		return nil, InvalidArg("invalid_params", "需要有效的 canvasId 和 expectedRevision")
	}
	aspectRatio := strings.TrimSpace(args.AspectRatio)
	if aspectRatio == "" {
		aspectRatio = "16:9"
	}
	if !validDirectorAspectRatios[aspectRatio] {
		return nil, InvalidArg("invalid_params", "不支持的画幅比例: "+aspectRatio)
	}
	bg := strings.TrimSpace(args.Background)
	if bg == "" {
		bg = "#060608"
	}

	doc, err := canvasDocAtRevision(ctx, args.CanvasID, *args.ExpectedRevision)
	if err != nil {
		return nil, err
	}

	existingNodes := canvasNodes(doc)
	directorCount := 0
	for _, item := range existingNodes {
		if node, ok := item.(map[string]any); ok && strings.ToLower(strings.TrimSpace(digestString(node, "type"))) == "director" {
			directorCount++
		}
	}
	shotIndex := directorCount + 1
	title := strings.TrimSpace(args.Title)
	if title == "" {
		title = fmt.Sprintf("导演台 %d", shotIndex)
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	sceneID := newDirectorID("scene")
	cameraID := newDirectorID("cam")
	shotID := newDirectorID("shot")
	nodeID := newDirectorID("director")

	objects := []any{}
	if args.WithDefaultActor == nil || *args.WithDefaultActor {
		objects = append(objects, map[string]any{
			"id":            newDirectorID("actor"),
			"name":          "演员 1",
			"kind":          "actor",
			"actorPreset":   "standard_male",
			"url":           directorDefaultActorURL,
			"mimeType":      "model/gltf-binary",
			"pose":          "stand",
			"color":         "#4f8ef7",
			"visible":       true,
			"castShadow":    true,
			"receiveShadow": true,
			"transform": map[string]any{
				"position": []float64{0, 0, 0},
				"rotation": []float64{0, 0, 0},
				"scale":    []float64{1, 1, 1},
			},
			"rig":           map[string]any{"status": "unmapped", "boneMap": map[string]any{}, "animationNames": []any{}},
			"motionClips":   []any{},
			"boneOverrides": map[string]any{},
			"boneTracks":    []any{},
			"keyframes":     []any{},
		})
	}

	camera := map[string]any{
		"id":            cameraID,
		"name":          "机位 1",
		"visible":       true,
		"lookAtMode":    "coordinates",
		"transform":     map[string]any{"position": []float64{0, 1.8, 6.5}, "rotation": []float64{0, 0, 0}, "scale": []float64{1, 1, 1}},
		"target":        []float64{0, 1.2, 0},
		"focalLength":   35.0,
		"fov":           math.Round(directorFocalLengthToFOV(35.0)*100) / 100,
		"aperture":      2.8,
		"focusDistance": 5.0,
		"near":          0.05,
		"far":           500.0,
		"keyframes":     []any{},
	}
	lights := []any{
		map[string]any{"id": newDirectorID("light"), "name": "主光", "type": "directional", "transform": map[string]any{"position": []float64{4, 6, 4}, "rotation": []float64{0, 0, 0}, "scale": []float64{1, 1, 1}}, "color": "#ffffff", "intensity": 2.4, "angle": math.Pi / 4, "penumbra": 0.35, "castShadow": true},
		map[string]any{"id": newDirectorID("light"), "name": "轮廓光", "type": "directional", "transform": map[string]any{"position": []float64{-4, 3, -2}, "rotation": []float64{0, 0, 0}, "scale": []float64{1, 1, 1}}, "color": "#ffffff", "intensity": 1.1, "angle": math.Pi / 4, "penumbra": 0.35, "castShadow": true},
		map[string]any{"id": newDirectorID("light"), "name": "环境光", "type": "ambient", "transform": map[string]any{"position": []float64{0, 0, 0}, "rotation": []float64{0, 0, 0}, "scale": []float64{1, 1, 1}}, "color": "#ffffff", "intensity": 0.65, "angle": math.Pi / 4, "penumbra": 0.35, "castShadow": false},
	}
	shot := map[string]any{
		"id":         shotID,
		"name":       fmt.Sprintf("镜头 %d", shotIndex),
		"cameraId":   cameraID,
		"duration":   5.0,
		"fps":        24,
		"shotSize":   "medium",
		"cameraMove": "static",
		"prompt":     "",
	}
	scene := map[string]any{
		"id":                   sceneID,
		"version":              1,
		"title":                title,
		"background":           bg,
		"environmentIntensity": 0.7,
		"gridVisible":          true,
		"gridSnap":             false,
		"panoramaRotation":     0,
		"panoramaRadius":       60,
		"ground":               map[string]any{"visible": true, "opacity": 0.4, "height": 0.0},
		"stageTransform":       map[string]any{"scale": 1.0, "position": []float64{0, 0, 0}, "rotation": []float64{0, 0, 0}},
		"labelsVisible":        true,
		"aspectRatio":          aspectRatio,
		"objects":              objects,
		"cameras":              []any{camera},
		"lights":               lights,
		"shots":                []any{shot},
		"activeShotId":         shotID,
		"createdAt":            now,
		"updatedAt":            now,
	}

	posX, posY := 240.0+float64(directorCount)*420.0, 200.0
	if args.Position != nil && !math.IsNaN(args.Position.X) && !math.IsNaN(args.Position.Y) {
		posX, posY = args.Position.X, args.Position.Y
	}
	node := map[string]any{
		"id":       nodeID,
		"type":     "director",
		"title":    title,
		"position": map[string]any{"x": posX, "y": posY},
		"width":    360,
		"height":   250,
		"metadata": map[string]any{
			"workflowKind":    "shot",
			"workflowTitle":   title,
			"shotIndex":       shotIndex,
			"status":          "idle",
			"directorSceneId": sceneID,
			"directorShotId":  shotID,
		},
	}

	doc["nodes"] = append(existingNodes, node)
	existingScenes, _ := doc["directorScenes"].([]any)
	doc["directorScenes"] = append(existingScenes, scene)

	newRev, err := commitTimelineDoc(ctx, args.CanvasID, *args.ExpectedRevision, doc)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"canvasId": args.CanvasID,
		"revision": newRev,
		"nodeId":   nodeID,
		"sceneId":  sceneID,
		"shotId":   shotID,
		"cameraId": cameraID,
		"scene":    scene,
	}, nil
}

type directorObjectPatch struct {
	ID            string               `json:"id,omitempty"`
	Name          string               `json:"name,omitempty"`
	Kind          string               `json:"kind,omitempty"`
	Primitive     string               `json:"primitive,omitempty"`
	ActorPreset   string               `json:"actorPreset,omitempty"`
	Pose          string               `json:"pose,omitempty"`
	Color         string               `json:"color,omitempty"`
	Visible       *bool                `json:"visible,omitempty"`
	Locked        *bool                `json:"locked,omitempty"`
	CastShadow    *bool                `json:"castShadow,omitempty"`
	ReceiveShadow *bool                `json:"receiveShadow,omitempty"`
	UniformScale  *float64             `json:"uniformScale,omitempty"`
	SourceNodeID  string               `json:"sourceNodeId,omitempty"`
	Position      []float64            `json:"position,omitempty"`
	Rotation      []float64            `json:"rotation,omitempty"`
	RotationDeg   []float64            `json:"rotationDeg,omitempty"`
	Scale         []float64            `json:"scale,omitempty"`
	Keyframes     []directorObjKFPatch `json:"keyframes,omitempty"`
}

type directorObjKFPatch struct {
	Time        float64   `json:"time"`
	Position    []float64 `json:"position,omitempty"`
	Rotation    []float64 `json:"rotation,omitempty"`
	RotationDeg []float64 `json:"rotationDeg,omitempty"`
	Scale       []float64 `json:"scale,omitempty"`
	Easing      string    `json:"easing,omitempty"`
}

type directorCameraPatch struct {
	ID               string               `json:"id,omitempty"`
	Name             string               `json:"name,omitempty"`
	Visible          *bool                `json:"visible,omitempty"`
	Position         []float64            `json:"position,omitempty"`
	Target           []float64            `json:"target,omitempty"`
	LookAtMode       string               `json:"lookAtMode,omitempty"`
	LookAtObjectID   *string              `json:"lookAtObjectId,omitempty"`
	FollowObjectID   *string              `json:"followObjectId,omitempty"`
	FocalLength      *float64             `json:"focalLength,omitempty"`
	FOV              *float64             `json:"fov,omitempty"`
	Aperture         *float64             `json:"aperture,omitempty"`
	FocusDistance    *float64             `json:"focusDistance,omitempty"`
	CameraMovePreset string               `json:"cameraMovePreset,omitempty"`
	MoveDistance     *float64             `json:"moveDistance,omitempty"`
	MoveAngleDeg     *float64             `json:"moveAngleDeg,omitempty"`
	MoveDuration     *float64             `json:"moveDuration,omitempty"`
	Keyframes        []directorCamKFPatch `json:"keyframes,omitempty"`
}

type directorCamKFPatch struct {
	Time        float64   `json:"time"`
	Position    []float64 `json:"position,omitempty"`
	Target      []float64 `json:"target,omitempty"`
	FocalLength *float64  `json:"focalLength,omitempty"`
	FOV         *float64  `json:"fov,omitempty"`
	Easing      string    `json:"easing,omitempty"`
}

type directorLightPatch struct {
	ID         string    `json:"id,omitempty"`
	Name       string    `json:"name,omitempty"`
	Type       string    `json:"type,omitempty"`
	Position   []float64 `json:"position,omitempty"`
	Color      string    `json:"color,omitempty"`
	Intensity  *float64  `json:"intensity,omitempty"`
	Angle      *float64  `json:"angle,omitempty"`
	Penumbra   *float64  `json:"penumbra,omitempty"`
	CastShadow *bool     `json:"castShadow,omitempty"`
}

type directorShotPatch struct {
	ID         string   `json:"id,omitempty"`
	Name       string   `json:"name,omitempty"`
	CameraID   string   `json:"cameraId,omitempty"`
	Duration   *float64 `json:"duration,omitempty"`
	FPS        *int     `json:"fps,omitempty"`
	ShotSize   string   `json:"shotSize,omitempty"`
	CameraMove string   `json:"cameraMove,omitempty"`
	Prompt     *string  `json:"prompt,omitempty"`
}

func opCanvasDirectorScenePatch(ctx *Context, raw json.RawMessage) (any, error) {
	var args struct {
		CanvasID         string `json:"canvasId"`
		ExpectedRevision *int64 `json:"expectedRevision"`
		NodeID           string `json:"nodeId,omitempty"`
		SceneID          string `json:"sceneId,omitempty"`
		ScenePatch       *struct {
			Title                *string  `json:"title,omitempty"`
			Background           *string  `json:"background,omitempty"`
			EnvironmentIntensity *float64 `json:"environmentIntensity,omitempty"`
			AspectRatio          *string  `json:"aspectRatio,omitempty"`
			GridVisible          *bool    `json:"gridVisible,omitempty"`
			LabelsVisible        *bool    `json:"labelsVisible,omitempty"`
			ActiveShotID         *string  `json:"activeShotId,omitempty"`
			Ground               *struct {
				Visible *bool    `json:"visible,omitempty"`
				Opacity *float64 `json:"opacity,omitempty"`
				Height  *float64 `json:"height,omitempty"`
			} `json:"ground,omitempty"`
		} `json:"scenePatch,omitempty"`
		UpsertObjects   []directorObjectPatch `json:"upsertObjects,omitempty"`
		DeleteObjectIDs []string              `json:"deleteObjectIds,omitempty"`
		UpsertCameras   []directorCameraPatch `json:"upsertCameras,omitempty"`
		DeleteCameraIDs []string              `json:"deleteCameraIds,omitempty"`
		UpsertLights    []directorLightPatch  `json:"upsertLights,omitempty"`
		DeleteLightIDs  []string              `json:"deleteLightIds,omitempty"`
		UpsertShots     []directorShotPatch   `json:"upsertShots,omitempty"`
		DeleteShotIDs   []string              `json:"deleteShotIds,omitempty"`
	}
	if err := decodeParams(raw, &args); err != nil {
		return nil, err
	}
	args.CanvasID = strings.TrimSpace(args.CanvasID)
	if args.CanvasID == "" || args.ExpectedRevision == nil || *args.ExpectedRevision < 0 {
		return nil, InvalidArg("invalid_params", "需要有效的 canvasId 和 expectedRevision")
	}

	doc, err := canvasDocAtRevision(ctx, args.CanvasID, *args.ExpectedRevision)
	if err != nil {
		return nil, err
	}
	scene, nodeID, sceneIdx, err := findDirectorTarget(doc, args.NodeID, args.SceneID)
	if err != nil {
		return nil, err
	}

	// Build lookup for canvas image nodes so billboard sourceNodeId resolves cleanly.
	imageNodesByID := map[string]map[string]any{}
	for _, item := range canvasNodes(doc) {
		node, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if strings.ToLower(strings.TrimSpace(digestString(node, "type"))) == "image" {
			if nid := strings.TrimSpace(digestString(node, "id")); nid != "" {
				imageNodesByID[nid] = node
			}
		}
	}

	// 1. Scene-level patch
	if sp := args.ScenePatch; sp != nil {
		if sp.Title != nil && strings.TrimSpace(*sp.Title) != "" {
			scene["title"] = strings.TrimSpace(*sp.Title)
		}
		if sp.Background != nil && strings.TrimSpace(*sp.Background) != "" {
			scene["background"] = strings.TrimSpace(*sp.Background)
		}
		if sp.EnvironmentIntensity != nil {
			v := *sp.EnvironmentIntensity
			if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 5 {
				return nil, InvalidArg("invalid_params", "environmentIntensity 需在 0–5 之间")
			}
			scene["environmentIntensity"] = v
		}
		if sp.AspectRatio != nil {
			ar := strings.TrimSpace(*sp.AspectRatio)
			if !validDirectorAspectRatios[ar] {
				return nil, InvalidArg("invalid_params", "不支持的画幅比例: "+ar)
			}
			scene["aspectRatio"] = ar
		}
		if sp.GridVisible != nil {
			scene["gridVisible"] = *sp.GridVisible
		}
		if sp.LabelsVisible != nil {
			scene["labelsVisible"] = *sp.LabelsVisible
		}
		if sp.Ground != nil {
			ground, _ := scene["ground"].(map[string]any)
			if ground == nil {
				ground = map[string]any{"visible": true, "opacity": 0.4, "height": 0.0}
			}
			if sp.Ground.Visible != nil {
				ground["visible"] = *sp.Ground.Visible
			}
			if sp.Ground.Opacity != nil {
				v := *sp.Ground.Opacity
				if math.IsNaN(v) || v < 0 || v > 1 {
					return nil, InvalidArg("invalid_params", "ground.opacity 需在 0–1 之间")
				}
				ground["opacity"] = v
			}
			if sp.Ground.Height != nil {
				v := *sp.Ground.Height
				if math.IsNaN(v) || v < -2 || v > 2 {
					return nil, InvalidArg("invalid_params", "ground.height 需在 -2 到 2 之间")
				}
				ground["height"] = v
			}
			scene["ground"] = ground
		}
	}

	// 2. Objects
	objects := mapSliceField(scene, "objects")
	if len(args.DeleteObjectIDs) > 0 {
		del := stringSet(args.DeleteObjectIDs)
		objects = filterMapSlice(objects, func(m map[string]any) bool { return !del[digestString(m, "id")] })
	}
	for _, patch := range args.UpsertObjects {
		var target map[string]any
		targetIdx := -1
		pid := strings.TrimSpace(patch.ID)
		pname := strings.TrimSpace(patch.Name)
		for i, obj := range objects {
			if (pid != "" && digestString(obj, "id") == pid) || (pid == "" && pname != "" && digestString(obj, "name") == pname) {
				target = obj
				targetIdx = i
				break
			}
		}
		if target == nil {
			if len(objects) >= maxDirectorSceneObjects {
				return nil, InvalidArg("director_object_limit", fmt.Sprintf("3D 场景最多包含 %d 个对象", maxDirectorSceneObjects))
			}
			created, err := newDirectorObjectFromPatch(patch, imageNodesByID)
			if err != nil {
				return nil, err
			}
			objects = append(objects, created)
		} else {
			if err := applyDirectorObjectPatch(target, patch, imageNodesByID); err != nil {
				return nil, err
			}
			objects[targetIdx] = target
		}
	}
	scene["objects"] = directorMapSliceToAny(objects)

	// Determine active shot duration for cameraMovePreset default
	shots := mapSliceField(scene, "shots")
	activeShotID := digestString(scene, "activeShotId")
	defaultMoveDuration := 5.0
	for _, sh := range shots {
		if digestString(sh, "id") == activeShotID {
			if d, ok := sh["duration"].(float64); ok && d > 0 {
				defaultMoveDuration = d
			}
			break
		}
	}

	// 3. Cameras
	cameras := mapSliceField(scene, "cameras")
	if len(args.DeleteCameraIDs) > 0 {
		del := stringSet(args.DeleteCameraIDs)
		kept := filterMapSlice(cameras, func(m map[string]any) bool { return !del[digestString(m, "id")] })
		if len(kept) == 0 {
			return nil, InvalidArg("director_camera_required", "3D 场景至少需要保留 1 个摄影机位")
		}
		cameras = kept
	}
	for _, patch := range args.UpsertCameras {
		var target map[string]any
		targetIdx := -1
		pid := strings.TrimSpace(patch.ID)
		pname := strings.TrimSpace(patch.Name)
		for i, cam := range cameras {
			if (pid != "" && digestString(cam, "id") == pid) || (pid == "" && pname != "" && digestString(cam, "name") == pname) {
				target = cam
				targetIdx = i
				break
			}
		}
		if target == nil {
			if len(cameras) >= maxDirectorSceneCameras {
				return nil, InvalidArg("director_camera_limit", fmt.Sprintf("3D 场景最多包含 %d 个机位", maxDirectorSceneCameras))
			}
			created, err := newDirectorCameraFromPatch(patch, defaultMoveDuration)
			if err != nil {
				return nil, err
			}
			cameras = append(cameras, created)
		} else {
			if err := applyDirectorCameraPatch(target, patch, defaultMoveDuration); err != nil {
				return nil, err
			}
			cameras[targetIdx] = target
		}
	}
	scene["cameras"] = directorMapSliceToAny(cameras)

	// 4. Lights
	lights := mapSliceField(scene, "lights")
	if len(args.DeleteLightIDs) > 0 {
		del := stringSet(args.DeleteLightIDs)
		lights = filterMapSlice(lights, func(m map[string]any) bool { return !del[digestString(m, "id")] })
	}
	for _, patch := range args.UpsertLights {
		var target map[string]any
		targetIdx := -1
		pid := strings.TrimSpace(patch.ID)
		pname := strings.TrimSpace(patch.Name)
		for i, lt := range lights {
			if (pid != "" && digestString(lt, "id") == pid) || (pid == "" && pname != "" && digestString(lt, "name") == pname) {
				target = lt
				targetIdx = i
				break
			}
		}
		if target == nil {
			if len(lights) >= maxDirectorSceneLights {
				return nil, InvalidArg("director_light_limit", fmt.Sprintf("3D 场景最多包含 %d 盏灯光", maxDirectorSceneLights))
			}
			created, err := newDirectorLightFromPatch(patch)
			if err != nil {
				return nil, err
			}
			lights = append(lights, created)
		} else {
			if err := applyDirectorLightPatch(target, patch); err != nil {
				return nil, err
			}
			lights[targetIdx] = target
		}
	}
	scene["lights"] = directorMapSliceToAny(lights)

	// 5. Shots
	if len(args.DeleteShotIDs) > 0 {
		del := stringSet(args.DeleteShotIDs)
		kept := filterMapSlice(shots, func(m map[string]any) bool { return !del[digestString(m, "id")] })
		if len(kept) == 0 {
			return nil, InvalidArg("director_shot_required", "3D 场景至少需要保留 1 个镜头")
		}
		shots = kept
	}
	firstCamID := ""
	if len(cameras) > 0 {
		firstCamID = digestString(cameras[0], "id")
	}
	camIDs := map[string]bool{}
	for _, cam := range cameras {
		camIDs[digestString(cam, "id")] = true
	}
	for _, patch := range args.UpsertShots {
		var target map[string]any
		targetIdx := -1
		pid := strings.TrimSpace(patch.ID)
		pname := strings.TrimSpace(patch.Name)
		for i, sh := range shots {
			if (pid != "" && digestString(sh, "id") == pid) || (pid == "" && pname != "" && digestString(sh, "name") == pname) {
				target = sh
				targetIdx = i
				break
			}
		}
		if target == nil {
			if len(shots) >= maxDirectorSceneShots {
				return nil, InvalidArg("director_shot_limit", fmt.Sprintf("3D 场景最多包含 %d 个镜头", maxDirectorSceneShots))
			}
			created, err := newDirectorShotFromPatch(patch, firstCamID, camIDs)
			if err != nil {
				return nil, err
			}
			shots = append(shots, created)
		} else {
			if err := applyDirectorShotPatch(target, patch, camIDs); err != nil {
				return nil, err
			}
			shots[targetIdx] = target
		}
	}
	scene["shots"] = directorMapSliceToAny(shots)

	if args.ScenePatch != nil && args.ScenePatch.ActiveShotID != nil {
		reqShot := strings.TrimSpace(*args.ScenePatch.ActiveShotID)
		found := false
		for _, sh := range shots {
			if digestString(sh, "id") == reqShot {
				found = true
				break
			}
		}
		if !found {
			return nil, InvalidArg("director_shot_not_found", "activeShotId 指向的镜头不存在: "+reqShot)
		}
		scene["activeShotId"] = reqShot
	} else if len(shots) > 0 {
		currentActive := digestString(scene, "activeShotId")
		exists := false
		for _, sh := range shots {
			if digestString(sh, "id") == currentActive {
				exists = true
				break
			}
		}
		if !exists {
			scene["activeShotId"] = digestString(shots[0], "id")
		}
	}

	scene["updatedAt"] = time.Now().UTC().Format(time.RFC3339Nano)

	rawScenes, _ := doc["directorScenes"].([]any)
	if sceneIdx >= 0 && sceneIdx < len(rawScenes) {
		rawScenes[sceneIdx] = scene
		doc["directorScenes"] = rawScenes
	}

	newRev, err := commitTimelineDoc(ctx, args.CanvasID, *args.ExpectedRevision, doc)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"canvasId":    args.CanvasID,
		"revision":    newRev,
		"nodeId":      nodeID,
		"sceneId":     digestString(scene, "id"),
		"objectCount": len(objects),
		"cameraCount": len(cameras),
		"lightCount":  len(lights),
		"shotCount":   len(shots),
		"scene":       scene,
	}, nil
}
