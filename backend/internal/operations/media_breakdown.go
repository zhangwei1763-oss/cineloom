package operations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"infinite-canvas/backend/internal/editing"
	"infinite-canvas/backend/internal/transcription"
)

const (
	defaultBreakdownMaxShots       = 12
	maxBreakdownShots              = 24
	minBreakdownShotDurationMs     = 1200
	maxSingleTakeShotDurationMs    = 10000
	targetSubdividedShotDurationMs = 6000
	maxBreakdownDurationMs         = 300000
)

type mediaBreakdownArgs struct {
	CanvasID            string   `json:"canvasId"`
	NodeID              string   `json:"nodeId,omitempty"`
	AssetID             string   `json:"assetId,omitempty"`
	ResourceID          string   `json:"resourceId,omitempty"`
	ExpectedVersion     string   `json:"expectedVersion,omitempty"`
	SceneThreshold      *float64 `json:"sceneThreshold,omitempty"`
	Language            string   `json:"language,omitempty"`
	MaxShots            *int     `json:"maxShots,omitempty"`
	IncludeContactSheet *bool    `json:"includeContactSheet,omitempty"`
}

// MediaBreakdownShot represents one logical shot aligned with its spoken dialogue.
type MediaBreakdownShot struct {
	Index             int                     `json:"index"`
	StartMs           int64                   `json:"startMs"`
	EndMs             int64                   `json:"endMs"`
	DurationMs        int64                   `json:"durationMs"`
	Dialogue          string                  `json:"dialogue"`
	DialogueSegments  []transcription.Segment `json:"dialogueSegments,omitempty"`
	SpeechChars       int                     `json:"speechChars"`
	SuggestedMaxChars int                     `json:"suggestedMaxChars"`
	SampleTimesMs     []int64                 `json:"sampleTimesMs"`
}

// MediaBreakdownContactSheet records exact shot coverage for each contact sheet image.
type MediaBreakdownContactSheet struct {
	SheetIndex   int   `json:"sheetIndex"`
	ShotIndices  []int `json:"shotIndices"`
	StartMs      int64 `json:"startMs"`
	EndMs        int64 `json:"endMs"`
	MissingSlots int   `json:"missingSlots,omitempty"`
}

// MediaBreakdownResult packages scene cuts, aligned Whisper dialogue, and contact sheets.
type MediaBreakdownResult struct {
	Source               MediaSource                  `json:"source"`
	DurationMs           int64                        `json:"durationMs"`
	Width                int                          `json:"width,omitempty"`
	Height               int                          `json:"height,omitempty"`
	HasVideo             bool                         `json:"hasVideo"`
	HasAudio             bool                         `json:"hasAudio"`
	SceneCutsMs          []int64                      `json:"sceneCutsMs,omitempty"`
	TranscriptAvailable  bool                         `json:"transcriptAvailable"`
	TranscriptNote       string                       `json:"transcriptNote,omitempty"`
	Language             string                       `json:"language,omitempty"`
	FullTranscript       string                       `json:"fullTranscript,omitempty"`
	SRT                  string                       `json:"srt,omitempty"`
	Segments             []transcription.Segment      `json:"segments,omitempty"`
	Shots                []MediaBreakdownShot         `json:"shots"`
	ContactSheets        []MediaBreakdownContactSheet `json:"contactSheets,omitempty"`
	ContactSheetComplete bool                         `json:"contactSheetComplete"`
	Content              []MediaPart                  `json:"content"`
	Note                 string                       `json:"note,omitempty"`
}

