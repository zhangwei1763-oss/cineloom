package localservices

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLoadIndexTTSManifestsValid(t *testing.T) {
	rt, weights, err := loadIndexTTSManifests()
	if err != nil {
		t.Fatalf("loadIndexTTSManifests failed: %v", err)
	}
	for _, key := range []string{"darwin/arm64", "linux/amd64", "windows/amd64", "engine"} {
		art, ok := rt[key]
		if !ok {
			t.Fatalf("missing runtime manifest key %q", key)
		}
		if art.URL == "" || len(art.SHA256) != 64 || art.Size <= 0 {
			t.Fatalf("invalid runtime manifest entry %q: %+v", key, art)
		}
	}
	if len(weights) < 10 {
		t.Fatalf("expected >= 10 weight entries, got %d", len(weights))
	}
	for _, w := range weights {
		if w.Path == "" || w.URL == "" || len(w.SHA256) != 64 || w.Size <= 0 {
			t.Fatalf("invalid weight entry: %+v", w)
		}
		if _, err := safeJoinUnder(t.TempDir(), w.Path); err != nil {
			t.Fatalf("unsafe weight path %q: %v", w.Path, err)
		}
	}
}

func TestSafeJoinUnderRejectsTraversal(t *testing.T) {
	base := t.TempDir()
	for _, bad := range []string{"", ".", "../evil", "a/../../evil", "/etc/passwd"} {
		if _, err := safeJoinUnder(base, bad); err == nil {
			t.Fatalf("expected safeJoinUnder(%q) to fail", bad)
		}
	}
	got, err := safeJoinUnder(base, "hf_cache/bigvgan/config.json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := filepath.Join(base, "hf_cache", "bigvgan", "config.json")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDownloadAndVerifyFallbackAndSkip(t *testing.T) {
	payload := []byte("indextts-test-weight-bytes")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	var primaryHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mirror" {
			http.Error(w, "mirror unavailable", http.StatusBadGateway)
			return
		}
		primaryHits++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	mgr := New(Options{DataDir: t.TempDir()})
	dst := filepath.Join(t.TempDir(), "config.yaml")
	spec := indexttsArtifact{
		Mirror: srv.URL + "/mirror",
		URL:    srv.URL + "/primary",
		SHA256: hexSum,
		Size:   int64(len(payload)),
	}
	if err := mgr.downloadAndVerify(context.Background(), srv.Client(), spec, dst, nil); err != nil {
		t.Fatalf("downloadAndVerify failed: %v", err)
	}
	if primaryHits != 1 {
		t.Fatalf("expected 1 primary hit, got %d", primaryHits)
	}
	// Second call should verify existing file and skip network.
	if err := mgr.downloadAndVerify(context.Background(), srv.Client(), spec, dst, nil); err != nil {
		t.Fatalf("second downloadAndVerify failed: %v", err)
	}
	if primaryHits != 1 {
		t.Fatalf("expected cached file skip with 1 total hit, got %d", primaryHits)
	}
}

func TestExtractUVAndZipStripRoot(t *testing.T) {
	tmp := t.TempDir()
	whlPath := filepath.Join(tmp, "uv.whl")
	f, err := os.Create(whlPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	binName := "uv"
	if runtime.GOOS == "windows" {
		binName = "uv.exe"
	}
	w, err := zw.Create("uv-0.11.2.data/scripts/" + binName)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("fake-uv-binary"))
	_ = zw.Close()
	_ = f.Close()

	dstBin := filepath.Join(tmp, "bin", binName)
	_ = os.MkdirAll(filepath.Dir(dstBin), 0o755)
	if err := extractUVFromWheel(whlPath, dstBin); err != nil {
		t.Fatalf("extractUVFromWheel failed: %v", err)
	}
	got, err := os.ReadFile(dstBin)
	if err != nil || string(got) != "fake-uv-binary" {
		t.Fatalf("unexpected extracted uv content: %q, err=%v", string(got), err)
	}

	engZip := filepath.Join(tmp, "engine.zip")
	ef, err := os.Create(engZip)
	if err != nil {
		t.Fatal(err)
	}
	ezw := zip.NewWriter(ef)
	ew, _ := ezw.Create("index-tts-abc123/pyproject.toml")
	_, _ = ew.Write([]byte("[project]\nname='indextts'\n"))
	_ = ezw.Close()
	_ = ef.Close()

	engDir := filepath.Join(tmp, "engine")
	if err := extractZipStripRoot(engZip, engDir); err != nil {
		t.Fatalf("extractZipStripRoot failed: %v", err)
	}
	if !isFile(filepath.Join(engDir, "pyproject.toml")) {
		t.Fatalf("expected pyproject.toml extracted into engine root")
	}
}
