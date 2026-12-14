package localservices

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"infinite-canvas/backend/internal/assistant"
	"infinite-canvas/backend/internal/modelcatalog"
	"infinite-canvas/backend/internal/operations"
)

func DefaultOriginalVideoModel(s modelcatalog.AssistantConfigSnapshot, lookup modelcatalog.ManagedCredentialLookup) (assistant.Provider, bool) {
	id, _ := modelcatalog.SplitModelKey(s.MediaReviewModel)
	if id != localCodexChannelID {
		return DefaultAntigravityVideoModel(s, lookup)
	}
	p, reason := modelcatalog.ResolveMediaReviewProviderForModality(s, "image", lookup)
	if reason != "" || p.ChannelID != id || strings.TrimRight(p.BaseURL, "/") != codexBridge.baseURL() || !strings.HasPrefix(p.Model, "gpt-") {
		return assistant.Provider{}, false
	}
	return p, true
}

type videoEvent struct {
	Stage  string
	Error  string
	Result *struct {
		ID, Model, Reader, Observations string
		AudioWindows                    [][]float64
		Windows                         [][]float64
	}
}

func codexVideoReview(ctx context.Context, p assistant.Provider, f *os.File, size int64, q string) (operations.MediaReviewObservation, error) {
	var empty operations.MediaReviewObservation
	fail := func(message string) (operations.MediaReviewObservation, error) {
		return empty, operations.PreconditionFailed("codex_video_failed", message+"；未切换模型或自动重试。", nil)
	}
	if strings.TrimRight(p.BaseURL, "/") != codexBridge.baseURL() {
		return fail("Codex 桥地址无效")
	}
	if size > 64<<20 {
		return empty, operations.PreconditionFailed("media_original_too_large", "Codex 原片审查暂支持 64 MiB 以内的 MP4；没有自动缩放或抽帧", nil)
	}
	scope, report := operations.VideoReviewProgress(ctx)
	report("preparing")
	defer report("")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, codexBridge.baseURL()+"/native-video-review", io.LimitReader(f, size))
	if err != nil {
		return empty, err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "video/mp4")
	req.Header.Set("Authorization", "Bearer "+p.APIKey)
	req.Header.Set("X-Cineloom-Review-Question", base64.StdEncoding.EncodeToString([]byte(q)))
	req.Header.Set("X-Cineloom-Review-Model", p.Model)
	req.Header.Set("X-Cineloom-Scope", scope)
	res, err := bridgeClient(240 * time.Second).Do(req)
	if err != nil {
		return fail("本机 Codex 视频桥连接失败或超时")
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return fail("请重新点击「一键接入本机 Codex」升级视频桥")
	}
	if res.StatusCode == 429 {
		return fail("视频通道忙，请稍后重试")
	}
	if res.StatusCode != 200 {
		return fail("Codex 视频桥拒绝了请求")
	}
	return readVideoEvents(json.NewDecoder(io.LimitReader(res.Body, 512<<10)), p.Model, report)
}

func readVideoEvents(d *json.Decoder, model string, report func(string)) (operations.MediaReviewObservation, error) {
	var empty operations.MediaReviewObservation
	for {
		var e videoEvent
		if err := d.Decode(&e); err != nil {
			break
		}
		if e.Error != "" {
			msg := map[string]string{"budget": "本次视频读取已达上限", "timeout": "视频读取或分析超时", "unavailable": "官方视频插件不可用", "upload": "Codex 官方会话未能上传附件或返回引用", "metadata": "官方视频引用无效", "video_view": "视频片段读取失败", "inference": "Codex 审片会话失败，未返回明确原因",
				"auth":            "Codex 访问被拒绝，请检查登录状态和模型权限",
				"network":         "Codex 连接或响应流中断",
				"quota":           "Codex 返回额度限制，请检查账户用量",
				"rate_limit":      "Codex 请求频率受限，请稍后再试",
				"oversize":        "Codex 报告请求或上下文过大",
				"audio_input":     "Codex 报告音频输入异常",
				"invalid_request": "Codex 未接受本次输入参数",
				"server":          "Codex 上游服务异常",
				"incomplete":      "Codex 未返回完整分析或有效音画证据",
				"unexpected_tool": "Codex 调用了审片范围外的工具，已停止",
				"cancelled":       "审片连接已关闭", "invalid_window": "精读区间无效"}[e.Error]
			if msg == "" {
				msg = "官方视频插件未完成音画审查"
			}
			return empty, operations.PreconditionFailed("codex_video_failed", msg+"；未切换模型或自动重试。", nil)
		}
		if r := e.Result; r != nil {
			if r.Reader != "native_video_view" || r.Model != model || r.ID == "" || len(r.Windows)+len(r.AudioWindows) == 0 || len(r.Windows) > 12 || len(r.AudioWindows) > 12 || strings.TrimSpace(r.Observations) == "" || len(r.Observations) > 64000 {
				break
			}
			for _, w := range r.Windows {
				if len(w) != 3 || w[0] < 0 || w[1] <= w[0] || w[2] < 1 || w[2] > 1024 || w[2] != float64(int(w[2])) {
					return empty, operations.PreconditionFailed("codex_video_failed", "视频采样证据无效", nil)
				}
			}
			for _, w := range r.AudioWindows {
				if len(w) != 2 || w[0] < 0 || w[1] <= w[0] {
					return empty, operations.PreconditionFailed("codex_video_failed", "音频证据无效", nil)
				}
			}
			return operations.MediaReviewObservation{AudioWindows: r.AudioWindows, Model: model, RequestID: r.ID, Text: r.Observations, FrameWindows: r.Windows}, nil
		}
		if strings.HasPrefix(e.Stage, "view:") && len(e.Stage) <= 7 {
			report(e.Stage)
			continue
		}
		switch e.Stage {
		case "preparing", "metadata", "overview", "analysis", "detail", "summary":
			report(e.Stage)
		}
	}
	return empty, operations.PreconditionFailed("codex_video_failed", "视频审查中断或缺少音画证据，未切换模型。", nil)
}
