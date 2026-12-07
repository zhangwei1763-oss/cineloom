package operations

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
)

func newDirectorID(prefix string) string {
	var buf [6]byte
	_, _ = rand.Read(buf[:])
	return prefix + "-" + hex.EncodeToString(buf[:])
}

func directorFocalLengthToFOV(focal float64) float64 {
	if focal < 1 {
		focal = 1
	}
	return (2 * math.Atan(36.0/(2.0*focal)) * 180.0) / math.Pi
}

func directorFOVToFocalLength(fov float64) float64 {
	if fov < 1 {
		fov = 1
	}
	if fov > 179 {
		fov = 179
	}
	return 18.0 / math.Tan((fov*math.Pi)/360.0)
}

func isFiniteVec3(v []float64) bool {
	if len(v) != 3 {
		return false
	}
	for _, n := range v {
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return false
		}
	}
	return true
}

func degToRadVec3(deg []float64) []float64 {
	return []float64{
		deg[0] * math.Pi / 180.0,
		deg[1] * math.Pi / 180.0,
		deg[2] * math.Pi / 180.0,
	}
}

func normalizeVec3Field(raw any, fallback []float64) []float64 {
	arr, ok := raw.([]any)
	if !ok || len(arr) != 3 {
		return append([]float64(nil), fallback...)
	}
	out := make([]float64, 3)
	for i := 0; i < 3; i++ {
		n, ok := arr[i].(float64)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return append([]float64(nil), fallback...)
		}
		out[i] = n
	}
	return out
}

func readDirectorScenes(doc map[string]any) []map[string]any {
	rawList, _ := doc["directorScenes"].([]any)
	scenes := make([]map[string]any, 0, len(rawList))
	for _, item := range rawList {
		if m, ok := item.(map[string]any); ok {
			scenes = append(scenes, m)
		}
	}
	return scenes
}

func findDirectorTarget(doc map[string]any, nodeID, sceneID string) (map[string]any, string, int, error) {
	scenes := readDirectorScenes(doc)
	nodeID = strings.TrimSpace(nodeID)
	sceneID = strings.TrimSpace(sceneID)

	nodeToScene := map[string]string{}
	sceneToNode := map[string]string{}
	for _, item := range canvasNodes(doc) {
		node, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if strings.ToLower(strings.TrimSpace(digestString(node, "type"))) != "director" {
			continue
		}
		nid := strings.TrimSpace(digestString(node, "id"))
		meta, _ := node["metadata"].(map[string]any)
		sid := strings.TrimSpace(digestString(meta, "directorSceneId"))
		if nid != "" && sid != "" {
			nodeToScene[nid] = sid
			if _, exists := sceneToNode[sid]; !exists {
				sceneToNode[sid] = nid
			}
		}
	}

	if nodeID != "" {
		resolvedSceneID, ok := nodeToScene[nodeID]
		if !ok {
			return nil, "", -1, NotFound("director_node_not_found", "画布上不存在该 3D 导演台节点: "+nodeID)
		}
		if sceneID != "" && sceneID != resolvedSceneID {
			return nil, "", -1, InvalidArg("director_scene_mismatch", "指定的 nodeId 与 sceneId 不匹配")
		}
		sceneID = resolvedSceneID
	}

	if sceneID == "" {
		if len(scenes) == 0 {
			return nil, "", -1, NotFound("director_scene_not_found", "当前画布还没有 3D 导演台场景，请先调用 canvas.director.scene.create 创建")
		}
		if len(scenes) > 1 {
			return nil, "", -1, InvalidArg("director_scene_ambiguous", "画布存在多个 3D 导演台场景，请指定 nodeId 或 sceneId")
		}
		sid := strings.TrimSpace(digestString(scenes[0], "id"))
		return scenes[0], sceneToNode[sid], 0, nil
	}

	for i, sc := range scenes {
		if strings.TrimSpace(digestString(sc, "id")) == sceneID {
			resolvedNode := nodeID
			if resolvedNode == "" {
				resolvedNode = sceneToNode[sceneID]
			}
			return sc, resolvedNode, i, nil
		}
	}
	return nil, "", -1, NotFound("director_scene_not_found", "未找到对应的 3D 导演台场景: "+sceneID)
}

