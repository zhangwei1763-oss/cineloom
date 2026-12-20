package mediatools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	DefaultSplitSegmentSeconds = 8
	MinSplitSegmentSeconds     = 4
	MaxSplitSegmentSeconds     = 10
	MaxAdaptiveSegmentSeconds  = 30
	DefaultSplitMaxSegments    = 10
	MaxSplitSegments           = 12
	DefaultSplitSceneThreshold = 0.35
	MinSplitSceneThreshold     = 0.1
	MaxSplitSceneThreshold     = 0.9
	maxSplitSceneCuts          = 200
)

var ErrSplitDurationExceedsCap = errors.New("视频时长超出拆段上限")

type VideoSplitOptions struct {
	Mode             string
	SegmentSeconds   int
	AdaptiveDuration bool
	SceneThreshold   float64
	MaxSegments      int
}

type SplitRange struct {
	StartMs   int64
	EndMs     int64
	StartKind string // "start" | "scene_cut" | "duration_split"
}

type SplitVideoSegment struct {
	Index      int
	StartMs    int64
	EndMs      int64
	DurationMs int64
	StartKind  string
	File       DerivedMediaFile
}

type SplitVideoResult struct {
	Segments    []SplitVideoSegment
	SceneCutsMs []int64
	DurationMs  int64
	HasAudio    bool
}

var splitShowinfoPtsTimeRE = regexp.MustCompile(`pts_time:([0-9]+(?:\.[0-9]+)?)`)

// NormalizeVideoSplitOptions fills defaults and clamps bounds for video segment splitting.
func NormalizeVideoSplitOptions(opts VideoSplitOptions) VideoSplitOptions {
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode != "fixed" {
		mode = "scenes"
	}
	segSec := opts.SegmentSeconds
	if segSec <= 0 {
		segSec = DefaultSplitSegmentSeconds
	}
	if segSec < MinSplitSegmentSeconds {
		segSec = MinSplitSegmentSeconds
	}
	limit := MaxSplitSegmentSeconds
	if opts.AdaptiveDuration {
		limit = MaxAdaptiveSegmentSeconds
	}
	if segSec > limit {
		segSec = limit
	}
	threshold := opts.SceneThreshold
	if threshold <= 0 || math.IsNaN(threshold) || math.IsInf(threshold, 0) {
		threshold = DefaultSplitSceneThreshold
	}
	if threshold < MinSplitSceneThreshold {
		threshold = MinSplitSceneThreshold
	}
	if threshold > MaxSplitSceneThreshold {
		threshold = MaxSplitSceneThreshold
	}
	maxSeg := opts.MaxSegments
	if maxSeg <= 0 {
		maxSeg = DefaultSplitMaxSegments
	}
	if maxSeg > MaxSplitSegments {
		maxSeg = MaxSplitSegments
	}
	return VideoSplitOptions{
		Mode:             mode,
		SegmentSeconds:   segSec,
		AdaptiveDuration: opts.AdaptiveDuration,
		SceneThreshold:   threshold,
		MaxSegments:      maxSeg,
	}
}

// ValidateSplitDurationCap verifies that durationMs can be covered within
// the configured segment budget.
func ValidateSplitDurationCap(durationMs int64, opts VideoSplitOptions) error {
	if durationMs <= 0 {
		return ErrInvalidMedia
	}
	cfg := NormalizeVideoSplitOptions(opts)
	limit := MaxSplitSegmentSeconds
	if cfg.AdaptiveDuration {
		limit = cfg.SegmentSeconds
	}
	maxCoverableMs := int64(cfg.MaxSegments) * int64(limit) * 1000
	if durationMs > maxCoverableMs {
		sec := int(math.Ceil(float64(durationMs) / 1000.0))
		return fmt.Errorf("%w：原视频约 %d 秒，按最多 %d 段（每段上限 %d 秒）无法完整覆盖，请调大段数上限或先剪辑裁短",
			ErrSplitDurationExceedsCap, sec, cfg.MaxSegments, limit)
	}
	return nil
}

