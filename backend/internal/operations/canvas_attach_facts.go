package operations

import "encoding/json"

func registerAttachFacts(r *Registry) {
	r.Register(Op{ID: "canvas.video.attach_facts", Category: "media", Scope: ScopeCanvas, ReplaySafe: true,
		Summary: "将外部 Codex 官方视频理解结果绑定到原视频，供画布反推面板复用。先从 canvas.digest 取得 revision 和 resourceId。未听音轨时 audioReviewed 必须为 false。",
		Params:  json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"canvasId":{"type":"string"},"nodeId":{"type":"string"},"resourceId":{"type":"string"},"expectedRevision":{"type":"integer","minimum":0},"audioReviewed":{"type":"boolean"},"factIR":{"type":"object","description":"shots:[{index,startSec,endSec,action}]，可附 styleDNA"}},"required":["canvasId","nodeId","resourceId","expectedRevision","audioReviewed","factIR"]}`),
		Handler: opAttachFacts})
}

func opAttachFacts(ctx *Context, raw json.RawMessage) (any, error) {
	var a struct {
		CanvasID         string      `json:"canvasId"`
		NodeID           string      `json:"nodeId"`
		ResourceID       string      `json:"resourceId"`
		ExpectedRevision *int64      `json:"expectedRevision"`
		AudioReviewed    *bool       `json:"audioReviewed"`
		Facts            MediaFactIR `json:"factIR"`
	}
	if len(raw) > 256*1024 {
		return nil, InvalidArg("invalid_fact_ir", "分析结果超过 256 KiB")
	}
	if err := decodeParams(raw, &a); err != nil {
		return nil, err
	}
	if a.CanvasID == "" || a.NodeID == "" || a.ResourceID == "" || a.ExpectedRevision == nil || *a.ExpectedRevision < 0 || a.AudioReviewed == nil || len(a.Facts.Shots) == 0 {
		return nil, InvalidArg("invalid_fact_ir", "缺少来源、版本、音轨状态或镜头")
	}
	doc, node, id, err := resolveOwnedVideoNodeAtRevision(ctx, a.CanvasID, a.NodeID, *a.ExpectedRevision)
	if err != nil {
		return nil, err
	}
	m, _ := node["metadata"].(map[string]any)
	if id != a.ResourceID || m["storageKey"] != "resource:"+id {
		return nil, InvalidArg("source_changed", "原视频已变化，不能写入旧结果")
	}
	duration, _ := m["durationMs"].(float64)
	last := 0.0
	for _, shot := range a.Facts.Shots {
		if shot.StartSec < last || shot.EndSec <= shot.StartSec || (duration > 0 && shot.EndSec*1000 > duration+100) {
			return nil, InvalidArg("invalid_fact_ir", "镜头时间必须递增且在视频范围内")
		}
		last = shot.EndSec
	}
	if err := verifyTurnOpenBeforeDeriveCommit(ctx, a.CanvasID); err != nil {
		return nil, err
	}
	m["nativeReview"] = map[string]any{"resourceId": id, "audioReviewed": *a.AudioReviewed, "factIR": a.Facts}
	data, err := json.Marshal(doc)
	if err != nil {
		return nil, AsError(err)
	}
	summary, _, err := ctx.Domain.CommitUserCanvasDocument(ctx.UserID, a.CanvasID, *a.ExpectedRevision, data)
	if err != nil {
		return nil, mapDomainError(err)
	}
	return map[string]any{"canvasId": a.CanvasID, "nodeId": a.NodeID, "revision": summary.Revision, "shotCount": len(a.Facts.Shots), "audioReviewed": *a.AudioReviewed}, nil
}