func newDirectorObjectFromPatch(p directorObjectPatch, imageNodesByID map[string]map[string]any) (map[string]any, error) {
	kind := strings.TrimSpace(p.Kind)
	if kind == "" {
		if strings.TrimSpace(p.ActorPreset) != "" || strings.TrimSpace(p.Pose) != "" {
			kind = "actor"
		} else if strings.TrimSpace(p.SourceNodeID) != "" {
			kind = "billboard"
		} else {
			kind = "primitive"
		}
	}
	if kind != "primitive" && kind != "actor" && kind != "billboard" && kind != "model" {
		return nil, InvalidArg("invalid_params", "不支持的对象 kind: "+kind)
	}
	id := strings.TrimSpace(p.ID)
	if id == "" {
		id = newDirectorID(kind)
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		switch kind {
		case "actor":
			name = "演员"
		case "billboard":
			name = "图片立牌"
		default:
			name = "道具"
		}
	}

	defaultPos := []float64{0, 0.5, 0}
	defaultScale := []float64{1, 1, 1}
	defaultColor := "#8795a5"
	if kind == "actor" {
		defaultPos = []float64{0, 0, 0}
		defaultColor = "#4f8ef7"
	} else if kind == "billboard" {
		defaultPos = []float64{0, 1.1, 0}
		defaultScale = []float64{1.6, 0.9, 1}
		defaultColor = "#ffffff"
	}

	obj := map[string]any{
		"id":            id,
		"name":          name,
		"kind":          kind,
		"color":         defaultColor,
		"visible":       true,
		"castShadow":    true,
		"receiveShadow": true,
		"transform": map[string]any{
			"position": defaultPos,
			"rotation": []float64{0, 0, 0},
			"scale":    defaultScale,
		},
		"keyframes": []any{},
	}

	switch kind {
	case "primitive":
		prim := strings.TrimSpace(p.Primitive)
		if prim == "" {
			prim = "box"
		}
		if !validDirectorPrimitives[prim] {
			return nil, InvalidArg("invalid_params", "不支持的几何体 primitive: "+prim)
		}
		obj["primitive"] = prim
	case "actor":
		preset := strings.TrimSpace(p.ActorPreset)
		if preset == "" {
			preset = "standard_male"
		}
		if !validDirectorActorPresets[preset] {
			return nil, InvalidArg("invalid_params", "不支持的演员体型 actorPreset: "+preset)
		}
		obj["actorPreset"] = preset
		if preset == "standard_female" {
			obj["url"] = directorDefaultFemaleActorURL
		} else if preset != "geometric" {
			obj["url"] = directorDefaultActorURL
		}
		obj["mimeType"] = "model/gltf-binary"
		obj["pose"] = "stand"
		obj["rig"] = map[string]any{"status": "unmapped", "boneMap": map[string]any{}, "animationNames": []any{}}
		obj["motionClips"] = []any{}
		obj["boneOverrides"] = map[string]any{}
		obj["boneTracks"] = []any{}
	case "billboard":
		obj["primitive"] = "plane"
		srcID := strings.TrimSpace(p.SourceNodeID)
		if srcID == "" {
			return nil, InvalidArg("invalid_params", "新建图片立牌（kind=billboard）必须指定 sourceNodeId")
		}
		imgNode, ok := imageNodesByID[srcID]
		if !ok {
			return nil, NotFound("billboard_image_not_found", "画布上不存在该图片节点: "+srcID)
		}
		meta, _ := imgNode["metadata"].(map[string]any)
		obj["sourceNodeId"] = srcID
		sk, urlStr := resolveDirectorBillboardMedia(meta)
		if sk != "" {
			obj["storageKey"] = sk
		}
		if urlStr != "" {
			obj["url"] = urlStr
		}
	}

	if err := applyDirectorObjectPatch(obj, p, imageNodesByID); err != nil {
		return nil, err
	}
	return obj, nil
}