// PlanVideoSplitRanges partitions [0, durationMs] into contiguous segments where
// every segment is within the selected limit and count <= MaxSegments.
func PlanVideoSplitRanges(durationMs int64, sceneCutsMs []int64, opts VideoSplitOptions) []SplitRange {
	if durationMs <= 0 {
		return nil
	}
	cfg := NormalizeVideoSplitOptions(opts)
	if ValidateSplitDurationCap(durationMs, cfg) != nil {
		return nil
	}
	targetMs := int64(cfg.SegmentSeconds) * 1000
	minChunkMs := int64(MinSplitSegmentSeconds) * 1000
	maxChunkMs := int64(MaxSplitSegmentSeconds) * 1000
	if cfg.AdaptiveDuration {
		maxChunkMs = targetMs
	} else if targetMs > maxChunkMs {
		targetMs = maxChunkMs
	}

	if durationMs <= targetMs {
		return []SplitRange{{StartMs: 0, EndMs: durationMs, StartKind: "start"}}
	}

	var ranges []SplitRange
	if cfg.AdaptiveDuration {
		// Keep the minimum number of requests. Leave enough room for every remaining
		// segment; prefer a real scene boundary close to the balanced cut.
		start := int64(0)
		for left := (durationMs + targetMs - 1) / targetMs; left > 1; left-- {
			remaining := durationMs - start
			ideal := start + remaining/left
			floor := min(minChunkMs, remaining/left)
			low := max(start+floor, durationMs-(left-1)*targetMs)
			high := min(start+targetMs, durationMs-(left-1)*floor)
			end := max(low, min(high, start+((ideal-start+500)/1000)*1000))
			if cfg.Mode == "scenes" {
				best := float64(targetMs) / 5
				for _, cut := range sceneCutsMs {
					if dist := math.Abs(float64(cut - ideal)); cut >= low && cut <= high && dist < best {
						end = cut
						best = dist
					}
				}
			}
			ranges = append(ranges, SplitRange{StartMs: start, EndMs: end})
			start = end
		}
		ranges = append(ranges, SplitRange{StartMs: start, EndMs: durationMs})
	} else if cfg.Mode == "fixed" {
		ranges = subdivideRangeEvenly(0, durationMs, targetMs)
	} else {
		// Sanitize and deduplicate scene cuts within (0, durationMs).
		cuts := make([]int64, 0, len(sceneCutsMs))
		for _, cut := range sceneCutsMs {
			if cut > 250 && cut < durationMs-250 {
				cuts = append(cuts, cut)
			}
		}
		slices.Sort(cuts)
		cuts = slices.Compact(cuts)

		// Build raw atomic shots between scene cuts, subdividing overly long shots.
		raw := make([]SplitRange, 0, len(cuts)+1)
		prev := int64(0)
		for _, cut := range cuts {
			if cut-prev > 0 {
				raw = append(raw, subdivideRangeEvenly(prev, cut, targetMs)...)
				prev = cut
			}
		}
		if durationMs-prev > 0 {
			raw = append(raw, subdivideRangeEvenly(prev, durationMs, targetMs)...)
		}

		// Greedily merge consecutive short shots while staying strictly within targetMs / maxChunkMs.
		for _, shot := range raw {
			if len(ranges) == 0 {
				ranges = append(ranges, shot)
				continue
			}
			last := &ranges[len(ranges)-1]
			curDur := last.EndMs - last.StartMs
			combinedDur := shot.EndMs - last.StartMs
			if (curDur < minChunkMs && combinedDur <= maxChunkMs) || combinedDur <= targetMs {
				last.EndMs = shot.EndMs
			} else {
				ranges = append(ranges, shot)
			}
		}
	}

	// Merge a very short tail (< 2.5s) into the preceding segment ONLY if combined <= maxChunkMs (10s).
	if len(ranges) > 1 {
		last := ranges[len(ranges)-1]
		prev := &ranges[len(ranges)-2]
		if (last.EndMs-last.StartMs) < 2500 && (last.EndMs-prev.StartMs) <= maxChunkMs {
			prev.EndMs = last.EndMs
			ranges = ranges[:len(ranges)-1]
		}
	}

	// Enforce maxSegments by merging the shortest adjacent pair that stays <= maxChunkMs.
	for len(ranges) > cfg.MaxSegments {
		bestIdx := -1
		bestCombined := int64(math.MaxInt64)
		for i := 0; i < len(ranges)-1; i++ {
			combined := ranges[i+1].EndMs - ranges[i].StartMs
			if combined <= maxChunkMs && combined < bestCombined {
				bestCombined = combined
				bestIdx = i
			}
		}
		if bestIdx < 0 {
			// Scene-aligned chunks cannot be merged without exceeding 10s; fall back to
			// clean even partitioning across at most cfg.MaxSegments chunks (each <= 10s).
			ranges = subdivideRangeEvenly(0, durationMs, maxChunkMs)
			break
		}
		ranges[bestIdx].EndMs = ranges[bestIdx+1].EndMs
		ranges = append(ranges[:bestIdx+1], ranges[bestIdx+2:]...)
	}

	for i := range ranges {
		if i == 0 {
			ranges[i].StartKind = "start"
		} else if cfg.Mode == "scenes" && hasNearSceneCut(ranges[i].StartMs, sceneCutsMs, 250) {
			ranges[i].StartKind = "scene_cut"
		} else {
			ranges[i].StartKind = "duration_split"
		}
	}
	return ranges
}

