package localservices

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareAntigravityVideoPassthroughUnderLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "small.mp4")
	if err := os.WriteFile(path, []byte("0000ftypisom123456"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	gotFile, gotSize, cleanup, err := prepareAntigravityVideoWithLimit(context.Background(), f, info.Size(), antigravityReadFileLimitBytes, antigravityTargetReviewBytes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer cleanup()
	if gotFile != f || gotSize != info.Size() {
		t.Fatalf("expected passthrough without transcode, got file=%v size=%d", gotFile, gotSize)
	}
}

func TestComputeAntigravityProxyParams(t *testing.T) {
	short := computeAntigravityProxyParams(20, antigravityTargetReviewBytes)
	if short.videoKbps != 4500 || short.audioKbps != 96 || !strings.Contains(short.scaleFilter, "1080") {
		t.Fatalf("unexpected short params: %+v", short)
	}
	medium := computeAntigravityProxyParams(180, antigravityTargetReviewBytes)
	if medium.videoKbps >= 900 || medium.videoKbps < 350 || !strings.Contains(medium.scaleFilter, "720") {
		t.Fatalf("unexpected medium params: %+v", medium)
	}
	long := computeAntigravityProxyParams(600, antigravityTargetReviewBytes)
	if long.videoKbps < 120 || long.audioKbps > 64 || !strings.Contains(long.scaleFilter, "480") {
		t.Fatalf("unexpected long params: %+v", long)
	}
	fallback := computeAntigravityProxyParams(0, antigravityTargetReviewBytes)
	if fallback.videoKbps <= 0 || fallback.maxRateKbps <= fallback.videoKbps {
		t.Fatalf("unexpected fallback params: %+v", fallback)
	}
}

func TestPrepareAntigravityVideoTranscodesOversizeMP4(t *testing.T) {
	ffmpegBin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not available in PATH")
	}
	t.Setenv("CANVAS_FFMPEG_PATH", ffmpegBin)
	if ffprobeBin, err := exec.LookPath("ffprobe"); err == nil {
		t.Setenv("CANVAS_FFPROBE_PATH", ffprobeBin)
	}

	srcPath := filepath.Join(t.TempDir(), "oversize.mp4")
	// Generate a 2-second 1280x720 noisy MP4 with audio so it is several hundred KB.
	cmd := exec.Command(
		ffmpegBin, "-y", "-v", "error",
		"-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=24:duration=2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "10",
		"-c:a", "aac", "-b:a", "192k",
		srcPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate fixture mp4 failed: %v: %s", err, string(out))
	}
	f, err := os.Open(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	// Force transcode by setting limit below the generated fixture size.
	limit := info.Size() - 1
	target := info.Size() / 2
	if target < 128<<10 {
		target = 128 << 10
	}
	if limit < 200<<10 {
		t.Skipf("fixture too small (%d bytes) to test size reduction", info.Size())
	}

	proxyFile, proxySize, cleanup, err := prepareAntigravityVideoWithLimit(context.Background(), f, info.Size(), limit, target)
	if err != nil {
		t.Fatalf("transcode failed: %v", err)
	}
	proxyPath := proxyFile.Name()
	if proxyFile == f {
		t.Fatal("expected a new proxy file, got original file")
	}
	if proxySize <= 12 || proxySize > limit {
		t.Fatalf("expected proxy size in (12, %d], got %d", limit, proxySize)
	}
	var header [12]byte
	if n, err := proxyFile.ReadAt(header[:], 0); err != nil || n != 12 || string(header[4:8]) != "ftyp" {
		t.Fatalf("proxy is not a valid mp4: n=%d err=%v header=%q", n, err, string(header[:]))
	}
	cleanup()
	if _, err := os.Stat(proxyPath); !os.IsNotExist(err) {
		t.Fatalf("expected proxy temp file %s to be deleted on cleanup", proxyPath)
	}
}
