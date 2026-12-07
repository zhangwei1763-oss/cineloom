package mediatools

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPlanVideoSplitRanges(t *testing.T) {
	// Fixed mode: 24s video with 8s target -> 3 clean segments, each <= 10s.
	fixed := PlanVideoSplitRanges(24000, nil, VideoSplitOptions{Mode: "fixed", SegmentSeconds: 8, MaxSegments: 10})
	if len(fixed) != 3 {
		t.Fatalf("expected 3 fixed segments, got %d (%+v)", len(fixed), fixed)
	}
	if fixed[0].StartMs != 0 || fixed[len(fixed)-1].EndMs != 24000 {
		t.Fatalf("fixed segments do not span [0,24000]: %+v", fixed)
	}
	for _, r := range fixed {
		if r.EndMs-r.StartMs > 10000 {
			t.Fatalf("fixed segment exceeds 10s: %+v", r)
		}
	}
	if fixed[0].StartKind != "start" || fixed[1].StartKind != "duration_split" || fixed[2].StartKind != "duration_split" {
		t.Fatalf("fixed StartKind mismatch: %+v", fixed)
	}

	// Scenes mode distinguishes true scene_cut vs duration_split on long shots.
	mixed := PlanVideoSplitRanges(24000, []int64{16000}, VideoSplitOptions{
		Mode:           "scenes",
		SegmentSeconds: 8,
		MaxSegments:    6,
	})
	if len(mixed) != 3 {
		t.Fatalf("expected 3 mixed segments (8s+8s split, then scene_cut at 16s), got %+v", mixed)
	}
	if mixed[0].StartKind != "start" || mixed[1].StartKind != "duration_split" || mixed[2].StartKind != "scene_cut" {
		t.Fatalf("unexpected mixed StartKinds: %+v", mixed)
	}

	// Scenes mode: merges micro-shots, keeps contiguity, and NEVER exceeds 10s.
	scenes := PlanVideoSplitRanges(21000, []int64{2500, 5000, 12000, 14000, 20000}, VideoSplitOptions{
		Mode:           "scenes",
		SegmentSeconds: 8,
		MaxSegments:    6,
	})
	if len(scenes) < 2 || len(scenes) > 6 {
		t.Fatalf("unexpected scenes segment count: %d (%+v)", len(scenes), scenes)
	}
	if scenes[0].StartMs != 0 || scenes[len(scenes)-1].EndMs != 21000 {
		t.Fatalf("scenes segments do not span [0,21000]: %+v", scenes)
	}
	for i, r := range scenes {
		if r.EndMs-r.StartMs > 10000 {
			t.Fatalf("scene segment %d exceeds 10s: %+v", i, r)
		}
		if i > 0 && r.StartMs != scenes[i-1].EndMs {
			t.Fatalf("non-contiguous ranges at %d: %+v", i, scenes)
		}
	}

	// Oversized input (90s with maxSegments=4 -> max coverable 40s) must be rejected upfront.
	if err := ValidateSplitDurationCap(90000, VideoSplitOptions{Mode: "fixed", SegmentSeconds: 6, MaxSegments: 4}); !errors.Is(err, ErrSplitDurationExceedsCap) {
		t.Fatalf("expected ErrSplitDurationExceedsCap, got %v", err)
	}
	if got := PlanVideoSplitRanges(90000, nil, VideoSplitOptions{Mode: "fixed", SegmentSeconds: 6, MaxSegments: 4}); got != nil {
		t.Fatalf("expected nil ranges when exceeding cap, got %+v", got)
	}

	// Edge case: 36s video with maxSegments=4 -> each segment strictly <= 10s.
	tight := PlanVideoSplitRanges(36000, []int64{4000, 8000, 12000, 16000, 20000, 24000, 28000, 32000}, VideoSplitOptions{
		Mode:           "scenes",
		SegmentSeconds: 6,
		MaxSegments:    4,
	})
	if len(tight) == 0 || len(tight) > 4 {
		t.Fatalf("expected 1..4 tight segments, got %d (%+v)", len(tight), tight)
	}
	for _, r := range tight {
		if r.EndMs-r.StartMs > 10000 {
			t.Fatalf("tight segment exceeds 10s: %+v", r)
		}
	}
}