func hasNearSceneCut(ms int64, cuts []int64, toleranceMs int64) bool {
	for _, cut := range cuts {
		diff := cut - ms
		if diff < 0 {
			diff = -diff
		}
		if diff <= toleranceMs {
			return true
		}
	}
	return false
}

func subdivideRangeEvenly(startMs, endMs, maxChunkMs int64) []SplitRange {
	span := endMs - startMs
	if span <= 0 {
		return nil
	}
	if maxChunkMs <= 0 || span <= maxChunkMs {
		return []SplitRange{{StartMs: startMs, EndMs: endMs}}
	}
	count := int(math.Ceil(float64(span) / float64(maxChunkMs)))
	if count < 1 {
		count = 1
	}
	out := make([]SplitRange, 0, count)
	for i := 0; i < count; i++ {
		s := startMs + (span*int64(i))/int64(count)
		e := startMs + (span*int64(i+1))/int64(count)
		if i == count-1 {
			e = endMs
		}
		if e > s {
			out = append(out, SplitRange{StartMs: s, EndMs: e})
		}
	}
	return out
}

func isSelfContainedLocalVideo(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, _ := f.Read(buf)
	head := bytes.TrimSpace(buf[:n])
	if len(head) == 0 {
		return false
	}
	lower := strings.ToLower(string(head))
	// Reject playlist/manifest/concat text formats that could reference external paths or URLs.
	for _, prefix := range []string{"#extm3u", "ffconcat", "<?xml", "<mpd", "<smil", "http://", "https://", "file:"} {
		if strings.HasPrefix(lower, prefix) {
			return false
		}
	}
	return true
}