func resolveDirectorBillboardMedia(meta map[string]any) (string, string) {
	if meta == nil {
		return "", ""
	}
	sk := strings.TrimSpace(digestString(meta, "storageKey"))
	if sk == "" {
		if rid := strings.TrimSpace(digestString(meta, "resourceId")); rid != "" {
			sk = "resource:" + rid
		}
	}
	for _, key := range []string{"content", "url", "imageUrl"} {
		if v := strings.TrimSpace(digestString(meta, key)); v != "" {
			return sk, v
		}
	}
	return sk, ""
}

func applyDirectorObjectPatch(obj map[string]any, p directorObjectPatch, imageNodesByID map[string]map[string]any) error {
	if name := strings.TrimSpace(p.Name); name != "" {
		obj["name"] = name
	}
	if prim := strings.TrimSpace(p.Primitive); prim != "" {
		if !validDirectorPrimitives[prim] {
			return InvalidArg("invalid_params", "不支持的几何体 primitive: "+prim)
		}
		obj["primitive"] = prim
	}
	if preset := strings.TrimSpace(p.ActorPreset); preset != "" {
		if !validDirectorActorPresets[preset] {
			return InvalidArg("invalid_params", "不支持的演员体型 actorPreset: "+preset)
		}
		obj["actorPreset"] = preset
		if preset == "standard_female" {
			obj["url"] = directorDefaultFemaleActorURL
		} else if preset == "geometric" {
			delete(obj, "url")
		} else {
			obj["url"] = directorDefaultActorURL
		}
	}
	if pose := strings.TrimSpace(p.Pose); pose != "" {
		if !validDirectorPoses[pose] {
			return InvalidArg("invalid_params", "不支持的人物姿态 pose: "+pose)
		}
		obj["pose"] = pose
	}
	if color := strings.TrimSpace(p.Color); color != "" {
		obj["color"] = color
	}
	if p.Visible != nil {
		obj["visible"] = *p.Visible
	}
	if p.Locked != nil {
		obj["locked"] = *p.Locked
	}
	if p.CastShadow != nil {
		obj["castShadow"] = *p.CastShadow
	}
	if p.ReceiveShadow != nil {
		obj["receiveShadow"] = *p.ReceiveShadow
	}
	if p.UniformScale != nil {
		v := *p.UniformScale
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0.05 || v > 50 {
			return InvalidArg("invalid_params", "uniformScale 需在 0.05–50 之间")
		}
		obj["uniformScale"] = v
	}
	if srcID := strings.TrimSpace(p.SourceNodeID); srcID != "" && digestString(obj, "kind") == "billboard" {
		imgNode, ok := imageNodesByID[srcID]
		if !ok {
			return NotFound("billboard_image_not_found", "画布上不存在该图片节点: "+srcID)
		}
		meta, _ := imgNode["metadata"].(map[string]any)
		obj["sourceNodeId"] = srcID
		sk, urlStr := resolveDirectorBillboardMedia(meta)
		if sk != "" {
			obj["storageKey"] = sk
		}
		if urlStr != "" {
			obj["url"] = urlStr
		}
	}

	tr, _ := obj["transform"].(map[string]any)
	if tr == nil {
		tr = map[string]any{"position": []float64{0, 0, 0}, "rotation": []float64{0, 0, 0}, "scale": []float64{1, 1, 1}}
	}
	if len(p.Position) > 0 {
		if !isFiniteVec3(p.Position) {
			return InvalidArg("invalid_params", "position 必须是 3 个有限数值 [x, y, z]")
		}
		tr["position"] = p.Position
	}
	if len(p.RotationDeg) > 0 {
		if !isFiniteVec3(p.RotationDeg) {
			return InvalidArg("invalid_params", "rotationDeg 必须是 3 个有限数值 [rx, ry, rz]")
		}
		tr["rotation"] = degToRadVec3(p.RotationDeg)
	} else if len(p.Rotation) > 0 {
		if !isFiniteVec3(p.Rotation) {
			return InvalidArg("invalid_params", "rotation 必须是 3 个有限数值 [rx, ry, rz]")
		}
		tr["rotation"] = p.Rotation
	}
	if len(p.Scale) > 0 {
		if !isFiniteVec3(p.Scale) {
			return InvalidArg("invalid_params", "scale 必须是 3 个有限数值 [sx, sy, sz]")
		}
		tr["scale"] = p.Scale
	}
	obj["transform"] = tr

	if p.Keyframes != nil {
		if len(p.Keyframes) > maxDirectorKeyframesPerTrack {
			return InvalidArg("invalid_params", fmt.Sprintf("单对象最多设置 %d 个关键帧", maxDirectorKeyframesPerTrack))
		}
		basePos := normalizeVec3Field(tr["position"], []float64{0, 0, 0})
		baseRot := normalizeVec3Field(tr["rotation"], []float64{0, 0, 0})
		baseScale := normalizeVec3Field(tr["scale"], []float64{1, 1, 1})
		kfs := make([]any, 0, len(p.Keyframes))
		for _, kf := range p.Keyframes {
			if math.IsNaN(kf.Time) || math.IsInf(kf.Time, 0) || kf.Time < 0 || kf.Time > 120 {
				return InvalidArg("invalid_params", "关键帧 time 需在 0–120 秒之间")
			}
			pos := basePos
			if len(kf.Position) > 0 {
				if !isFiniteVec3(kf.Position) {
					return InvalidArg("invalid_params", "关键帧 position 无效")
				}
				pos = kf.Position
			}
			rot := baseRot
			if len(kf.RotationDeg) > 0 {
				if !isFiniteVec3(kf.RotationDeg) {
					return InvalidArg("invalid_params", "关键帧 rotationDeg 无效")
				}
				rot = degToRadVec3(kf.RotationDeg)
			} else if len(kf.Rotation) > 0 {
				if !isFiniteVec3(kf.Rotation) {
					return InvalidArg("invalid_params", "关键帧 rotation 无效")
				}
				rot = kf.Rotation
			}
			sc := baseScale
			if len(kf.Scale) > 0 {
				if !isFiniteVec3(kf.Scale) {
					return InvalidArg("invalid_params", "关键帧 scale 无效")
				}
				sc = kf.Scale
			}
			easing := strings.TrimSpace(kf.Easing)
			if easing == "" {
				easing = "smooth"
			}
			if !validDirectorEasings[easing] {
				return InvalidArg("invalid_params", "不支持的缓动类型 easing: "+easing)
			}
			kfs = append(kfs, map[string]any{
				"id":        newDirectorID("kf"),
				"time":      kf.Time,
				"easing":    easing,
				"transform": map[string]any{"position": pos, "rotation": rot, "scale": sc},
			})
		}
		obj["keyframes"] = kfs
		if len(kfs) > 0 {
			obj["animationTrackEnabled"] = true
		}
	}
	return nil
}

