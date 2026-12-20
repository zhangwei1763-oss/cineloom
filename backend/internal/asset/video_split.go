package asset

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/mediatools"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/transcription"
)

const videoSplitTimeout = 3 * time.Minute

type SplitVideoSegmentsRequest struct {
	Mode                 string  `json:"mode,omitempty"`
	AdaptiveDuration     bool    `json:"adaptiveDuration,omitempty"`
	SegmentSeconds       int     `json:"segmentSeconds,omitempty"`
	SceneThreshold       float64 `json:"sceneThreshold,omitempty"`
	MaxSegments          int     `json:"maxSegments,omitempty"`
	IncludeTranscript    *bool   `json:"includeTranscript,omitempty"`
	IncludeOpeningFrames *bool   `json:"includeOpeningFrames,omitempty"`
	IncludeStoryboards   *bool   `json:"includeStoryboards,omitempty"`
	Language             string  `json:"language,omitempty"`
}

type SplitVideoDialogueCue struct {
	StartMs int64  `json:"startMs"`
	EndMs   int64  `json:"endMs"`
	Text    string `json:"text"`
}

type SplitVideoSegmentResource struct {
	Index           int                     `json:"index"`
	StartMs         int64                   `json:"startMs"`
	EndMs           int64                   `json:"endMs"`
	DurationMs      int64                   `json:"durationMs"`
	StartKind       string                  `json:"startKind,omitempty"`
	Dialogue        string                  `json:"dialogue,omitempty"`
	DialogueCues    []SplitVideoDialogueCue `json:"dialogueCues,omitempty"`
	OpeningFrame    *ExtractedFrameResource `json:"openingFrame,omitempty"`
	StoryboardSheet *ExtractedFrameResource `json:"storyboardSheet,omitempty"`
	Resource        model.Resource          `json:"resource"`
}

type SplitVideoSegmentsResult struct {
	Segments            []SplitVideoSegmentResource `json:"segments"`
	SceneCutsMs         []int64                     `json:"sceneCutsMs,omitempty"`
	DurationMs          int64                       `json:"durationMs,omitempty"`
	HasAudio            bool                        `json:"hasAudio"`
	TranscriptAvailable bool                        `json:"transcriptAvailable"`
	TranscriptNote      string                      `json:"transcriptNote,omitempty"`
	Language            string                      `json:"language,omitempty"`
}

