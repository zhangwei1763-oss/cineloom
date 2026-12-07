package operations

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func TestCanvasDirectorSceneLifecycleAndPatch(t *testing.T) {
	initial := json.RawMessage(`{
		"id": "canvas",
		"revision": 1,
		"title": "3D 导演测试画布",
		"nodes": [
			{
				"id": "img-hero",
				"type": "image",
				"title": "主角设定图",
				"metadata": {
					"url": "/api/resources/res-hero/content",
					"resourceId": "res-hero"
				}
			}
		],
		"connections": []
	}`)
	d := &timelineDomain{doc: initial}
	ctx := &Context{UserID: "owner", Domain: d}

	// 1. Get on empty canvas lists 0 scenes.
	rawGetEmpty, _ := json.Marshal(map[string]any{"canvasId": "canvas"})
	resEmpty, err := opCanvasDirectorSceneGet(ctx, rawGetEmpty)
	if err != nil {
		t.Fatalf("get empty failed: %v", err)
	}
	emptyMap := resEmpty.(map[string]any)
	if scenes, ok := emptyMap["scenes"].([]map[string]any); !ok || len(scenes) != 0 {
		t.Fatalf("expected 0 scenes, got %#v", emptyMap["scenes"])
	}

	// 2. Create a 3D Director scene with default actor, lights, camera, shot.
	rawCreate, _ := json.Marshal(map[string]any{
		"canvasId":         "canvas",
		"expectedRevision": 1,
		"title":            "开场对峙",
		"aspectRatio":      "16:9",
		"background":       "#10141c",
		"withDefaultActor": true,
	})
	resCreate, err := opCanvasDirectorSceneCreate(ctx, rawCreate)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	created := resCreate.(map[string]any)
	if created["revision"] != int64(2) {
		t.Fatalf("expected revision=2, got %v", created["revision"])
	}
	nodeID, _ := created["nodeId"].(string)
	sceneID, _ := created["sceneId"].(string)
	camID, _ := created["cameraId"].(string)
	shotID, _ := created["shotId"].(string)
	if nodeID == "" || sceneID == "" || camID == "" || shotID == "" {
		t.Fatalf("missing ids in create result: %+v", created)
	}

	// 3. Get without nodeId/sceneId auto-returns the unique scene.
	resGet, err := opCanvasDirectorSceneGet(ctx, rawGetEmpty)
	if err != nil {
		t.Fatalf("get after create failed: %v", err)
	}
	getMap := resGet.(map[string]any)
	if scenes, ok := getMap["scenes"].([]map[string]any); !ok || len(scenes) != 1 || getMap["scene"] == nil {
		t.Fatalf("expected unique scene returned, got %+v", getMap)
	}

	// 4. Patch scene: upsert primitive with rotationDeg, actor with pose & keyframes,
	//    billboard referencing img-hero, camera with focalLength + cameraMovePreset,
	//    light, and second shot.
	rawPatch, _ := json.Marshal(map[string]any{
		"canvasId":         "canvas",
		"expectedRevision": 2,
		"nodeId":           nodeID,
		"scenePatch": map[string]any{
			"background":           "#090d16",
			"environmentIntensity": 0.9,
			"ground": map[string]any{
				"visible": true,
				"opacity": 0.6,
				"height":  0.0,
			},
		},
		"upsertObjects": []any{
			map[string]any{
				"id":          "prop-table",
				"name":        "木桌",
				"kind":        "primitive",
				"primitive":   "box",
				"color":       "#8b5a2b",
				"position":    []float64{0, 0.375, 0},
				"rotationDeg": []float64{0, 90, 0},
				"scale":       []float64{1.4, 0.75, 0.7},
			},
			map[string]any{
				"id":          "actor-b",
				"name":        "女主",
				"kind":        "actor",
				"actorPreset": "standard_female",
				"pose":        "arms_crossed",
				"position":    []float64{1.2, 0, 0},
				"rotationDeg": []float64{0, -90, 0},
				"keyframes": []any{
					map[string]any{"time": 0, "position": []float64{1.2, 0, 0}, "easing": "smooth"},
					map[string]any{"time": 3, "position": []float64{0.6, 0, 0.2}, "easing": "smooth"},
				},
			},
			map[string]any{
				"id":           "card-hero",
				"name":         "主角立牌",
				"kind":         "billboard",
				"sourceNodeId": "img-hero",
				"position":     []float64{-1.2, 0.85, 0},
			},
		},
		"upsertCameras": []any{
			map[string]any{
				"id":               camID,
				"focalLength":      50,
				"position":         []float64{0, 1.55, 4.0},
				"target":           []float64{0, 1.3, 0},
				"cameraMovePreset": "orbit_left",
				"moveAngleDeg":     45,
				"moveDuration":     4,
			},
			map[string]any{
				"id":          "cam-closeup",
				"name":        "特写机位",
				"position":    []float64{0.2, 1.55, 1.6},
				"target":      []float64{1.2, 1.5, 0},
				"focalLength": 85,
			},
		},
		"upsertLights": []any{
			map[string]any{
				"id":        "light-neon",
				"name":      "霓虹补光",
				"type":      "point",
				"position":  []float64{-2.5, 2.2, 1.5},
				"color":     "#38bdf8",
				"intensity": 1.8,
			},
		},
		"upsertShots": []any{
			map[string]any{
				"id":         "shot-2",
				"name":       "特写反打",
				"cameraId":   "cam-closeup",
				"duration":   3.5,
				"fps":        24,
				"shotSize":   "close_up",
				"cameraMove": "push_in",
				"prompt":     "女主眼神特写",
			},
		},
	})
	resPatch, err := opCanvasDirectorScenePatch(ctx, rawPatch)
	if err != nil {
		t.Fatalf("patch failed: %v", err)
	}
	patched := resPatch.(map[string]any)
	if patched["revision"] != int64(3) {
		t.Fatalf("expected revision=3, got %v", patched["revision"])
	}
	if patched["objectCount"] != 4 { // default actor + table + actor-b + card-hero
		t.Fatalf("expected objectCount=4, got %v", patched["objectCount"])
	}
	if patched["cameraCount"] != 2 {
		t.Fatalf("expected cameraCount=2, got %v", patched["cameraCount"])
	}
	if patched["shotCount"] != 2 {
		t.Fatalf("expected shotCount=2, got %v", patched["shotCount"])
	}

	scene := patched["scene"].(map[string]any)
	objs := mapSliceField(scene, "objects")
	byID := map[string]map[string]any{}
	for _, obj := range objs {
		byID[digestString(obj, "id")] = obj
	}
	table := byID["prop-table"]
	if table == nil {
		t.Fatalf("missing prop-table")
	}
	tableTransform := table["transform"].(map[string]any)
	rot := tableTransform["rotation"].([]float64)
	if math.Abs(rot[1]-math.Pi/2) > 0.001 {
		t.Fatalf("expected 90deg -> pi/2 rad, got %v", rot)
	}

	actorB := byID["actor-b"]
	if digestString(actorB, "url") != directorDefaultFemaleActorURL || digestString(actorB, "pose") != "arms_crossed" {
		t.Fatalf("unexpected actor-b: %+v", actorB)
	}
	if kfs, ok := actorB["keyframes"].([]any); !ok || len(kfs) != 2 {
		t.Fatalf("expected 2 actor keyframes, got %+v", actorB["keyframes"])
	}

	card := byID["card-hero"]
	if digestString(card, "url") != "/api/resources/res-hero/content" || digestString(card, "sourceNodeId") != "img-hero" {
		t.Fatalf("billboard did not resolve image node url: %+v", card)
	}

	cams := mapSliceField(scene, "cameras")
	var mainCam map[string]any
	for _, c := range cams {
		if digestString(c, "id") == camID {
			mainCam = c
		}
	}
	if mainCam == nil {
		t.Fatalf("missing main cam")
	}
	fov, _ := mainCam["fov"].(float64)
	expectedFOV := directorFocalLengthToFOV(50)
	if math.Abs(fov-expectedFOV) > 0.1 {
		t.Fatalf("expected focalLength 50 -> fov ~%.2f, got %.2f", expectedFOV, fov)
	}
	camKFs, _ := mainCam["keyframes"].([]any)
	if len(camKFs) != 5 {
		t.Fatalf("expected orbit_left to generate 5 keyframes, got %d", len(camKFs))
	}

	// 5. Reject deleting all cameras or shots, and reject stale revision.
	rawBadDel, _ := json.Marshal(map[string]any{
		"canvasId":         "canvas",
		"expectedRevision": 3,
		"nodeId":           nodeID,
		"deleteCameraIds":  []string{camID, "cam-closeup"},
	})
	if _, err := opCanvasDirectorScenePatch(ctx, rawBadDel); err == nil {
		t.Fatalf("expected error when deleting all cameras")
	}

	rawStale, _ := json.Marshal(map[string]any{
		"canvasId":         "canvas",
		"expectedRevision": 2,
		"nodeId":           nodeID,
		"deleteObjectIds":  []string{"prop-table"},
	})
	if _, err := opCanvasDirectorScenePatch(ctx, rawStale); err == nil || AsError(err).Reason != "revision_conflict" {
		t.Fatalf("expected revision_conflict, got %v", err)
	}
}

