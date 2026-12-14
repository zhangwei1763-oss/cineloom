package localservices

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"infinite-canvas/backend/internal/assistant"
	"infinite-canvas/backend/internal/mediatools"
	"infinite-canvas/backend/internal/modelcatalog"
	"infinite-canvas/backend/internal/operations"
)

const (
	antigravityChannelID          = "local-antigravity"
	antigravityReadFileLimitBytes = int64(18 << 20)
	antigravityTargetReviewBytes  = int64(15 << 20)
	antigravityReviewHTTPTimeout  = 240 * time.Second
	antigravityProxyTranscodeMax  = 90 * time.Second
)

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
	response, err := bridgeClient(antigravityReviewHTTPTimeout).Do(request)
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
		reviewFile, reviewSize, cleanup, err := prepareAntigravityVideoForReview(ctx, file, size)
		if err != nil {
			return operations.MediaReviewObservation{}, operations.PreconditionFailed("media_original_proxy_failed", err.Error(), nil)
		}
		defer cleanup()
		result, err := requestAntigravityVideo(ctx, provider, reviewFile, reviewSize, question)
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

type antigravityProxyParams struct {
	videoKbps   int
	maxRateKbps int
	bufSizeKbps int
	audioKbps   int
	scaleFilter string
}

func computeAntigravityProxyParams(durationSec float64, targetBytes int64) antigravityProxyParams {
	if math.IsNaN(durationSec) || math.IsInf(durationSec, 0) || durationSec <= 0 {
		durationSec = 60
	}
	if durationSec < 1 {
		durationSec = 1
	}
	totalKbps := int((float64(targetBytes) * 8.0 / durationSec) / 1000.0)
	audioKbps := 96
	if totalKbps < 360 {
		audioKbps = 64
	}
	if totalKbps < 180 {
		audioKbps = 48
	}
	videoKbps := totalKbps - audioKbps
	if videoKbps > 4500 {
		videoKbps = 4500
	}
	if videoKbps < 120 {
		videoKbps = 120
	}
	scaleFilter := "scale='min(1920,iw)':'min(1080,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2"
	if videoKbps < 900 {
		scaleFilter = "scale='min(1280,iw)':'min(720,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2"
	}
	if videoKbps < 350 {
		scaleFilter = "scale='min(854,iw)':'min(480,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2"
	}
	maxRateKbps := int(math.Round(float64(videoKbps) * 1.15))
	if maxRateKbps <= videoKbps {
		maxRateKbps = videoKbps + 32
	}
	bufSizeKbps := maxRateKbps * 2
	return antigravityProxyParams{
		videoKbps:   videoKbps,
		maxRateKbps: maxRateKbps,
		bufSizeKbps: bufSizeKbps,
		audioKbps:   audioKbps,
		scaleFilter: scaleFilter,
	}
}

func probeVideoDurationSeconds(ctx context.Context, path string) float64 {
	ffprobeBin, err := mediatools.ResolveFFprobe()
	if err != nil {
		return 0
	}
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(
		probeCtx,
		ffprobeBin,
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path,
	).Output()
	if err != nil {
		return 0
	}
	d, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || math.IsNaN(d) || math.IsInf(d, 0) || d <= 0 {
		return 0
	}
	return d
}

func prepareAntigravityVideoForReview(ctx context.Context, file *os.File, size int64) (*os.File, int64, func(), error) {
	return prepareAntigravityVideoWithLimit(ctx, file, size, antigravityReadFileLimitBytes, antigravityTargetReviewBytes)
}

// prepareAntigravityVideoWithLimit passes small MP4s unchanged and transcodes
// larger MP4s into a temporary H.264/AAC analysis proxy under limitBytes so
// Antigravity's read_file tool can ingest full pictures and original audio
// without modifying the user's canvas asset.
func prepareAntigravityVideoWithLimit(ctx context.Context, file *os.File, size, limitBytes, targetBytes int64) (*os.File, int64, func(), error) {
	noop := func() {}
	if size <= limitBytes {
		return file, size, noop, nil
	}
	ffmpegBin, err := mediatools.ResolveFFmpeg()
	if err != nil {
		return nil, 0, noop, errors.New("原视频超过 18 MiB 且未找到本机 ffmpeg，无法生成轻量分析副本")
	}
	srcPath := strings.TrimSpace(file.Name())
	if srcPath == "" {
		return nil, 0, noop, errors.New("无法定位原视频临时路径以生成轻量分析副本")
	}
	durationSec := probeVideoDurationSeconds(ctx, srcPath)
	tmpFile, err := os.CreateTemp("", "cineloom-agy-proxy-*.mp4")
	if err != nil {
		return nil, 0, noop, errors.New("无法创建原片分析副本临时文件")
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	cleanupPath := func() { _ = os.Remove(tmpPath) }

	params := computeAntigravityProxyParams(durationSec, targetBytes)
	outSize, err := transcodeAntigravityProxy(ctx, ffmpegBin, srcPath, tmpPath, params)
	if err != nil {
		cleanupPath()
		return nil, 0, noop, fmt.Errorf("原视频超过 18 MiB，生成轻量分析副本失败：%v", err)
	}
	if outSize > limitBytes {
		// Retry once with a tighter bitrate target if VBR overshoot exceeded the limit.
		tighterTarget := targetBytes * 65 / 100
		if tighterTarget < 128<<10 {
			tighterTarget = 128 << 10
		}
		retryParams := computeAntigravityProxyParams(durationSec, tighterTarget)
		retryParams.scaleFilter = "scale='min(1280,iw)':'min(720,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2"
		if retryParams.audioKbps > 64 {
			retryParams.audioKbps = 64
		}
		outSize, err = transcodeAntigravityProxy(ctx, ffmpegBin, srcPath, tmpPath, retryParams)
		if err != nil || outSize > limitBytes {
			cleanupPath()
			return nil, 0, noop, errors.New("原视频体积过大，压缩后的分析副本仍超过 Antigravity 单文件读取上限（18 MiB）")
		}
	}
	proxyFile, err := os.Open(tmpPath)
	if err != nil {
		cleanupPath()
		return nil, 0, noop, errors.New("无法读取生成的原片分析副本")
	}
	return proxyFile, outSize, func() {
		_ = proxyFile.Close()
		_ = os.Remove(tmpPath)
	}, nil
}

func transcodeAntigravityProxy(ctx context.Context, ffmpegBin, srcPath, dstPath string, p antigravityProxyParams) (int64, error) {
	runCtx, cancel := context.WithTimeout(ctx, antigravityProxyTranscodeMax)
	defer cancel()
	args := []string{
		"-y",
		"-v", "error",
		"-i", srcPath,
		"-map", "0:v:0",
		"-map", "0:a:0?",
		"-vf", p.scaleFilter,
		"-c:v", "libx264",
		"-preset", "veryfast",
		"-b:v", fmt.Sprintf("%dk", p.videoKbps),
		"-maxrate", fmt.Sprintf("%dk", p.maxRateKbps),
		"-bufsize", fmt.Sprintf("%dk", p.bufSizeKbps),
		"-pix_fmt", "yuv420p",
		"-c:a", "aac",
		"-b:a", fmt.Sprintf("%dk", p.audioKbps),
		"-movflags", "+faststart",
		dstPath,
	}
	cmd := exec.CommandContext(runCtx, ffmpegBin, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(output))
		if msg == "" {
			msg = err.Error()
		}
		return 0, errors.New(msg)
	}
	info, err := os.Stat(dstPath)
	if err != nil || info.Size() <= 12 {
		return 0, errors.New("转码输出文件无效")
	}
	return info.Size(), nil
}