func (s *Service) SplitVideoSegments(
	ctx context.Context,
	userID string,
	resourceID string,
	req SplitVideoSegmentsRequest,
	idempotencyKey string,
) (*SplitVideoSegmentsResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "" && mode != "scenes" && mode != "fixed" {
		return nil, kernel.BadAuthRequest("不支持的拆段模式，请选择按切镜（scenes）或固定时长（fixed）")
	}
	limit := mediatools.MaxSplitSegmentSeconds
	if req.AdaptiveDuration {
		limit = mediatools.MaxAdaptiveSegmentSeconds
	}
	if req.SegmentSeconds != 0 && (req.SegmentSeconds < mediatools.MinSplitSegmentSeconds || req.SegmentSeconds > limit) {
		return nil, kernel.BadAuthRequest(fmt.Sprintf("每段时长需在 %d–%d 秒之间", mediatools.MinSplitSegmentSeconds, limit))
	}
	if req.MaxSegments != 0 && (req.MaxSegments < 1 || req.MaxSegments > mediatools.MaxSplitSegments) {
		return nil, kernel.BadAuthRequest(fmt.Sprintf("最多拆分为 1–%d 段", mediatools.MaxSplitSegments))
	}
	req.Language = strings.TrimSpace(req.Language)
	if len([]rune(req.Language)) > 32 {
		return nil, kernel.BadAuthRequest("语言参数长度超出限制")
	}

	srcResource, srcFile, cleanupSrc, err := s.openLocalVideoSource(userID, resourceID)
	if err != nil {
		return nil, err
	}
	defer cleanupSrc()

	runCtx, cancel := context.WithTimeout(ctx, videoSplitTimeout)
	defer cancel()

	workDir, err := s.makeDeriveTempDir()
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(workDir)

	opts := mediatools.NormalizeVideoSplitOptions(mediatools.VideoSplitOptions{
		Mode:             mode,
		SegmentSeconds:   req.SegmentSeconds,
		AdaptiveDuration: req.AdaptiveDuration,
		SceneThreshold:   req.SceneThreshold,
		MaxSegments:      req.MaxSegments,
	})
	split, err := mediatools.SplitVideoSegments(runCtx, srcFile, workDir, opts)
	if err != nil {
		return nil, mapVideoDeriveError(ctx, runCtx, err)
	}

	fingerprint := splitRequestFingerprint(opts)
	baseKey := scopedDeriveBaseKey(userID, srcResource, "split-segments", fingerprint, idempotencyKey)
	specs := make([]derivedOutputSpec, 0, len(split.Segments))
	for _, seg := range split.Segments {
		var itemIdentity string
		if baseKey != "" {
			itemIdentity = fmt.Sprintf("%s:seg:%d:%d-%d", baseKey, seg.Index, seg.StartMs, seg.EndMs)
		}
		specs = append(specs, derivedOutputSpec{
			kind:       "video",
			fileName:   seg.File.FileName,
			mimeType:   seg.File.Mime,
			size:       seg.File.Size,
			width:      seg.File.Width,
			height:     seg.File.Height,
			durationMs: seg.File.DurationMs,
			path:       seg.File.Path,
			identity:   itemIdentity,
		})
	}
	stored, err := s.storeDerivedBatch(runCtx, userID, baseKey, specs)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, mapVideoDeriveError(ctx, runCtx, err)
		}
		return nil, err
	}

	items := make([]SplitVideoSegmentResource, 0, len(stored))
	for i, res := range stored {
		seg := split.Segments[i]
		items = append(items, SplitVideoSegmentResource{
			Index:      seg.Index,
			StartMs:    seg.StartMs,
			EndMs:      seg.EndMs,
			DurationMs: seg.DurationMs,
			StartKind:  seg.StartKind,
			Resource:   *res,
		})
	}

	if req.IncludeOpeningFrames != nil && *req.IncludeOpeningFrames {
		frameSpecs := make([]derivedOutputSpec, 0, len(split.Segments))
		frameSegIdx := make([]int, 0, len(split.Segments))
		frameTimesMs := make([]int64, 0, len(split.Segments))
		framesDir := filepath.Join(workDir, "opening-frames")
		_ = os.MkdirAll(framesDir, 0o700)
		for i, seg := range split.Segments {
			offsetMs := seg.DurationMs / 5
			if offsetMs > 250 {
				offsetMs = 250
			}
			if offsetMs < 0 {
				offsetMs = 0
			}
			segFrameDir := filepath.Join(framesDir, fmt.Sprintf("seg-%02d", seg.Index))
			_ = os.MkdirAll(segFrameDir, 0o700)
			extracted, frameErr := mediatools.ExtractVideoFrames(runCtx, seg.File.Path, segFrameDir, "", []int64{offsetMs})
			if frameErr != nil || extracted == nil || len(extracted.Frames) == 0 {
				continue
			}
			f := extracted.Frames[0]
			var itemIdentity string
			if baseKey != "" {
				itemIdentity = fmt.Sprintf("%s:opening:%d:%d", baseKey, seg.Index, f.TimeMs)
			}
			frameSpecs = append(frameSpecs, derivedOutputSpec{
				kind:     "image",
				fileName: fmt.Sprintf("segment-%02d-opening.png", seg.Index),
				mimeType: f.Mime,
				size:     f.Size,
				width:    f.Width,
				height:   f.Height,
				path:     f.Path,
				identity: itemIdentity,
			})
			frameSegIdx = append(frameSegIdx, i)
			frameTimesMs = append(frameTimesMs, seg.StartMs+f.TimeMs)
		}
		if len(frameSpecs) > 0 {
			frameBaseKey := ""
			if baseKey != "" {
				frameBaseKey = baseKey + ":opening-frames"
			}
			if storedFrames, storeFrameErr := s.storeDerivedBatch(runCtx, userID, frameBaseKey, frameSpecs); storeFrameErr == nil {
				for idx, res := range storedFrames {
					segPos := frameSegIdx[idx]
					items[segPos].OpeningFrame = &ExtractedFrameResource{
						TimeMs:   frameTimesMs[idx],
						Resource: *res,
					}
				}
			}
		}
	}

	if req.IncludeStoryboards != nil && *req.IncludeStoryboards {
		sbSpecs := make([]derivedOutputSpec, 0, len(split.Segments))
		sbSegIdx := make([]int, 0, len(split.Segments))
		sbTimesMs := make([]int64, 0, len(split.Segments))
		sbDir := filepath.Join(workDir, "storyboards")
		_ = os.MkdirAll(sbDir, 0o700)
		for i, seg := range split.Segments {
			segWorkDir := filepath.Join(sbDir, fmt.Sprintf("seg-%02d", seg.Index))
			sheetPath := filepath.Join(sbDir, fmt.Sprintf("segment-%02d-storyboard.jpg", seg.Index))
			sheet, sbErr := mediatools.BuildSegmentStoryboardSheet(runCtx, seg.File.Path, seg.DurationMs, segWorkDir, sheetPath)
			if sbErr != nil || sheet == nil {
				continue
			}
			var itemIdentity string
			if baseKey != "" {
				itemIdentity = fmt.Sprintf("%s:storyboard:%d:%d", baseKey, seg.Index, sheet.TimeMs)
			}
			sbSpecs = append(sbSpecs, derivedOutputSpec{
				kind:     "image",
				fileName: fmt.Sprintf("segment-%02d-storyboard.jpg", seg.Index),
				mimeType: sheet.Mime,
				size:     sheet.Size,
				width:    sheet.Width,
				height:   sheet.Height,
				path:     sheet.Path,
				identity: itemIdentity,
			})
			sbSegIdx = append(sbSegIdx, i)
			sbTimesMs = append(sbTimesMs, seg.StartMs+sheet.TimeMs)
		}
		if len(sbSpecs) > 0 {
			sbBaseKey := ""
			if baseKey != "" {
				sbBaseKey = baseKey + ":storyboards"
			}
			if storedSheets, storeSbErr := s.storeDerivedBatch(runCtx, userID, sbBaseKey, sbSpecs); storeSbErr == nil {
				for idx, res := range storedSheets {
					segPos := sbSegIdx[idx]
					items[segPos].StoryboardSheet = &ExtractedFrameResource{
						TimeMs:   sbTimesMs[idx],
						Resource: *res,
					}
				}
			}
		}
	}

	out := &SplitVideoSegmentsResult{
		Segments:    items,
		SceneCutsMs: split.SceneCutsMs,
		DurationMs:  split.DurationMs,
		HasAudio:    split.HasAudio,
	}

	includeTranscript := req.IncludeTranscript == nil || *req.IncludeTranscript
	if includeTranscript {
		if !split.HasAudio {
			out.TranscriptNote = "原视频不含音轨，未提取台词"
		} else {
			baseURL, apiKey := transcription.ResolveLocalWhisper()
			if baseURL == "" {
				out.TranscriptNote = "本地语音转写服务未启动，已完成视频拆段（可手动填写各段台词）"
			} else {
				wavPath := filepath.Join(workDir, "source-audio.wav")
				if wavErr := transcription.ExtractWAVFromFile(runCtx, srcFile, wavPath); wavErr != nil {
					out.TranscriptNote = "提取原视频音轨失败，已完成视频拆段"
				} else {
					trCtx, trCancel := context.WithTimeout(runCtx, 90*time.Second)
					tr, trErr := transcription.NewLocalClient(baseURL, apiKey).Transcribe(trCtx, wavPath, req.Language)
					trCancel()
					if trErr != nil {
						out.TranscriptNote = "本地语音转写暂不可用，已完成视频拆段"
					} else {
						out.TranscriptAvailable = true
						out.Language = tr.Language
						alignDialogueToSplitSegments(out.Segments, tr.Segments)
					}
				}
			}
		}
	}

	return out, nil
}