func TestSplitVideoSegmentsEndToEnd(t *testing.T) {
	ffmpegBin, err := ResolveFFmpeg()
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := ResolveFFprobe(); err != nil {
		t.Skip("ffprobe not installed")
	}

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.mp4")
	srcArgs := []string{
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "color=c=red:s=320x180:d=5,format=yuv420p",
		"-f", "lavfi", "-i", "color=c=green:s=320x180:d=5,format=yuv420p",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=10",
		"-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0[v]",
		"-map", "[v]", "-map", "2:a",
	}
	srcArgs = append(srcArgs, PreferredH264VideoArgs(ffmpegBin, "ultrafast", "28", "800k", "1200k")...)
	srcArgs = append(srcArgs, "-c:a", "aac", "-shortest", srcPath)
	cmd := exec.CommandContext(context.Background(), ffmpegBin, srcArgs...)
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		t.Fatalf("generate source mp4: %v (%s)", runErr, string(out))
	}

	outDir := filepath.Join(tmpDir, "out")
	res, err := SplitVideoSegments(context.Background(), srcPath, outDir, VideoSplitOptions{
		Mode:           "fixed",
		SegmentSeconds: 5,
		MaxSegments:    4,
	})
	if err != nil {
		t.Fatalf("SplitVideoSegments failed: %v", err)
	}
	if len(res.Segments) != 2 {
		t.Fatalf("expected 2 segments for 10s/5s, got %d", len(res.Segments))
	}
	if !res.HasAudio {
		t.Fatal("expected HasAudio=true")
	}
	for _, seg := range res.Segments {
		info, statErr := os.Stat(seg.File.Path)
		if statErr != nil || info.Size() <= 0 {
			t.Fatalf("missing or empty output segment %+v", seg)
		}
		if seg.File.Width != 320 || seg.File.Height != 180 {
			t.Fatalf("unexpected segment dimensions: %dx%d", seg.File.Width, seg.File.Height)
		}
		if seg.DurationMs <= 0 || seg.DurationMs > 10500 {
			t.Fatalf("unexpected segment durationMs: %d", seg.DurationMs)
		}
		frameDir := filepath.Join(tmpDir, "frames", seg.File.FileName)
		frames, frameErr := ExtractVideoFrames(context.Background(), seg.File.Path, frameDir, "", []int64{200})
		if frameErr != nil || frames == nil || len(frames.Frames) != 1 {
			t.Fatalf("ExtractVideoFrames on split segment failed: %v (%+v)", frameErr, frames)
		}
	}
}

func TestSplitVideoSegmentsSilentAndOddDimensions(t *testing.T) {
	ffmpegBin, err := ResolveFFmpeg()
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := ResolveFFprobe(); err != nil {
		t.Skip("ffprobe not installed")
	}

	tmpDir := t.TempDir()
	// Odd dimensions (321x181) encoded via png in .mov (supported by both LGPL and GPL ffmpeg) + no audio track.
	srcPath := filepath.Join(tmpDir, "odd_silent.mov")
	cmd := exec.CommandContext(context.Background(), ffmpegBin,
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "color=c=blue:s=321x181:d=8:r=10",
		"-an",
		"-c:v", "png",
		srcPath,
	)
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		t.Fatalf("generate odd silent mp4: %v (%s)", runErr, string(out))
	}

	outDir := filepath.Join(tmpDir, "out_odd")
	res, err := SplitVideoSegments(context.Background(), srcPath, outDir, VideoSplitOptions{
		Mode:           "fixed",
		SegmentSeconds: 4,
		MaxSegments:    4,
	})
	if err != nil {
		t.Fatalf("SplitVideoSegments failed on odd silent video: %v", err)
	}
	if res.HasAudio {
		t.Fatal("expected HasAudio=false for silent video")
	}
	if len(res.Segments) != 2 {
		t.Fatalf("expected 2 segments, got %d", len(res.Segments))
	}
	for _, seg := range res.Segments {
		if seg.File.Width%2 != 0 || seg.File.Height%2 != 0 {
			t.Fatalf("expected even dimensions after scale, got %dx%d", seg.File.Width, seg.File.Height)
		}
	}

	// Reject non-self-contained playlist disguised as .mp4.
	fakePath := filepath.Join(tmpDir, "evil.mp4")
	if err := os.WriteFile(fakePath, []byte("#EXTM3U\n#EXT-X-VERSION:3\nhttp://127.0.0.1/secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := SplitVideoSegments(context.Background(), fakePath, filepath.Join(tmpDir, "evil_out"), VideoSplitOptions{}); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("expected ErrInvalidMedia for playlist input, got %v", err)
	}
}
