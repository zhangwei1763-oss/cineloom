package assistantturns

import (
	"gorm.io/gorm"

	"infinite-canvas/backend/internal/model"
)

const continuationModelPaused = "paused_model_mismatch"

// PauseContinuationModel fences automatic writes without touching paid tasks,
// transcript, or the immutable request/turn pair.
func (s *Service) PauseContinuationModel(row ContinuationView, frozenModel string) error {
	return s.store.DB().Model(&model.AssistantContinuation{}).
		Where("id = ? AND user_id = ? AND revision = ? AND state IN ?", row.ID, row.UserID, row.Revision, []string{"claimed", "running"}).
		Updates(map[string]any{"state": continuationModelPaused, "paused_model": frozenModel, "revision": gorm.Expr("revision + 1"), "updated_at": s.now()}).Error
}

type ContinuationModelPause struct{ Model string }

func (e *ContinuationModelPause) Error() string { return "continuation_model_paused" }

// PendingContinuations is a bounded workspace scan. The durable receipt remains
// the queue; the cursor only prevents an incomplete old batch starving others.
func (s *Service) PendingContinuations(afterID string, limit int, resumeModel ...string) ([]ContinuationView, error) {
	if limit <= 0 || limit > 64 {
		limit = 16
	}
	var rows []model.AssistantContinuation
	db := s.store.DB().Where("id > ?", afterID)
	states := []string{"waiting", "claimed", "running"}
	if len(resumeModel) > 0 && resumeModel[0] != "" {
		db = db.Where("(state IN ? OR (state = ? AND paused_model = ?))", states, continuationModelPaused, resumeModel[0])
	} else {
		db = db.Where("state IN ?", states)
	}
	err := db.Order("id ASC").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	views := make([]ContinuationView, 0, len(rows))
	for _, row := range rows {
		views = append(views, continuationView(row))
	}
	return views, nil
}