func splitRequestFingerprint(opts mediatools.VideoSplitOptions) string {
	return strings.Join([]string{
		opts.Mode,
		strconv.Itoa(opts.SegmentSeconds), strconv.FormatBool(opts.AdaptiveDuration),
		strconv.FormatFloat(opts.SceneThreshold, 'f', 3, 64),
		strconv.Itoa(opts.MaxSegments),
	}, ":")
}

func alignDialogueToSplitSegments(dst []SplitVideoSegmentResource, transcript []transcription.Segment) {
	if len(dst) == 0 || len(transcript) == 0 {
		return
	}
	buckets := make([][]string, len(dst))
	cueBuckets := make([][]SplitVideoDialogueCue, len(dst))
	for _, seg := range transcript {
		text := strings.TrimSpace(seg.Text)
		if text == "" {
			continue
		}
		bestIdx := -1
		var bestOverlap int64
		segMid := (seg.StartMs + seg.EndMs) / 2
		for i := range dst {
			s := max(dst[i].StartMs, seg.StartMs)
			e := min(dst[i].EndMs, seg.EndMs)
			overlap := e - s
			if overlap > bestOverlap {
				bestOverlap = overlap
				bestIdx = i
			}
		}
		if bestIdx < 0 {
			for i := range dst {
				if segMid >= dst[i].StartMs && segMid <= dst[i].EndMs {
					bestIdx = i
					break
				}
			}
		}
		if bestIdx >= 0 {
			buckets[bestIdx] = append(buckets[bestIdx], text)
			relStart := max(int64(0), seg.StartMs-dst[bestIdx].StartMs)
			segDur := max(int64(0), dst[bestIdx].EndMs-dst[bestIdx].StartMs)
			relEnd := min(segDur, max(relStart, seg.EndMs-dst[bestIdx].StartMs))
			cueBuckets[bestIdx] = append(cueBuckets[bestIdx], SplitVideoDialogueCue{
				StartMs: relStart,
				EndMs:   relEnd,
				Text:    text,
			})
		}
	}
	for i := range dst {
		dst[i].Dialogue = strings.TrimSpace(strings.Join(buckets[i], " "))
		if len(cueBuckets[i]) > 0 {
			dst[i].DialogueCues = cueBuckets[i]
		}
	}
}
