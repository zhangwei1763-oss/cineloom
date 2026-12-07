package app

import (
	"context"
	"io"

	localasset "infinite-canvas/backend/internal/asset"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/operations"
)

func (s *operationSession) OpenContactSheetSource(ctx context.Context, userID, resourceID string) (io.ReadCloser, error) {
	source, err := (projectArchiveSources{s: s, userID: userID}).OpenArchiveMedia(ctx, resourceID)
	return source.Body, err
}

func (s *operationSession) SaveContactSheet(ctx context.Context, userID, operationID string, data []byte, width, height int) (*model.Resource, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	policy, err := s.service.runtimePolicyWithRepo(s.repo)
	if err != nil {
		return nil, err
	}
	return localasset.StoreImageDeliverable(s.repo, s.service.dataDir, userID, "contact-sheet:"+operationID,
		"contact-sheet.png", "image/png", data, width, height, int64(policy.Resource.GeneratedFileMB),
		int64(policy.Resource.StoredFileGB), int64(policy.Resource.DailyUploadMB))
}

var _ operations.ContactSheetResources = (*operationSession)(nil)