func TestCanvasUIControlCaptureDirectorShot(t *testing.T) {
	reg, binder, _, bridge, _ := setupMediaProcessTestEnv(t)
	binder.doc["nodes"] = append(binder.doc["nodes"].([]any), map[string]any{
		"id":       "dir-1",
		"type":     "director",
		"title":    "导演台 1",
		"metadata": map[string]any{"directorSceneId": "scene-1"},
	})

	sub := bridge.SubscribeStream("u1", "c-mp", "desktop-dir")
	defer sub.Cancel()

	// Non-director node rejected.
	if _, err := reg.Execute(Request{
		Op:     "canvas.ui.control",
		UserID: "u1",
		Caller: Caller{Kind: CallerAssistant, Scope: allowAllScope{}},
		Params: json.RawMessage(`{"canvasId":"c-mp","action":"capture_director_shot","nodeId":"img-1"}`),
	}); err == nil || AsError(err).Reason != "invalid_node_type" {
		t.Fatalf("expected invalid_node_type for image node, got %v", err)
	}

	// Director node succeeds and publishes UI command.
	res, err := reg.Execute(Request{
		Op:     "canvas.ui.control",
		UserID: "u1",
		Caller: Caller{Kind: CallerAssistant, Scope: allowAllScope{}},
		Params: json.RawMessage(`{"canvasId":"c-mp","action":"capture_director_shot","nodeId":"dir-1"}`),
	})
	if err != nil {
		t.Fatalf("capture_director_shot failed: %v", err)
	}
	if published, _ := res.Result.(map[string]any)["published"].(bool); !published {
		t.Fatalf("expected published=true, got %+v", res.Result)
	}
	select {
	case cmd := <-sub.Commands:
		if cmd.Action != "capture_director_shot" || cmd.NodeID != "dir-1" {
			t.Fatalf("unexpected UI command: %+v", cmd)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for capture_director_shot UI command")
	}
}
