package asset

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/mediatools"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/transcription"
)

const videoTranscribeTimeout = 3 * time.Minute

type TranscribeResourceRequest struct {
	Language string `json:"language,omitempty"`
}

type TranscribeResourceResult struct {
	Text       string                  `json:"text"`
	Language   string                  `json:"language,omitempty"`
	Segments   []transcription.Segment `json:"segments"`
	SRT        string                  `json:"srt,omitempty"`
	DurationMs int64                   `json:"durationMs,omitempty"`
}

func (s *Service) openLocalTranscribableSource(userID, resourceID string) (*model.Resource, string, func(), error) {
	if s == nil || s.repo == nil {
		return nil, "", nil, ResourceMissing()
	}
	resource, err := s.ownedResource(userID, resourceID)
	if err != nil {
		return nil, "", nil, err
	}
	if resource.Status != model.ResourceStatusReady {
		return nil, "", nil, ResourceNotReady()
	}
	kind := NormalizeKind(resource.Kind, resource.MimeType)
	if kind != "video" && kind != "audio" {
		return nil, "", nil, kernel.BadAuthRequest("仅支持从视频或音频素材提取台词")
	}
	if strings.TrimSpace(resource.Provider) != "local" || s.blobs == nil {
		return nil, "", nil, kernel.NewAppError(kernel.CodeUnavailable, "资源不在本地存储中")
	}
	file, err := s.blobs.Open(resource.ObjectKey)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, "", nil, ResourceFileMissing()
		}
		return nil, "", nil, err
	}
	return resource, file.Name(), func() { _ = file.Close() }, nil
}

// TranscribeMediaResource extracts spoken dialogue from an owned local video/audio
// resource using CineLoom's local free Whisper service.
func (s *Service) TranscribeMediaResource(
	ctx context.Context,
	userID string,
	resourceID string,
	req TranscribeResourceRequest,
) (*TranscribeResourceResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lang := strings.TrimSpace(req.Language)
	if len([]rune(lang)) > 32 {
		return nil, kernel.BadAuthRequest("语言参数长度超出限制")
	}

	_, srcFile, cleanupSrc, err := s.openLocalTranscribableSource(userID, resourceID)
	if err != nil {
		return nil, err
	}
	defer cleanupSrc()

	baseURL, apiKey := transcription.ResolveLocalWhisper()
	if baseURL == "" {
		return nil, kernel.NewAppError(
			kernel.CodeUnavailable,
			"本机 Whisper 语音转写服务未就绪，请先在「设置 → 本地服务」确认 IndexTTS2 服务已启动",
		)
	}

	runCtx, cancel := context.WithTimeout(ctx, videoTranscribeTimeout)
	defer cancel()

	facts, probeErr := mediatools.ProbeLocal(runCtx, srcFile)
	if probeErr != nil {
		return nil, mapVideoDeriveError(ctx, runCtx, probeErr)
	}
	if !facts.HasAudio {
		return nil, kernel.BadAuthRequest("原素材没有音轨，无法提取台词")
	}

	workDir, err := s.makeDeriveTempDir()
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(workDir)

	wavPath := filepath.Join(workDir, "dialogue-16k.wav")
	if wavErr := transcription.ExtractWAVFromFile(runCtx, srcFile, wavPath); wavErr != nil {
		if ctx.Err() != nil || runCtx.Err() != nil {
			return nil, mapVideoDeriveError(ctx, runCtx, wavErr)
		}
		return nil, kernel.WrapAppError(500, "提取视频音轨失败，请确认 ffmpeg 可用", wavErr)
	}

	transcript, trErr := transcription.NewLocalClient(baseURL, apiKey).Transcribe(runCtx, wavPath, lang)
	if trErr != nil {
		if ctx.Err() != nil || runCtx.Err() != nil {
			return nil, mapVideoDeriveError(ctx, runCtx, trErr)
		}
		return nil, kernel.NewAppError(kernel.CodeUnavailable, fmt.Sprintf("本机 Whisper 提取台词失败：%s", strings.TrimSpace(trErr.Error())))
	}

	lines := make([]string, 0, len(transcript.Segments))
	segments := make([]transcription.Segment, 0, len(transcript.Segments))
	for _, seg := range transcript.Segments {
		text := strings.TrimSpace(seg.Text)
		if text == "" {
			continue
		}
		seg.Text = text
		segments = append(segments, seg)
		lines = append(lines, text)
	}

	return &TranscribeResourceResult{
		Text:       strings.Join(lines, "\n"),
		Language:   transcript.Language,
		Segments:   segments,
		SRT:        transcription.BuildSRT(segments),
		DurationMs: facts.DurationMs,
	}, nil
}