func newDirectorCameraFromPatch(p directorCameraPatch, defaultDuration float64) (map[string]any, error) {
	id := strings.TrimSpace(p.ID)
	if id == "" {
		id = newDirectorID("cam")
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = "新机位"
	}
	cam := map[string]any{
		"id":            id,
		"name":          name,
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
	if err := applyDirectorCameraPatch(cam, p, defaultDuration); err != nil {
		return nil, err
	}
	return cam, nil
}

func applyDirectorCameraPatch(cam map[string]any, p directorCameraPatch, defaultDuration float64) error {
	if name := strings.TrimSpace(p.Name); name != "" {
		cam["name"] = name
	}
	if p.Visible != nil {
		cam["visible"] = *p.Visible
	}
	if mode := strings.TrimSpace(p.LookAtMode); mode != "" {
		if !validDirectorLookAtModes[mode] {
			return InvalidArg("invalid_params", "不支持的 lookAtMode: "+mode)
		}
		cam["lookAtMode"] = mode
	}
	if p.LookAtObjectID != nil {
		v := strings.TrimSpace(*p.LookAtObjectID)
		if v == "" {
			delete(cam, "lookAtObjectId")
		} else {
			cam["lookAtObjectId"] = v
			if strings.TrimSpace(p.LookAtMode) == "" {
				cam["lookAtMode"] = "object"
			}
		}
	}
	if p.FollowObjectID != nil {
		v := strings.TrimSpace(*p.FollowObjectID)
		if v == "" {
			delete(cam, "followObjectId")
		} else {
			cam["followObjectId"] = v
		}
	}
	tr, _ := cam["transform"].(map[string]any)
	if tr == nil {
		tr = map[string]any{"position": []float64{0, 1.8, 6.5}, "rotation": []float64{0, 0, 0}, "scale": []float64{1, 1, 1}}
	}
	if len(p.Position) > 0 {
		if !isFiniteVec3(p.Position) {
			return InvalidArg("invalid_params", "camera.position 必须是 3 个有限数值")
		}
		tr["position"] = p.Position
	}
	cam["transform"] = tr

	if len(p.Target) > 0 {
		if !isFiniteVec3(p.Target) {
			return InvalidArg("invalid_params", "camera.target 必须是 3 个有限数值")
		}
		cam["target"] = p.Target
	}
	if p.FocalLength != nil {
		fl := *p.FocalLength
		if math.IsNaN(fl) || math.IsInf(fl, 0) || fl < 10 || fl > 300 {
			return InvalidArg("invalid_params", "focalLength 需在 10–300mm 之间")
		}
		cam["focalLength"] = fl
		cam["fov"] = math.Round(directorFocalLengthToFOV(fl)*100) / 100
	} else if p.FOV != nil {
		fov := *p.FOV
		if math.IsNaN(fov) || math.IsInf(fov, 0) || fov < 10 || fov > 140 {
			return InvalidArg("invalid_params", "fov 需在 10–140 度之间")
		}
		cam["fov"] = fov
		cam["focalLength"] = math.Round(directorFOVToFocalLength(fov)*10) / 10
	}
	if p.Aperture != nil {
		ap := *p.Aperture
		if math.IsNaN(ap) || ap < 1 || ap > 22 {
			return InvalidArg("invalid_params", "aperture 需在 1.0–22 之间")
		}
		cam["aperture"] = ap
	}
	if p.FocusDistance != nil {
		fd := *p.FocusDistance
		if math.IsNaN(fd) || fd < 0.1 || fd > 500 {
			return InvalidArg("invalid_params", "focusDistance 需在 0.1–500 之间")
		}
		cam["focusDistance"] = fd
	}

	curPos := normalizeVec3Field(tr["position"], []float64{0, 1.8, 6.5})
	curTarget := normalizeVec3Field(cam["target"], []float64{0, 1.2, 0})
	curFOV := 50.0
	if f, ok := cam["fov"].(float64); ok && f > 0 {
		curFOV = f
	}

	if preset := strings.TrimSpace(p.CameraMovePreset); preset != "" {
		if !validDirectorCameraMoves[preset] {
			return InvalidArg("invalid_params", "不支持的运镜预设 cameraMovePreset: "+preset)
		}
		dist := 2.5
		if p.MoveDistance != nil && !math.IsNaN(*p.MoveDistance) && *p.MoveDistance > 0 {
			dist = *p.MoveDistance
		}
		angleDeg := 45.0
		if p.MoveAngleDeg != nil && !math.IsNaN(*p.MoveAngleDeg) && *p.MoveAngleDeg > 0 {
			angleDeg = *p.MoveAngleDeg
		}
		dur := defaultDuration
		if p.MoveDuration != nil && !math.IsNaN(*p.MoveDuration) && *p.MoveDuration >= 0.5 {
			dur = *p.MoveDuration
		}
		cam["keyframes"] = buildCameraMovePresetKeyframes(preset, curPos, curTarget, curFOV, dist, angleDeg, dur)
	} else if p.Keyframes != nil {
		if len(p.Keyframes) > maxDirectorKeyframesPerTrack {
			return InvalidArg("invalid_params", fmt.Sprintf("单机位最多设置 %d 个关键帧", maxDirectorKeyframesPerTrack))
		}
		kfs := make([]any, 0, len(p.Keyframes))
		for _, kf := range p.Keyframes {
			if math.IsNaN(kf.Time) || math.IsInf(kf.Time, 0) || kf.Time < 0 || kf.Time > 120 {
				return InvalidArg("invalid_params", "机位关键帧 time 需在 0–120 秒之间")
			}
			pos := curPos
			if len(kf.Position) > 0 {
				if !isFiniteVec3(kf.Position) {
					return InvalidArg("invalid_params", "机位关键帧 position 无效")
				}
				pos = kf.Position
			}
			tgt := curTarget
			if len(kf.Target) > 0 {
				if !isFiniteVec3(kf.Target) {
					return InvalidArg("invalid_params", "机位关键帧 target 无效")
				}
				tgt = kf.Target
			}
			fov := curFOV
			if kf.FocalLength != nil && *kf.FocalLength >= 10 && *kf.FocalLength <= 300 {
				fov = math.Round(directorFocalLengthToFOV(*kf.FocalLength)*100) / 100
			} else if kf.FOV != nil && *kf.FOV >= 10 && *kf.FOV <= 140 {
				fov = *kf.FOV
			}
			easing := strings.TrimSpace(kf.Easing)
			if easing == "" {
				easing = "smooth"
			}
			if !validDirectorEasings[easing] {
				return InvalidArg("invalid_params", "不支持的缓动类型 easing: "+easing)
			}
			kfs = append(kfs, map[string]any{
				"id":            newDirectorID("ckf"),
				"time":          kf.Time,
				"easing":        easing,
				"positionKeyed": true,
				"rotationKeyed": true,
				"transform":     map[string]any{"position": pos, "rotation": []float64{0, 0, 0}, "scale": []float64{1, 1, 1}},
				"target":        tgt,
				"fov":           fov,
			})
		}
		cam["keyframes"] = kfs
	}
	return nil
}

func buildCameraMovePresetKeyframes(preset string, startPos, startTarget []float64, fov, dist, angleDeg, duration float64) []any {
	if preset == "static" {
		return []any{}
	}
	mk := func(t float64, pos, tgt []float64) map[string]any {
		return map[string]any{
			"id":            newDirectorID("ckf"),
			"time":          math.Round(t*100) / 100,
			"easing":        "smooth",
			"positionKeyed": true,
			"rotationKeyed": true,
			"transform":     map[string]any{"position": pos, "rotation": []float64{0, 0, 0}, "scale": []float64{1, 1, 1}},
			"target":        tgt,
			"fov":           fov,
		}
	}

	dx := startTarget[0] - startPos[0]
	dy := startTarget[1] - startPos[1]
	dz := startTarget[2] - startPos[2]
	norm := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if norm < 1e-4 {
		dx, dy, dz, norm = 0, 0, -1, 1
	}
	fx, fy, fz := dx/norm, dy/norm, dz/norm
	// Right vector = normalize(forward x up(0,1,0)) = (-fz, 0, fx)
	rx, rz := -fz, fx
	rNorm := math.Sqrt(rx*rx + rz*rz)
	if rNorm < 1e-4 {
		rx, rz, rNorm = 1, 0, 1
	}
	rx, rz = rx/rNorm, rz/rNorm

	switch preset {
	case "push_in":
		step := math.Min(dist, math.Max(0.4, norm-0.8))
		endPos := []float64{startPos[0] + fx*step, startPos[1] + fy*step, startPos[2] + fz*step}
		return []any{mk(0, startPos, startTarget), mk(duration, endPos, startTarget)}
	case "pull_out":
		endPos := []float64{startPos[0] - fx*dist, startPos[1] - fy*dist, startPos[2] - fz*dist}
		return []any{mk(0, startPos, startTarget), mk(duration, endPos, startTarget)}
	case "pan_left", "pan_right":
		sign := -1.0
		if preset == "pan_right" {
			sign = 1.0
		}
		endPos := []float64{startPos[0] + rx*dist*sign, startPos[1], startPos[2] + rz*dist*sign}
		endTgt := []float64{startTarget[0] + rx*dist*sign, startTarget[1], startTarget[2] + rz*dist*sign}
		return []any{mk(0, startPos, startTarget), mk(duration, endPos, endTgt)}
	case "tilt_up", "tilt_down":
		sign := 1.0
		if preset == "tilt_down" {
			sign = -1.0
		}
		endTgt := []float64{startTarget[0], startTarget[1] + dist*0.6*sign, startTarget[2]}
		return []any{mk(0, startPos, startTarget), mk(duration, startPos, endTgt)}
	case "orbit_left", "orbit_right":
		sign := 1.0
		if preset == "orbit_right" {
			sign = -1.0
		}
		rad := (angleDeg * math.Pi / 180.0) * sign
		ox := startPos[0] - startTarget[0]
		oz := startPos[2] - startTarget[2]
		steps := 4
		kfs := make([]any, 0, steps+1)
		for i := 0; i <= steps; i++ {
			frac := float64(i) / float64(steps)
			a := rad * frac
			ca, sa := math.Cos(a), math.Sin(a)
			px := startTarget[0] + ox*ca - oz*sa
			pz := startTarget[2] + ox*sa + oz*ca
			kfs = append(kfs, mk(duration*frac, []float64{px, startPos[1], pz}, startTarget))
		}
		return kfs
	case "handheld":
		kfs := make([]any, 0, 5)
		offsets := [][3]float64{{0, 0, 0}, {0.08, 0.05, -0.04}, {-0.07, -0.04, 0.05}, {0.06, -0.05, -0.03}, {0, 0, 0}}
		for i, o := range offsets {
			frac := float64(i) / float64(len(offsets)-1)
			kfs = append(kfs, mk(duration*frac, []float64{startPos[0] + o[0], startPos[1] + o[1], startPos[2] + o[2]}, startTarget))
		}
		return kfs
	default:
		return []any{}
	}
}

func newDirectorLightFromPatch(p directorLightPatch) (map[string]any, error) {
	lt := strings.TrimSpace(p.Type)
	if lt == "" {
		lt = "directional"
	}
	if !validDirectorLightTypes[lt] {
		return nil, InvalidArg("invalid_params", "不支持的灯光类型: "+lt)
	}
	id := strings.TrimSpace(p.ID)
	if id == "" {
		id = newDirectorID("light")
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = "灯光"
	}
	light := map[string]any{
		"id":         id,
		"name":       name,
		"type":       lt,
		"transform":  map[string]any{"position": []float64{3, 5, 3}, "rotation": []float64{0, 0, 0}, "scale": []float64{1, 1, 1}},
		"color":      "#ffffff",
		"intensity":  1.5,
		"angle":      math.Pi / 4,
		"penumbra":   0.35,
		"castShadow": lt != "ambient",
	}
	if err := applyDirectorLightPatch(light, p); err != nil {
		return nil, err
	}
	return light, nil
}

func applyDirectorLightPatch(light map[string]any, p directorLightPatch) error {
	if name := strings.TrimSpace(p.Name); name != "" {
		light["name"] = name
	}
	if lt := strings.TrimSpace(p.Type); lt != "" {
		if !validDirectorLightTypes[lt] {
			return InvalidArg("invalid_params", "不支持的灯光类型: "+lt)
		}
		light["type"] = lt
	}
	if len(p.Position) > 0 {
		if !isFiniteVec3(p.Position) {
			return InvalidArg("invalid_params", "light.position 必须是 3 个有限数值")
		}
		tr, _ := light["transform"].(map[string]any)
		if tr == nil {
			tr = map[string]any{"rotation": []float64{0, 0, 0}, "scale": []float64{1, 1, 1}}
		}
		tr["position"] = p.Position
		light["transform"] = tr
	}
	if color := strings.TrimSpace(p.Color); color != "" {
		light["color"] = color
	}
	if p.Intensity != nil {
		v := *p.Intensity
		if math.IsNaN(v) || v < 0 || v > 20 {
			return InvalidArg("invalid_params", "light.intensity 需在 0–20 之间")
		}
		light["intensity"] = v
	}
	if p.Angle != nil {
		v := *p.Angle
		if math.IsNaN(v) || v < 0.05 || v > 1.57 {
			return InvalidArg("invalid_params", "light.angle 需在 0.05–1.57 之间")
		}
		light["angle"] = v
	}
	if p.Penumbra != nil {
		v := *p.Penumbra
		if math.IsNaN(v) || v < 0 || v > 1 {
			return InvalidArg("invalid_params", "light.penumbra 需在 0–1 之间")
		}
		light["penumbra"] = v
	}
	if p.CastShadow != nil {
		light["castShadow"] = *p.CastShadow
	}
	return nil
}

func newDirectorShotFromPatch(p directorShotPatch, defaultCamID string, validCamIDs map[string]bool) (map[string]any, error) {
	id := strings.TrimSpace(p.ID)
	if id == "" {
		id = newDirectorID("shot")
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = "新镜头"
	}
	camID := strings.TrimSpace(p.CameraID)
	if camID == "" {
		camID = defaultCamID
	}
	shot := map[string]any{
		"id":         id,
		"name":       name,
		"cameraId":   camID,
		"duration":   5.0,
		"fps":        24,
		"shotSize":   "medium",
		"cameraMove": "static",
		"prompt":     "",
	}
	if err := applyDirectorShotPatch(shot, p, validCamIDs); err != nil {
		return nil, err
	}
	return shot, nil
}

func applyDirectorShotPatch(shot map[string]any, p directorShotPatch, validCamIDs map[string]bool) error {
	if name := strings.TrimSpace(p.Name); name != "" {
		shot["name"] = name
	}
	if camID := strings.TrimSpace(p.CameraID); camID != "" {
		if len(validCamIDs) > 0 && !validCamIDs[camID] {
			return InvalidArg("director_camera_not_found", "镜头指定的 cameraId 不存在: "+camID)
		}
		shot["cameraId"] = camID
	}
	if p.Duration != nil {
		d := *p.Duration
		if math.IsNaN(d) || d < 1 || d > 60 {
			return InvalidArg("invalid_params", "shot.duration 需在 1–60 秒之间")
		}
		shot["duration"] = d
	}
	if p.FPS != nil {
		fps := *p.FPS
		if fps != 24 && fps != 25 && fps != 30 {
			return InvalidArg("invalid_params", "shot.fps 仅支持 24、25 或 30")
		}
		shot["fps"] = fps
	}
	if sz := strings.TrimSpace(p.ShotSize); sz != "" {
		if !validDirectorShotSizes[sz] {
			return InvalidArg("invalid_params", "不支持的景别 shotSize: "+sz)
		}
		shot["shotSize"] = sz
	}
	if mv := strings.TrimSpace(p.CameraMove); mv != "" {
		if !validDirectorCameraMoves[mv] {
			return InvalidArg("invalid_params", "不支持的运镜类型 cameraMove: "+mv)
		}
		shot["cameraMove"] = mv
	}
	if p.Prompt != nil {
		shot["prompt"] = *p.Prompt
	}
	return nil
}

func mapSliceField(m map[string]any, key string) []map[string]any {
	raw, _ := m[key].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if entry, ok := item.(map[string]any); ok {
			out = append(out, entry)
		}
	}
	return out
}

func directorMapSliceToAny(items []map[string]any) []any {
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item
	}
	return out
}

func stringSet(items []string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, s := range items {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			out[trimmed] = true
		}
	}
	return out
}

func filterMapSlice(items []map[string]any, keep func(map[string]any) bool) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if keep(item) {
			out = append(out, item)
		}
	}
	return out
}
