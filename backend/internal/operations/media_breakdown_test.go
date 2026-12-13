package operations

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/mediatools"
	"infinite-canvas/backend/internal/transcription"
)

func TestBuildBreakdownShotsAndAlignment(t *testing.T) {
	shots := BuildBreakdownShots(18000, []int64{3000, 3200, 9500, 14000}, 10)
	if len(shots) < 3 || len(shots) > 10 {
		t.Fatalf("unexpected shot count: %d (%+v)", len(shots), shots)
	}
	if shots[0].StartMs != 0 || shots[len(shots)-1].EndMs != 18000 {
		t.Fatalf("shots do not cover [0, 18000]: %+v", shots)
	}
	for i, shot := range shots {
		if shot.Index != i+1 {
			t.Fatalf("shot %d has bad index %d", i, shot.Index)
		}
		if shot.EndMs <= shot.StartMs || shot.DurationMs != shot.EndMs-shot.StartMs {
			t.Fatalf("invalid shot duration: %+v", shot)
		}
		if len(shot.SampleTimesMs) != 3 {
			t.Fatalf("expected 3 sample timestamps, got %+v", shot.SampleTimesMs)
		}
		if shot.SuggestedMaxChars <= 0 {
			t.Fatalf("expected positive SuggestedMaxChars, got %+v", shot)
		}
	}

	aligned := AlignTranscriptToShots(shots, []transcription.Segment{
		{StartMs: 200, EndMs: 2800, Text: "三秒教你省一半预算"},
		{StartMs: 4000, EndMs: 8500, Text: "很多人第一步就做错了"},
		{StartMs: 14500, EndMs: 17500, Text: "赶紧点赞收藏试试看"},
	})
	if !strings.Contains(aligned[0].Dialogue, "三秒教你省一半预算") {
		t.Fatalf("first shot missing hook dialogue: %+v", aligned[0])
	}
	if aligned[0].SpeechChars < 8 {
		t.Fatalf("expected speechChars >= 8, got %d", aligned[0].SpeechChars)
	}
	if !strings.Contains(aligned[len(aligned)-1].Dialogue, "赶紧点赞收藏试试看") {
		t.Fatalf("last shot missing CTA dialogue: %+v", aligned[len(aligned)-1])
	}
}

func TestMediaBreakdownEndToEndWithLocalWhisper(t *testing.T) {
	ffmpegBin, err := mediatools.ResolveFFmpeg()
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := mediatools.ResolveFFprobe(); err != nil {
		t.Skip("ffprobe not installed")
	}

	// Generate a tiny 6-second synthetic MP4 with a scene cut at 3s and a sine audio track.
	tmpDir := t.TempDir()
	videoPath := filepath.Join(tmpDir, "sample.mp4")
	cmd := exec.CommandContext(context.Background(), ffmpegBin,
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "color=c=red:s=320x180:d=3,format=yuv420p",
		"-f", "lavfi", "-i", "color=c=blue:s=320x180:d=3,format=yuv420p",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=6",
		"-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0[v]",
		"-map", "[v]", "-map", "2:a",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-shortest",
		videoPath,
	)
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		t.Fatalf("generate synthetic video: %v (%s)", runErr, string(out))
	}
	videoBytes, err := os.ReadFile(videoPath)
	if err != nil {
		t.Fatal(err)
	}

	var gotAuth string
	whisperSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/inference" {
			http.NotFound(w, r)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"language": "zh",
			"segments": []map[string]any{
				{"start": 0.2, "end": 2.6, "text": "前两秒先抛痛点"},
				{"start": 3.2, "end": 5.6, "text": "接着展示最终效果"},
			},
		})
	}))
	defer whisperSrv.Close()

	transcription.SetDefaultLocalWhisperResolver(func() (string, string) {
		return whisperSrv.URL, "test-local-secret"
	})
	defer transcription.SetDefaultLocalWhisperResolver(nil)

	d := &mediaDomain{owner: "owner", data: videoBytes, mimeType: "video/mp4"}
	raw, err := json.Marshal(mediaBreakdownArgs{
		CanvasID: "canvas",
		NodeID:   "node",
	})
	if err != nil {
		t.Fatal(err)
	}
	resAny, err := runMediaBreakdown(&Context{
		Context: context.Background(),
		UserID:  "owner",
		Domain:  d,
		Caller:  Caller{Kind: CallerAssistant},
	}, raw)
	if err != nil {
		t.Fatalf("media.breakdown failed: %v", err)
	}
	res, ok := resAny.(MediaBreakdownResult)
	if !ok {
		t.Fatalf("unexpected result type: %T", resAny)
	}
	if gotAuth != "Bearer test-local-secret" {
		t.Fatalf("expected Bearer auth header to local whisper, got %q", gotAuth)
	}
	if !res.TranscriptAvailable || res.Language != "zh" {
		t.Fatalf("expected transcript available in zh, got %+v", res)
	}
	if !strings.Contains(res.FullTranscript, "前两秒先抛痛点") || !strings.Contains(res.FullTranscript, "接着展示最终效果") {
		t.Fatalf("unexpected full transcript: %q", res.FullTranscript)
	}
	if len(res.Shots) < 1 {
		t.Fatalf("expected at least 1 shot, got %+v", res.Shots)
	}
	if len(res.Content) == 0 || res.Content[0].Type != "image" || res.Content[0].MimeType != "image/jpeg" {
		t.Fatalf("expected JPEG contact sheet part, got %+v", res.Content)
	}
	if !res.ContactSheetComplete || len(res.ContactSheets) == 0 || len(res.ContactSheets[0].ShotIndices) == 0 {
		t.Fatalf("expected complete contact sheet metadata, got complete=%v sheets=%+v", res.ContactSheetComplete, res.ContactSheets)
	}
}
