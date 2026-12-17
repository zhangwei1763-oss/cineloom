package bootstrap

import (
	"context"
	"errors"
	"infinite-canvas/backend/internal/model"
	"time"
)

func (r *Runtime) CheckCacheIdle() error {
	if r == nil || r.db == nil || r.service == nil || r.service.IsDraining() {
		return errors.New("工作区忙，请稍后再试")
	}
	var count int64
	err := r.db.Model(&model.Task{}).
		Where("status IN ? OR stage IN ?",
			[]model.TaskStatus{model.TaskStatusQueued, model.TaskStatusRunning},
			[]string{
				model.TaskStageFetchingResult,
				"fetching_result",
				model.TaskStageDeliveryPaused,
				model.TaskStageDeliveryTimedOut,
				"submission_unknown",
				"已暂停，等待手动继续",
			},
		).
		Count(&count).Error
	if err != nil || count > 0 {
		return errors.New("存在未结束的任务或无法确认任务状态，暂不清理")
	}
	return nil
}

func (r *Runtime) CheckUpdateIdle() error {
	if err := r.CheckCacheIdle(); err != nil {
		return errors.New("工作区忙、存在未结束任务或无法确认任务状态，暂不安装更新")
	}
	if h := r.assistantHost; h != nil && h.State().Running {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		health := h.Probe(ctx)
		if !health.OK || health.Busy {
			return errors.New("助手正在运行任务或状态未知，请稍后再更新")
		}
	}
	return nil
}
