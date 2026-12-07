package operations

import (
	"context"
	"encoding/json"
	"strings"
)

// ProductImageSummarizer is restricted to the user-configured local Gemini
// path. It returns text only, so the same image never enters the chat history.
type ProductImageSummarizer interface {
	PrepareProductImageSummary() (func(context.Context, MediaPart) (MediaReviewObservation, error), error)
}

func registerProductImageSummary(r *Registry) {
	r.Register(Op{ID: "media.product_summary", AssistantCanvas: true, AssistantOnly: true, ReadOnly: true, ReplayUnsafe: true, Scope: ScopeCanvas,
		Summary: "一次读取本轮选中的商品图并只返回文字摘要（本机 Antigravity Gemini；不把图片放进后续对话）",
		Params:  json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"canvasId":{"type":"string"},"nodeId":{"type":"string","description":"本轮选中的图片节点"},"assetId":{"type":"string","description":"本轮明确引用的图片资产"},"resourceId":{"type":"string"},"expectedVersion":{"type":"string","description":"可选；同一商品图快照的版本号"}},"required":["canvasId"]}`),
		Handler: runProductImageSummary})
}

func runProductImageSummary(ctx *Context, raw json.RawMessage) (any, error) {
	var args mediaArgs
	if err := decodeParams(raw, &args); err != nil {
		return nil, err
	}
	if args.CanvasID == "" || (args.NodeID == "") == (args.AssetID == "") {
		return nil, InvalidArg("invalid_media_target", "请选择一个商品图片节点或明确引用一项图片素材")
	}
	if !selectedTurnMedia(ctx, args.CanvasID, args.NodeID, args.AssetID) {
		return nil, PermissionDenied("media_product_not_selected", "只读本轮选中的商品图片或明确引用的图片素材")
	}
	reviewer, ok := ctx.Domain.(ProductImageSummarizer)
	if !ok {
		return nil, Unsupported("media_product_summary_unavailable", "本工作区未配置本机 Antigravity Gemini 商品图分析")
	}
	summarize, err := reviewer.PrepareProductImageSummary()
	if err != nil {
		return nil, err
	}
	return withPreparedMedia(ctx, args, false, func(callCtx context.Context, p preparedMedia) (any, error) {
		if !p.image {
			return nil, InvalidArg("media_product_requires_image", "商品图解读只接受图片")
		}
		result, err := p.read(callCtx, "media.overview", mediaArgs{})
		if err != nil {
			return nil, err
		}
		if len(result.Content) != 1 || result.Content[0].Type != "image" || !strings.HasPrefix(result.Content[0].MimeType, "image/") {
			return nil, InvalidArg("media_product_requires_image", "未读取到有效商品图片")
		}
		review, err := summarize(callCtx, result.Content[0])
		if err != nil {
			return nil, err
		}
		return map[string]any{"source": result.Source, "summary": review.Text, "model": review.Model, "requestId": review.RequestID,
			"evidenceKind": "product_image_text_summary", "note": "仅返回文字，下游编剧不要重新读取商品图；正式生图仍绑定原图。"}, nil
	})
}