// SplitVideoSegments splits a local video into self-contained MP4 segments using ffmpeg.
func SplitVideoSegments(ctx context.Context, srcPath string, outDir string, opts VideoSplitOptions) (*SplitVideoResult, error) {
	if err := ensureRegularFile(srcPath); err != nil {
		return nil, err
	}
	if !isSelfContainedLocalVideo(srcPath) {
		return nil, ErrInvalidMedia
	}
	facts, err := ProbeLocal(ctx, srcPath)
	if err != nil {
		return nil, err
	}
	if !facts.HasVideo || facts.Width <= 0 || facts.Height <= 0 {
		return nil, ErrNoVideoTrack
	}
	durationMs := facts.VideoDurationMs
	if durationMs <= 0 {
		durationMs = facts.DurationMs
	}
	if durationMs <= 0 {
		return nil, ErrInvalidMedia
	}
	cfg := NormalizeVideoSplitOptions(opts)
	if err := ValidateSplitDurationCap(durationMs, cfg); err != nil {
		return nil, err
	}
	ffmpegBin, err := ResolveFFmpeg()
	if err != nil {
		return nil, err
	}
	if !SupportsH264Encode(ffmpegBin) {
		return nil, fmt.Errorf("%w：本机媒体编码器缺少 H.264 视频编码支持", ErrMediaProcessFailed)
	}
	if err := os.MkdirAll(outDir, 0o750); err != nil {
		return nil, fmt.Errorf("%w：创建临时目录失败", ErrMediaProcessFailed)
	}

	var sceneCuts []int64
	if cfg.Mode == "scenes" {
		sceneCuts = detectSplitSceneCuts(ctx, ffmpegBin, srcPath, durationMs, cfg.SceneThreshold)
	}
	ranges := PlanVideoSplitRanges(durationMs, sceneCuts, cfg)
	if len(ranges) == 0 {
		return nil, ErrInvalidMedia
	}

	videoCodecArgs := PreferredH264VideoArgs(ffmpegBin, "veryfast", "22", "6M", "10M")
	segments := make([]SplitVideoSegment, 0, len(ranges))
	for i, r := range ranges {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		segDurMs := r.EndMs - r.StartMs
		if segDurMs <= 0 {
			continue
		}
		fileName := fmt.Sprintf("segment-%02d.mp4", i+1)
		outPath := filepath.Join(outDir, fileName)
		args := []string{
			"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
			"-protocol_whitelist", "file,pipe",
			"-ss", formatFFmpegSeconds(r.StartMs),
			"-i", srcPath,
			"-t", formatFFmpegSeconds(segDurMs),
			"-map", "0:v:0",
			"-map", "0:a:0?",
			"-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
		}
		args = append(args, videoCodecArgs...)
		args = append(args,
			"-c:a", "aac",
			"-b:a", "128k",
			"-movflags", "+faststart",
			outPath,
		)
		cmd := exec.CommandContext(ctx, ffmpegBin, args...)
		HideConsole(cmd)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if runErr := cmd.Run(); runErr != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, classifyFFmpegFailure(stderr.String(), srcPath, outPath)
		}

		info, statErr := os.Stat(outPath)
		if statErr != nil || info.Size() <= 0 {
			return nil, fmt.Errorf("%w：拆段产物缺失（第 %d 段）", ErrMediaProcessFailed, i+1)
		}
		segFacts, probeErr := ProbeLocal(ctx, outPath)
		if probeErr != nil || !segFacts.HasVideo || segFacts.Width <= 0 || segFacts.Height <= 0 || segFacts.DurationMs <= 0 {
			return nil, fmt.Errorf("%w：拆段产物校验失败（第 %d 段）", ErrMediaProcessFailed, i+1)
		}

		segments = append(segments, SplitVideoSegment{
			Index:      i + 1,
			StartMs:    r.StartMs,
			EndMs:      r.EndMs,
			DurationMs: segFacts.DurationMs,
			StartKind:  r.StartKind,
			File: DerivedMediaFile{
				Path:       outPath,
				FileName:   fileName,
				Mime:       "video/mp4",
				Size:       info.Size(),
				Width:      segFacts.Width,
				Height:     segFacts.Height,
				DurationMs: segFacts.DurationMs,
			},
		})
	}

	if len(segments) == 0 {
		return nil, ErrInvalidMedia
	}
	return &SplitVideoResult{
		Segments:    segments,
		SceneCutsMs: sceneCuts,
		DurationMs:  durationMs,
		HasAudio:    facts.HasAudio,
	}, nil
}

func detectSplitSceneCuts(ctx context.Context, ffmpegBin, srcPath string, durationMs int64, threshold float64) []int64 {
	vf := fmt.Sprintf("select='gt(scene,%s)*lt(selected_n,%d)',showinfo",
		strconv.FormatFloat(threshold, 'f', -1, 64),
		maxSplitSceneCuts,
	)
	cmd := exec.CommandContext(ctx, ffmpegBin,
		"-nostdin", "-hide_banner",
		"-protocol_whitelist", "file,pipe",
		"-i", srcPath, "-vf", vf, "-f", "null", "-",
	)
	HideConsole(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return nil
	}
	matches := splitShowinfoPtsTimeRE.FindAllStringSubmatch(string(out), -1)
	cuts := make([]int64, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		sec, parseErr := strconv.ParseFloat(m[1], 64)
		if parseErr != nil || math.IsNaN(sec) || math.IsInf(sec, 0) {
			continue
		}
		ms := int64(math.Round(sec * 1000))
		if ms > 0 && ms < durationMs {
			cuts = append(cuts, ms)
		}
	}
	slices.Sort(cuts)
	return slices.Compact(cuts)
}

func formatFFmpegSeconds(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	return fmt.Sprintf("%.3f", float64(ms)/1000.0)
}
