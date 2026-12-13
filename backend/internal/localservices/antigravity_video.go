package localservices

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"infinite-canvas/backend/internal/assistant"
	"infinite-canvas/backend/internal/modelcatalog"
	"infinite-canvas/backend/internal/operations"
)

const antigravityChannelID = "local-antigravity"

func DefaultAntigravityVideoModel(snapshot modelcatalog.AssistantConfigSnapshot, lookup modelcatalog.ManagedCredentialLookup) (assistant.Provider, bool) {
	channelID, _ := modelcatalog.SplitModelKey(snapshot.MediaReviewModel)
	if channelID != antigravityChannelID {
		return assistant.Provider{}, false
	}
	model, reason := modelcatalog.ResolveMediaReviewProviderForModality(snapshot, "image", lookup)
	if reason != "" || model.ChannelID != antigravityChannelID ||
		strings.TrimRight(model.BaseURL, "/") != antigravityBridge.baseURL() ||
		!antigravityModelID.MatchString(model.Model) || !strings.HasPrefix(model.Model, "gemini-") {
		return assistant.Provider{}, false
	}
	return model, true
}

type antigravityVideoResult struct {
	ID     string `json:"id"`
	Model  string `json:"model"`
	Text   string `json:"observations"`
	Reader string `json:"reader"`
}

type antigravityVideoError string

func (e antigravityVideoError) Error() string { return string(e) }

// requestAntigravityVideo is a fixed, loopback-only analysis operation, not a
// general model proxy. It forwards the owned MP4 unchanged and follows no redirects.
func requestAntigravityVideo(ctx context.Context, model assistant.Provider, original io.Reader, size int64, question string) (antigravityVideoResult, error) {
	var result antigravityVideoResult
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, antigravityBridge.baseURL()+"/original-video-review", original)
	if err != nil {
		return result, err
	}
	request.ContentLength = size
	request.Header.Set("Authorization", "Bearer "+model.APIKey)
	request.Header.Set("Content-Type", "video/mp4")
	request.Header.Set("X-Cineloom-Review-Model", model.Model)
	request.Header.Set("X-Cineloom-Review-Question", base64.StdEncoding.EncodeToString([]byte(question)))
	response, err := bridgeClient(86 * time.Second).Do(request)
	if err != nil {
		return result, err
	}
	defer response.Body.Close()
	body := json.NewDecoder(io.LimitReader(response.Body, 100<<10))
	if response.StatusCode != http.StatusOK {
		var failure struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if response.StatusCode == http.StatusNotFound {
			return result, antigravityVideoError("antigravity_bridge_outdated")
		}
		if body.Decode(&failure) == nil && failure.Error.Code != "" {
			return result, antigravityVideoError(failure.Error.Code)
		}
		return result, errors.New("original video bridge rejected request")
	}
	if err := body.Decode(&result); err != nil || result.ID == "" || result.Model != model.Model ||
		result.Reader != "read_file" || strings.TrimSpace(result.Text) == "" || len(result.Text) > 64000 {
		return antigravityVideoResult{}, antigravityVideoError("acp_incomplete")
	}
	return result, nil
}

func OriginalVideoReviewFunc(provider assistant.Provider) func(context.Context, *os.File, int64, string) (operations.MediaReviewObservation, error) {
	return func(ctx context.Context, file *os.File, size int64, question string) (operations.MediaReviewObservation, error) {
		if provider.ChannelID == localCodexChannelID {
			return codexVideoReview(ctx, provider, file, size, question)
		}
		result, err := requestAntigravityVideo(ctx, provider, file, size, question)
		if err == nil {
			return operations.MediaReviewObservation{Model: result.Model, RequestID: result.ID, Text: result.Text}, nil
		}
		var failure antigravityVideoError
		if errors.As(err, &failure) {
			switch failure {
			case "antigravity_quota":
				return operations.MediaReviewObservation{}, operations.PreconditionFailed("media_review_quota", "本机 Antigravity 的 Gemini 额度不足；未改用其他模型或额外积分。", nil)
			case "antigravity_bridge_outdated":
				return operations.MediaReviewObservation{}, operations.PreconditionFailed("media_original_bridge_outdated", "请在模型设置重新点击「一键接入 Antigravity」以更新本机桥。", nil)
			case "acp_incomplete", "acp_read_not_observed":
				return operations.MediaReviewObservation{}, operations.PreconditionFailed("media_original_incomplete", "Antigravity 未确认完成原片读取，不能据此判断视频画面或音轨。", nil)
			case "antigravity_login":
				return operations.MediaReviewObservation{}, operations.PreconditionFailed("media_original_login", "请先在本机 Antigravity 登录，再重试原片审查。", nil)
			case "bridge_busy", "acp_timeout":
				return operations.MediaReviewObservation{}, operations.PreconditionFailed("media_original_busy", "本机 Antigravity 正在处理或读取超时；未自动重试。", nil)
			}
		}
		return operations.MediaReviewObservation{}, operations.PreconditionFailed("media_original_failed", "本机 Antigravity 原片检查未成功；未改用其他模型、抽帧或转写。", nil)
	}
}