func registerMediaBreakdown(r *Registry) {
	r.Register(Op{
		ID:              "media.breakdown",
		AssistantCanvas: true,
		ReadOnly:        true,
		Scope:           ScopeCanvas,
		Summary:         "免费本地一键拆解视频：检测镜头切点、本机 Whisper 提取台词并按镜头对齐、生成每镜首/中/尾关键帧拼图（爆款复刻前必调）",
		Params: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` +
			`"canvasId":{"type":"string"},` +
			`"nodeId":{"type":"string"},` +
			`"assetId":{"type":"string"},` +
			`"resourceId":{"type":"string"},` +
			`"expectedVersion":{"type":"string","description":"可选，传入时校验素材版本未变"},` +
			`"sceneThreshold":{"type":"number","minimum":0.1,"maximum":0.9,"description":"切镜敏感度阈值（0.1–0.9，默认 0.35）"},` +
			`"language":{"type":"string","description":"可选转写语言码如 zh、en；省略自动识别"},` +
			`"maxShots":{"type":"integer","minimum":1,"maximum":24,"description":"最多拆分的镜头段数（默认 12）"},` +
			`"includeContactSheet":{"type":"boolean","description":"是否附带镜头关键帧拼图（默认 true）"}` +
			`},"required":["canvasId"]}`),
		Handler: runMediaBreakdown,
	})
}

// BuildBreakdownShots turns raw scene cut timestamps into clean contiguous shot
// boundaries: micro-flickers (<1.2s) are merged, long one-takes (>10s) are split
// into ~6s narrative beats, and shot count is bounded by maxShots.
func BuildBreakdownShots(durationMs int64, sceneCutsMs []int64, maxShots int) []MediaBreakdownShot {
	if durationMs <= 0 {
		return nil
	}
	if maxShots <= 0 {
		maxShots = defaultBreakdownMaxShots
	}
	if maxShots > maxBreakdownShots {
		maxShots = maxBreakdownShots
	}
	boundaries := make([]int64, 0, len(sceneCutsMs)+2)
	boundaries = append(boundaries, 0)
	for _, cut := range sceneCutsMs {
		if cut > 0 && cut < durationMs {
			boundaries = append(boundaries, cut)
		}
	}
	boundaries = append(boundaries, durationMs)
	slices.Sort(boundaries)
	boundaries = slices.Compact(boundaries)

	type span struct{ start, end int64 }
	raw := make([]span, 0, len(boundaries)-1)
	for i := 0; i < len(boundaries)-1; i++ {
		if boundaries[i+1] > boundaries[i] {
			raw = append(raw, span{start: boundaries[i], end: boundaries[i+1]})
		}
	}
	if len(raw) == 0 {
		raw = append(raw, span{start: 0, end: durationMs})
	}

	// Merge ultra-short flash cuts (< minBreakdownShotDurationMs) into their shorter neighbor.
	for len(raw) > 1 {
		shortIdx := -1
		for i, s := range raw {
			if s.end-s.start < minBreakdownShotDurationMs {
				shortIdx = i
				break
			}
		}
		if shortIdx < 0 {
			break
		}
		if shortIdx == 0 {
			raw[1].start = raw[0].start
			raw = raw[1:]
		} else if shortIdx == len(raw)-1 {
			raw[shortIdx-1].end = raw[shortIdx].end
			raw = raw[:shortIdx]
		} else if (raw[shortIdx-1].end - raw[shortIdx-1].start) <= (raw[shortIdx+1].end - raw[shortIdx+1].start) {
			raw[shortIdx-1].end = raw[shortIdx].end
			raw = append(raw[:shortIdx], raw[shortIdx+1:]...)
		} else {
			raw[shortIdx+1].start = raw[shortIdx].start
			raw = append(raw[:shortIdx], raw[shortIdx+1:]...)
		}
	}

	// Subdivide long continuous takes (>10s) into ~6s beats so one-take clips remain structured.
	expanded := make([]span, 0, len(raw))
	for _, s := range raw {
		dur := s.end - s.start
		if dur <= maxSingleTakeShotDurationMs {
			expanded = append(expanded, s)
			continue
		}
		pieces := int(math.Ceil(float64(dur) / float64(targetSubdividedShotDurationMs)))
		if pieces < 2 {
			pieces = 2
		}
		for p := 0; p < pieces; p++ {
			st := s.start + dur*int64(p)/int64(pieces)
			en := s.start + dur*int64(p+1)/int64(pieces)
			if en > st {
				expanded = append(expanded, span{start: st, end: en})
			}
		}
	}

	// Cap total shot count by merging the shortest adjacent pair.
	for len(expanded) > maxShots && len(expanded) > 1 {
		bestIdx := 0
		bestCombined := (expanded[0].end - expanded[0].start) + (expanded[1].end - expanded[1].start)
		for i := 1; i < len(expanded)-1; i++ {
			combined := (expanded[i].end - expanded[i].start) + (expanded[i+1].end - expanded[i+1].start)
			if combined < bestCombined {
				bestCombined = combined
				bestIdx = i
			}
		}
		expanded[bestIdx].end = expanded[bestIdx+1].end
		expanded = append(expanded[:bestIdx+1], expanded[bestIdx+2:]...)
	}

	shots := make([]MediaBreakdownShot, 0, len(expanded))
	for i, s := range expanded {
		dur := s.end - s.start
		suggestedChars := int(math.Round(float64(dur) / 1000.0 * 4.2))
		if suggestedChars < 4 {
			suggestedChars = 4
		}
		shots = append(shots, MediaBreakdownShot{
			Index:             i + 1,
			StartMs:           s.start,
			EndMs:             s.end,
			DurationMs:        dur,
			SuggestedMaxChars: suggestedChars,
			SampleTimesMs:     frameSampleTimestamps(s.start, s.end, 3),
		})
	}
	return shots
}

// AlignTranscriptToShots maps each ASR segment onto the shot with largest time overlap.
func AlignTranscriptToShots(shots []MediaBreakdownShot, segments []transcription.Segment) []MediaBreakdownShot {
	out := make([]MediaBreakdownShot, len(shots))
	copy(out, shots)
	if len(out) == 0 || len(segments) == 0 {
		return out
	}
	for _, seg := range segments {
		text := strings.TrimSpace(seg.Text)
		if text == "" {
			continue
		}
		bestIdx := -1
		var bestOverlap int64 = -1
		mid := seg.StartMs + (seg.EndMs-seg.StartMs)/2
		for i, shot := range out {
			overlapStart := max(shot.StartMs, seg.StartMs)
			overlapEnd := min(shot.EndMs, seg.EndMs)
			overlap := overlapEnd - overlapStart
			if overlap > bestOverlap {
				bestOverlap = overlap
				bestIdx = i
			} else if overlap == bestOverlap && bestOverlap <= 0 && mid >= shot.StartMs && mid <= shot.EndMs {
				bestIdx = i
			}
		}
		if bestIdx < 0 {
			bestIdx = len(out) - 1
			for i, shot := range out {
				if mid <= shot.EndMs {
					bestIdx = i
					break
				}
			}
		}
		out[bestIdx].DialogueSegments = append(out[bestIdx].DialogueSegments, transcription.Segment{
			StartMs: seg.StartMs,
			EndMs:   seg.EndMs,
			Text:    text,
		})
	}
	for i := range out {
		if len(out[i].DialogueSegments) == 0 {
			continue
		}
		parts := make([]string, 0, len(out[i].DialogueSegments))
		for _, seg := range out[i].DialogueSegments {
			parts = append(parts, seg.Text)
		}
		joined := strings.Join(parts, " ")
		out[i].Dialogue = joined
		out[i].SpeechChars = utf8.RuneCountInString(joined)
	}
	return out
}

func runMediaBreakdown(opCtx *Context, raw json.RawMessage) (any, error) {
	var args mediaBreakdownArgs
	if err := decodeParams(raw, &args); err != nil {
		return nil, err
	}
	args.Language = strings.TrimSpace(args.Language)
	args.ExpectedVersion = strings.TrimSpace(args.ExpectedVersion)
	if len([]rune(args.Language)) > 32 {
		return nil, InvalidArg("invalid_media_breakdown", "language 参数长度超出限制")
	}
	threshold := defaultMediaSceneThreshold
	if args.SceneThreshold != nil {
		v := *args.SceneThreshold
		if math.IsNaN(v) || math.IsInf(v, 0) || v < minMediaSceneThreshold || v > maxMediaSceneThreshold {
			return nil, InvalidArg("invalid_media_breakdown", "sceneThreshold 必须在 0.1 到 0.9 之间")
		}
		threshold = v
	}
	maxShots := defaultBreakdownMaxShots
	if args.MaxShots != nil {
		if *args.MaxShots < 1 || *args.MaxShots > maxBreakdownShots {
			return nil, InvalidArg("invalid_media_breakdown", "maxShots 必须在 1 到 24 之间")
		}
		maxShots = *args.MaxShots
	}
	includeSheet := true
	if args.IncludeContactSheet != nil {
		includeSheet = *args.IncludeContactSheet
	}

	resourceID, err := resolveMediaResource(opCtx, mediaArgs{
		CanvasID:   args.CanvasID,
		NodeID:     args.NodeID,
		AssetID:    args.AssetID,
		ResourceID: args.ResourceID,
	})
	if err != nil {
		return nil, err
	}
	resource, err := opCtx.Domain.OwnedReadyResource(opCtx.UserID, resourceID)
	if err != nil {
		return nil, mapDomainError(err)
	}
	if resource == nil || resource.Size > maxMediaSourceBytes {
		return nil, PreconditionFailed("media_too_large", "视频拆解支持 256 MiB 以内的素材", nil)
	}
	if !strings.HasPrefix(strings.ToLower(resource.MimeType), "video/") && !strings.EqualFold(resource.Kind, "video") {
		return nil, InvalidArg("media_breakdown_unsupported_mime", "media.breakdown 仅适用于视频素材")
	}
	opener, ok := opCtx.Domain.(MediaSourceOpener)
	if !ok {
		return nil, Unsupported("media_unavailable", "当前工作区不支持视频拆解")
	}

	ctx, cancel := context.WithTimeout(opCtx.Context, 5*time.Minute)
	defer cancel()
	body, err := opener.OpenMediaResource(ctx, opCtx.UserID, resourceID)
	if err != nil {
		return nil, mapDomainError(err)
	}
	if body == nil {
		return nil, PreconditionFailed("media_unavailable", "媒体暂时无法读取", nil)
	}
	defer body.Close()

	dir, err := os.MkdirTemp("", "beeftv-breakdown-*")
	if err != nil {
		return nil, PreconditionFailed("media_storage_unavailable", "视频拆解临时空间不可用", nil)
	}
	defer os.RemoveAll(dir)

	inputPath := filepath.Join(dir, "source.mp4")
	file, err := os.OpenFile(inputPath, os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return nil, PreconditionFailed("media_storage_unavailable", "视频拆解临时空间不可用", nil)
	}
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(contextReader{ctx, body}, maxMediaSourceBytes+1))
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		return nil, PreconditionFailed("media_read_failed", "媒体读取失败", nil)
	}
	if n > maxMediaSourceBytes {
		return nil, PreconditionFailed("media_too_large", "视频拆解支持 256 MiB 以内的素材", nil)
	}
	if !selfContainedMedia(inputPath) {
		return nil, Unsupported("media_format_unsupported", "不支持的视频容器格式")
	}
	version := hex.EncodeToString(hash.Sum(nil))
	if args.ExpectedVersion != "" && args.ExpectedVersion != version {
		return nil, Conflict("stale_media_version", "素材内容已变化，请重新读取 overview", map[string]any{"currentVersion": version})
	}

	facts, err := probeMediaFacts(ctx, inputPath, false)
	if err != nil || !facts.HasVideo || facts.DurationMs <= 0 {
		return nil, PreconditionFailed("media_probe_failed", "无法读取视频元数据，请确认 ffprobe 已安装", nil)
	}
	if facts.DurationMs > maxBreakdownDurationMs {
		return nil, InvalidArg("media_interval_too_long", "单次视频拆解支持 5 分钟以内的视频")
	}
	bin, err := editing.ResolveFFmpegBinary()
	if err != nil {
		return nil, PreconditionFailed("media_ffmpeg_unavailable", "视频拆解需要 ffmpeg", nil)
	}

	// 1. Detect scene cuts via FFmpeg.
	sceneVF := fmt.Sprintf("select='gt(scene,%s)*lt(selected_n,%d)',showinfo",
		strconv.FormatFloat(threshold, 'f', -1, 64),
		maxMediaSceneCuts,
	)
	sceneOut, sceneErr := mediaCommand(ctx, bin,
		"-nostdin", "-hide_banner", "-i", inputPath, "-vf", sceneVF, "-f", "null", "-",
	)
	var sceneCuts []int64
	if sceneErr == nil {
		sceneCuts = parseMediaSceneCuts(string(sceneOut), 0, facts.DurationMs, maxMediaSceneCuts)
	}
	shots := BuildBreakdownShots(facts.DurationMs, sceneCuts, maxShots)

	// 2. Run local free Whisper ASR when audio exists; degrade gracefully on error/silence.
	source := MediaSource{
		CanvasID:   args.CanvasID,
		NodeID:     args.NodeID,
		AssetID:    args.AssetID,
		ResourceID: resourceID,
		Version:    version,
		StartMs:    0,
		EndMs:      facts.DurationMs,
	}
	result := MediaBreakdownResult{
		Source:      source,
		DurationMs:  facts.DurationMs,
		Width:       resource.Width,
		Height:      resource.Height,
		HasVideo:    facts.HasVideo,
		HasAudio:    facts.HasAudio,
		SceneCutsMs: sceneCuts,
		Shots:       shots,
		Content:     []MediaPart{},
	}

	if !facts.HasAudio {
		result.TranscriptNote = "原视频不含音轨（纯画面/默片）"
	} else {
		client, clientErr := resolveTranscriptionClientForOp(opCtx, "")
		if clientErr != nil || client == nil {
			result.TranscriptNote = "本机语音转写服务未就绪，本次仅返回镜头切点与画面拼图"
		} else {
			wavPath := filepath.Join(dir, "audio.wav")
			if err := transcription.ExtractWAVFromFile(ctx, inputPath, wavPath); err != nil {
				result.TranscriptNote = "音轨提取失败，本次仅返回镜头切点与画面拼图"
			} else {
				trCtx, trCancel := context.WithTimeout(ctx, 3*time.Minute)
				transcript, trErr := client.Transcribe(trCtx, wavPath, args.Language)
				trCancel()
				if trErr != nil {
					result.TranscriptNote = fmt.Sprintf("语音转写未产出台词（%s）", strings.TrimSpace(trErr.Error()))
				} else {
					result.TranscriptAvailable = true
					result.Language = transcript.Language
					result.Segments = transcript.Segments
					result.SRT = transcription.BuildSRT(transcript.Segments)
					allLines := make([]string, 0, len(transcript.Segments))
					for _, seg := range transcript.Segments {
						if txt := strings.TrimSpace(seg.Text); txt != "" {
							allLines = append(allLines, txt)
						}
					}
					result.FullTranscript = strings.Join(allLines, "\n")
					result.Shots = AlignTranscriptToShots(shots, transcript.Segments)
				}
			}
		}
	}

	// 3. Build compact contact sheets (3 frames per shot: start/mid/end, up to 6 shots per sheet).
	notes := make([]string, 0, 3)
	if sceneErr != nil {
		notes = append(notes, "切镜检测未完成，已按均匀时长切分镜头。")
	}
	if includeSheet && len(result.Shots) > 0 {
		sheets, metas, complete := buildBreakdownContactSheets(ctx, bin, inputPath, dir, result.Shots, source)
		result.Content = append(result.Content, sheets...)
		result.ContactSheets = metas
		result.ContactSheetComplete = complete
		if len(sheets) > 0 {
			if complete {
				notes = append(notes, "每个镜头拼图按行排列：每行对应 contactSheets[].shotIndices 中标注的镜头（左/中/右对应首/中/尾采样时间点），请结合 shots[] 中按时间戳对齐的原片台词与时长进行剧情拆解与改编。")
			} else {
				notes = append(notes, "接触表仅覆盖 contactSheets[] 中列出的部分镜头或含占位空槽，未覆盖的镜头请按需用 media.inspect 补充查看。")
			}
		} else {
			notes = append(notes, "本次未能生成画面拼图，可结合 shots[] 时间表与台词，按需调用 media.inspect 查看关键镜头画面。")
		}
	} else {
		notes = append(notes, "本次未生成画面拼图，仅返回镜头切点与台词时间表。")
	}
	result.Note = strings.Join(notes, " ")
	return result, nil
}

func buildBreakdownContactSheets(
	ctx context.Context,
	ffmpegBin, inputPath, dir string,
	shots []MediaBreakdownShot,
	baseSource MediaSource,
) ([]MediaPart, []MediaBreakdownContactSheet, bool) {
	const shotsPerSheet = 6
	const cols = 3
	parts := make([]MediaPart, 0, 2)
	metas := make([]MediaBreakdownContactSheet, 0, 2)
	var totalBytes int64
	coveredShots := 0
	totalMissing := 0

	placeholderPath := filepath.Join(dir, "placeholder.jpg")
	ensurePlaceholder := func() string {
		if _, err := os.Stat(placeholderPath); err == nil {
			return placeholderPath
		}
		_, err := mediaCommand(ctx, ffmpegBin,
			"-nostdin", "-v", "error",
			"-f", "lavfi", "-i", "color=c=0x18181b:s=320x180:d=0.04",
			"-frames:v", "1", "-q:v", "5", "-y", placeholderPath,
		)
		if err != nil {
			return ""
		}
		return placeholderPath
	}

	for start := 0; start < len(shots) && len(parts) < 2; start += shotsPerSheet {
		end := min(start+shotsPerSheet, len(shots))
		batch := shots[start:end]
		rowFiles := make([]string, 0, len(batch))
		renderedShots := make([]MediaBreakdownShot, 0, len(batch))
		sheetMissing := 0
		for _, shot := range batch {
			times := shot.SampleTimesMs
			if len(times) != cols {
				times = frameSampleTimestamps(shot.StartMs, shot.EndMs, cols)
			}
			frameFiles := make([]string, cols)
			extractedCount := 0
			for c, atMs := range times {
				framePath := filepath.Join(dir, fmt.Sprintf("shot_%02d_%d.jpg", shot.Index, c))
				_, err := mediaCommand(ctx, ffmpegBin,
					"-nostdin", "-v", "error",
					"-ss", mediaSeconds(atMs), "-i", inputPath,
					"-frames:v", "1",
					"-vf", "scale=320:180:force_original_aspect_ratio=decrease,pad=320:180:(ow-iw)/2:(oh-ih)/2:color=black",
					"-q:v", "5", "-y", framePath,
				)
				if err == nil {
					frameFiles[c] = framePath
					extractedCount++
				}
			}
			if extractedCount == 0 {
				sheetMissing += cols
				continue
			}
			// Keep exact column alignment (start/mid/end) using a dark placeholder tile for any failed slot.
			rowValid := true
			for c := 0; c < cols; c++ {
				if frameFiles[c] != "" {
					continue
				}
				sheetMissing++
				ph := ensurePlaceholder()
				if ph == "" {
					rowValid = false
					break
				}
				frameFiles[c] = ph
			}
			if !rowValid {
				continue
			}
			rowPath := filepath.Join(dir, fmt.Sprintf("row_%02d.jpg", shot.Index))
			_, err := mediaCommand(ctx, ffmpegBin,
				"-nostdin", "-v", "error",
				"-i", frameFiles[0], "-i", frameFiles[1], "-i", frameFiles[2],
				"-filter_complex", "hstack=inputs=3",
				"-frames:v", "1", "-q:v", "5", "-y", rowPath,
			)
			if err == nil {
				rowFiles = append(rowFiles, rowPath)
				renderedShots = append(renderedShots, shot)
			} else {
				sheetMissing += cols
			}
		}
		if len(rowFiles) == 0 {
			continue
		}
		sheetPath := filepath.Join(dir, fmt.Sprintf("sheet_%d.jpg", len(parts)+1))
		if len(rowFiles) == 1 {
			sheetPath = rowFiles[0]
		} else {
			cmdArgs := []string{"-nostdin", "-v", "error"}
			for _, rf := range rowFiles {
				cmdArgs = append(cmdArgs, "-i", rf)
			}
			cmdArgs = append(cmdArgs,
				"-filter_complex", fmt.Sprintf("vstack=inputs=%d", len(rowFiles)),
				"-frames:v", "1", "-q:v", "5", "-y", sheetPath,
			)
			if _, err := mediaCommand(ctx, ffmpegBin, cmdArgs...); err != nil {
				continue
			}
		}
		sheetSource := baseSource
		sheetSource.StartMs = renderedShots[0].StartMs
		sheetSource.EndMs = renderedShots[len(renderedShots)-1].EndMs
		part, err := mediaFilePart(sheetPath, "image", "image/jpeg", sheetSource)
		if err != nil {
			continue
		}
		stat, _ := os.Stat(sheetPath)
		if stat != nil {
			if totalBytes+stat.Size() > maxMediaPartBytes {
				break
			}
			totalBytes += stat.Size()
		}
		shotIndices := make([]int, len(renderedShots))
		for i, s := range renderedShots {
			shotIndices[i] = s.Index
		}
		parts = append(parts, part)
		metas = append(metas, MediaBreakdownContactSheet{
			SheetIndex:   len(parts),
			ShotIndices:  shotIndices,
			StartMs:      sheetSource.StartMs,
			EndMs:        sheetSource.EndMs,
			MissingSlots: sheetMissing,
		})
		coveredShots += len(renderedShots)
		totalMissing += sheetMissing
	}
	complete := len(parts) > 0 && coveredShots == len(shots) && totalMissing == 0
	return parts, metas, complete
}
