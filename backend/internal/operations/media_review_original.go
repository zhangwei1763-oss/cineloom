package operations

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"time"

	"infinite-canvas/backend/internal/model"
)

// OriginalVideoReviewer resolves the configured review provider before opening
// any media. Only the returned, local review adapter receives a snapshot path.
type OriginalVideoReviewer interface {
	PrepareOriginalVideoReview() (func(context.Context, *os.File, int64, string) (MediaReviewObservation, error), error)
}

const maxOriginalReviewBytes int64 = 64 << 20

type originalVideoReviewArgs struct {
	CanvasID        string `json:"canvasId"`
	NodeID          string `json:"nodeId,omitempty"`
	AssetID         string `json:"assetId,omitempty"`
	ResourceID      string `json:"resourceId,omitempty"`
	ExpectedVersion string `json:"expectedVersion,omitempty"`
	Question        string `json:"question"`
}

func registerOriginalVideoReview(r *Registry) {
	r.Register(Op{ID: "media.review_original", AssistantCanvas: true, AssistantOnly: true, ReadOnly: true, ReplayUnsafe: true, Scope: ScopeCanvas,
		Summary: "按默认多模态模型审查所选 MP4：本机 Codex 在同一官方会话按需读取画面和声音，Gemini 读取带音轨原片",
		Params:  json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"canvasId":{"type":"string"},"nodeId":{"type":"string","description":"本轮选中的视频节点"},"assetId":{"type":"string","description":"本轮显式引用的视频资产"},"resourceId":{"type":"string","description":"仅在节点/素材含多个资源时指定与其绑定的视频资源"},"expectedVersion":{"type":"string"},"question":{"type":"string","description":"用户希望从原视频查证的问题"}},"required":["canvasId","question"]}`),
		Handler: runOriginalVideoReview})
}

func selectedTurnMedia(ctx *Context, canvasID, nodeID, assetID string) bool {
	if ctx.Caller.Kind != CallerAssistant {
		return true // Registry already gates the public operation to the assistant.
	}
	if ctx.DB() == nil || ctx.TurnID == "" {
		return false
	}
	var row model.AssistantTurn
	if err := ctx.DB().Select("selected_node_ids", "referenced_asset_ids").
		Where("turn_id = ? AND user_id = ? AND canvas_id = ?", ctx.TurnID, ctx.UserID, canvasID).Take(&row).Error; err != nil {
		return false
	}
	raw, id := row.SelectedNodeIDs, nodeID
	if assetID != "" {
		raw, id = row.ReferencedAssetIDs, assetID
	}
	var ids []string
	return id != "" && json.Unmarshal([]byte(raw), &ids) == nil && slices.Contains(ids, id)
}

func runOriginalVideoReview(ctx *Context, raw json.RawMessage) (any, error) {
	var args originalVideoReviewArgs
	if err := decodeParams(raw, &args); err != nil {
		return nil, err
	}
	args.Question = strings.TrimSpace(args.Question)
	if args.Question == "" || len([]rune(args.Question)) > 4000 || (args.NodeID == "") == (args.AssetID == "") {
		return nil, InvalidArg("invalid_media_review", "请选择一个视频节点或引用视频素材，并提供审查问题")
	}
	if !selectedTurnMedia(ctx, args.CanvasID, args.NodeID, args.AssetID) {
		return nil, PermissionDenied("media_original_not_selected", "仅能发送本轮选中的视频节点或明确引用的视频素材")
	}
	reviewer, ok := ctx.Domain.(OriginalVideoReviewer)
	if !ok {
		return nil, Unsupported("media_original_not_configured", "请把默认多模态模型设为本机 Codex 视觉模型或 Antigravity Gemini")
	}
	review, err := reviewer.PrepareOriginalVideoReview()
	if err != nil {
		return nil, err
	}
	target := mediaArgs{CanvasID: args.CanvasID, NodeID: args.NodeID, AssetID: args.AssetID, ResourceID: args.ResourceID, ExpectedVersion: args.ExpectedVersion}
	return withMediaBudget(ctx, target, false, 250*time.Second, func(callCtx context.Context, media preparedMedia) (any, error) {
		if media.image || !media.facts.HasVideo || media.facts.DurationMs <= 0 {
			return nil, Unsupported("media_original_requires_mp4", "原片审查需要带视频轨的 MP4")
		}
		input, err := os.Open(media.input)
		if err != nil {
			return nil, PreconditionFailed("media_read_failed", "原视频暂时无法读取", nil)
		}
		defer input.Close()
		info, err := input.Stat()
		if err != nil {
			return nil, PreconditionFailed("media_read_failed", "原视频暂时无法读取", nil)
		}
		if info.Size() > maxOriginalReviewBytes {
			return nil, PreconditionFailed("media_original_too_large", "原片审查暂支持 64 MiB 以内的 MP4；没有自动缩放或抽帧", nil)
		}
		var header [12]byte
		if n, _ := input.ReadAt(header[:], 0); n != len(header) || string(header[4:8]) != "ftyp" || string(header[8:12]) == "qt  " {
			return nil, Unsupported("media_original_requires_mp4", "原片审查仅接收 MP4；没有改动原素材")
		}
		observation, err := review(scopedReview(callCtx, ctx.UserID, args.CanvasID), input, info.Size(), args.Question)
		if err != nil {
			return nil, err
		}
		source := media.source
		source.EndMs, source.TimestampKind = media.facts.DurationMs, "source_time"
		result := map[string]any{
			"source": source, "durationMs": media.facts.DurationMs, "hasAudio": media.facts.HasAudio,
			"mediaSHA256": source.Version, "review": observation, "evidenceKind": "original_mp4_read_file",
			"note": "本机 Antigravity 使用内置文件工具读取了原始 MP4；未抽帧、转码或另做转写。审片发现以模型实际报告为准，未检查的画面或声音不可补写。",
		}
		if len(observation.FrameWindows)+len(observation.AudioWindows) > 0 {
			result["evidenceKind"] = "codex_native_video_view"
			result["note"] = "官方 Video Understanding 按需采样。frameWindows 为请求区间和实际帧数，audioWindows 为返回音频的请求区间，不代表连续覆盖。无 audioWindows 不得声称听到声音；无 frameWindows 不得描述画面。"
		}
		return result, nil
	})
}
