package app

import (
	"context"
	"io"
	"os"

	"infinite-canvas/backend/internal/localservices"

	"infinite-canvas/backend/internal/operations"
)

func (s *operationSession) OpenMediaResource(ctx context.Context, userID, resourceID string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, err := s.OwnedReadyResource(userID, resourceID); err != nil {
		return nil, err
	}
	_, reader, err := s.service.OpenResource(userID, resourceID)
	if err != nil {
		return nil, operations.PreconditionFailed("media_read_failed", "素材暂时无法读取", nil)
	}
	return reader, err
}

var _ operations.MediaSourceOpener = (*operationSession)(nil)

func (s *Service) originalVideoReviewProvider() (AssistantProvider, bool) {
	snapshot, err := s.assistantConfig()
	if err != nil {
		return AssistantProvider{}, false
	}
	return localservices.DefaultOriginalVideoModel(snapshot, s.assistantManagedCredentialLookup())
}

func (s *Service) OriginalVideoReviewEnabled() bool {
	_, ok := s.originalVideoReviewProvider()
	return ok
}

func (s *operationSession) PrepareOriginalVideoReview() (func(context.Context, *os.File, int64, string) (operations.MediaReviewObservation, error), error) {
	provider, ok := s.service.originalVideoReviewProvider()
	if !ok {
		return nil, operations.Unsupported("media_original_not_configured", "请在模型设置的「默认多模态模型」选择本机 Codex 视觉模型或 Antigravity Gemini；仅在 Agent 中选中模型不够。")
	}
	return localservices.OriginalVideoReviewFunc(provider), nil
}
