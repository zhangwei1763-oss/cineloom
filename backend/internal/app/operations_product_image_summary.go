package app

import (
	"context"
	"strings"

	"infinite-canvas/backend/internal/modelcatalog"
	"infinite-canvas/backend/internal/operations"
)

func (s *operationSession) PrepareProductImageSummary() (func(context.Context, operations.MediaPart) (operations.MediaReviewObservation, error), error) {
	snapshot, err := s.service.assistantConfig()
	if err != nil {
		return nil, err
	}
	channel, model := modelcatalog.SplitModelKey(snapshot.MediaReviewModel)
	if channel != "local-antigravity" || !strings.HasPrefix(model, "gemini-") {
		return nil, operations.Unsupported("media_product_summary_unavailable", "商品图单次解读需把「默认多模态模型」选为本机 Antigravity Gemini；不会改用其他渠道")
	}
	provider, reason := modelcatalog.ResolveMediaReviewProviderForModality(snapshot, "image", s.service.assistantManagedCredentialLookup())
	if reason != "" || !isLocalAntigravityReview(provider.BaseURL) || !strings.HasPrefix(provider.Model, "gemini-") {
		return nil, operations.Unsupported("media_product_summary_unavailable", "已选本机 Gemini 的图片能力或本机桥配置不可用")
	}
	const question = "将可见商品特征写成不超过 280 个汉字的中立拍摄参考，只报告实际看到的主体、包装形状、颜色、材质、可辨文字/Logo、可见结构与使用动作；图上无法确认的规格、功效、价格、优惠、用法或文字不要猜。各项简短，用中文。不要编脚本或执行工具。"
	return func(ctx context.Context, part operations.MediaPart) (operations.MediaReviewObservation, error) {
		return reviewMediaWithProvider(ctx, provider, part, question)
	}, nil
}

var _ operations.ProductImageSummarizer = (*operationSession)(nil)
