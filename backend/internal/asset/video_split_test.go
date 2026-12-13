package asset

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"infinite-canvas/backend/internal/mediatools"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"
	"infinite-canvas/backend/internal/transcription"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAlignDialogueToSplitSegments(t *testing.T) {
	segments := []SplitVideoSegmentResource{
		{Index: 1, StartMs: 0, EndMs: 6000, DurationMs: 6000},
		{Index: 2, StartMs: 6000, EndMs: 12000, DurationMs: 6000},
		{Index: 3, StartMs: 12000, EndMs: 18000, DurationMs: 6000},
	}
	transcript := []transcription.Segment{
		{StartMs: 200, EndMs: 2500, Text: "第一句钩子"},
		{StartMs: 2800, EndMs: 5600, Text: "紧接着抛冲突"},
		{StartMs: 5800, EndMs: 9200, Text: "第二段的核心反转"},
		{StartMs: 13000, EndMs: 17000, Text: "最后引导行动"},
	}

	alignDialogueToSplitSegments(segments, transcript)

	if segments[0].Dialogue != "第一句钩子 紧接着抛冲突" {
		t.Fatalf("unexpected segment 1 dialogue: %q", segments[0].Dialogue)
	}
	if len(segments[0].DialogueCues) != 2 || segments[0].DialogueCues[0].StartMs != 200 || segments[0].DialogueCues[1].EndMs != 5600 {
		t.Fatalf("unexpected segment 1 cues: %#v", segments[0].DialogueCues)
	}
	if segments[1].Dialogue != "第二段的核心反转" {
		t.Fatalf("unexpected segment 2 dialogue: %q", segments[1].Dialogue)
	}
	if len(segments[1].DialogueCues) != 1 || segments[1].DialogueCues[0].StartMs != 0 || segments[1].DialogueCues[0].EndMs != 3200 {
		t.Fatalf("unexpected segment 2 cues: %#v", segments[1].DialogueCues)
	}
	if segments[2].Dialogue != "最后引导行动" {
		t.Fatalf("unexpected segment 3 dialogue: %q", segments[2].Dialogue)
	}
	if len(segments[2].DialogueCues) != 1 || segments[2].DialogueCues[0].StartMs != 1000 || segments[2].DialogueCues[0].EndMs != 5000 {
		t.Fatalf("unexpected segment 3 cues: %#v", segments[2].DialogueCues)
	}
}

func TestSplitVideoSegmentsValidation(t *testing.T) {
	svc := &Service{}
	if _, err := svc.SplitVideoSegments(context.Background(), "u1", "r1", SplitVideoSegmentsRequest{Mode: "invalid"}, ""); err == nil {
		t.Fatal("expected error for invalid mode")
	}
	if _, err := svc.SplitVideoSegments(context.Background(), "u1", "r1", SplitVideoSegmentsRequest{SegmentSeconds: 2}, ""); err == nil {
		t.Fatal("expected error for segmentSeconds < 4")
	}
	if _, err := svc.SplitVideoSegments(context.Background(), "u1", "r1", SplitVideoSegmentsRequest{MaxSegments: 99}, ""); err == nil {
		t.Fatal("expected error for maxSegments > 12")
	}
}

func TestSplitVideoSegmentsWithOpeningFrames(t *testing.T) {
	ffmpegBin, err := mediatools.ResolveFFmpeg()
	if err != nil {
		t.Skip("native ffmpeg unavailable")
	}
	if _, err := mediatools.ResolveFFprobe(); err != nil {
		t.Skip("native ffprobe unavailable")
	}

	dataDir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dataDir, "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Resource{}, &model.UserDailyUploadUsage{}, &model.UserUploadReservation{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	repo := repository.New(db)
	svc := NewService(Dependencies{
		Repository:   NewRepository(repo),
		Blobs:        NewFileStore(dataDir),
		Lifecycle:    nopLifecycle{},
		LocalStorage: true,
		DataDir:      dataDir,
	})

	srcPath := filepath.Join(t.TempDir(), "source.mp4")
	args := []string{
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "color=c=navy:s=160x120:r=12:d=10",
		"-an",
	}
	args = append(args, mediatools.PreferredH264VideoArgs(ffmpegBin, "ultrafast", "28", "800k", "1200k")...)
	args = append(args, srcPath)
	if out, runErr := exec.Command(ffmpegBin, args...).CombinedOutput(); runErr != nil {
		t.Fatalf("create source video: %v (%s)", runErr, string(out))
	}
	data, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	uploaded, _, err := svc.Store("u1", "video", "source.mp4", "video/mp4", int64(len(data)), 160, 120, 10000, bytes.NewReader(data), nil)
	if err != nil {
		t.Fatalf("store source video: %v", err)
	}

	includeOpening := true
	includeStoryboards := true
	includeTranscript := false
	res, err := svc.SplitVideoSegments(context.Background(), "u1", uploaded.ID, SplitVideoSegmentsRequest{
		Mode:                 "fixed",
		SegmentSeconds:       5,
		MaxSegments:          4,
		IncludeTranscript:    &includeTranscript,
		IncludeOpeningFrames: &includeOpening,
		IncludeStoryboards:   &includeStoryboards,
	}, "split-idem-1")
	if err != nil {
		t.Fatalf("SplitVideoSegments with opening frames failed: %v", err)
	}
	if len(res.Segments) != 2 {
		t.Fatalf("expected 2 segments, got %d", len(res.Segments))
	}
	for i, seg := range res.Segments {
		if seg.Resource.ID == "" || seg.Resource.Status != model.ResourceStatusReady {
			t.Fatalf("segment %d resource not ready: %+v", i, seg.Resource)
		}
		if seg.OpeningFrame == nil || seg.OpeningFrame.Resource.ID == "" || seg.OpeningFrame.Resource.Status != model.ResourceStatusReady {
			t.Fatalf("segment %d missing ready opening frame: %+v", i, seg.OpeningFrame)
		}
		if seg.StoryboardSheet == nil || seg.StoryboardSheet.Resource.ID == "" || seg.StoryboardSheet.Resource.Status != model.ResourceStatusReady {
			t.Fatalf("segment %d missing ready storyboard sheet: %+v", i, seg.StoryboardSheet)
		}
		if seg.StoryboardSheet.Resource.MimeType != "image/jpeg" || seg.StoryboardSheet.Resource.Width <= 0 || seg.StoryboardSheet.Resource.Height <= 0 {
			t.Fatalf("segment %d unexpected storyboard sheet metadata: %+v", i, seg.StoryboardSheet.Resource)
		}
		if i == 0 && seg.StartKind != "start" {
			t.Fatalf("segment 0 expected start kind 'start', got %q", seg.StartKind)
		}
		if i > 0 && seg.StartKind != "duration_split" {
			t.Fatalf("segment %d expected start kind 'duration_split', got %q", i, seg.StartKind)
		}
	}
}
