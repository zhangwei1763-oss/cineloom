package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func TestBuildFilePickerFilters(t *testing.T) {
	t.Run("empty or wildcard accept yields all-files filter", func(t *testing.T) {
		for _, accept := range []string{"", "  ", "*/*"} {
			filters := buildFilePickerFilters(accept)
			if len(filters) != 1 || filters[0].Pattern != "*.*" {
				t.Fatalf("accept=%q filters = %+v, want single *.*", accept, filters)
			}
		}
	})

	t.Run("video wildcard builds semicolon-separated Windows filter plus fallback", func(t *testing.T) {
		filters := buildFilePickerFilters("video/*")
		if len(filters) != 2 {
			t.Fatalf("filters len = %d, want 2: %+v", len(filters), filters)
		}
		if !strings.Contains(filters[0].Pattern, "*.mp4") || !strings.Contains(filters[0].Pattern, ";") {
			t.Fatalf("video filter pattern = %q", filters[0].Pattern)
		}
		if filters[1].Pattern != "*.*" {
			t.Fatalf("fallback filter = %+v", filters[1])
		}
	})

	t.Run("mixed accept deduplicates extensions cleanly", func(t *testing.T) {
		accept := "image/png, .PNG, video/mp4, .mp4, audio/mpeg, .mp3, unknown/mime"
		filters := buildFilePickerFilters(accept)
		if len(filters) != 2 {
			t.Fatalf("filters = %+v", filters)
		}
		if filters[0].Pattern != "*.png;*.mp4;*.mp3" {
			t.Fatalf("deduplicated pattern = %q, want *.png;*.mp4;*.mp3", filters[0].Pattern)
		}
	})
}

func TestPickLocalFilesAndServeLifecycle(t *testing.T) {
	dir := t.TempDir()
	mp4Path := filepath.Join(dir, "sample.mp4")
	pngPath := filepath.Join(dir, "frame.png")
	if err := os.WriteFile(mp4Path, []byte("fake-mp4-payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pngPath, []byte("\x89PNG\r\n\x1a\npayload"), 0o600); err != nil {
		t.Fatal(err)
	}

	app := newDesktopApp(t.TempDir())
	app.wailsCtx = context.Background()
	handler := desktopAssetHandler{app: app}

	// Single file pick + single-use stream + 2nd GET consumed
	var seenOpts wailsruntime.OpenDialogOptions
	app.chooseOpenFile = func(_ context.Context, opts wailsruntime.OpenDialogOptions) (string, error) {
		seenOpts = opts
		return mp4Path, nil
	}
	res, err := app.PickLocalFiles(DesktopFilePickerOptions{Title: "上传原视频", Accept: "video/*"})
	if err != nil {
		t.Fatalf("PickLocalFiles single error: %v", err)
	}
	if res.Cancelled || len(res.Files) != 1 {
		t.Fatalf("unexpected single result: %+v", res)
	}
	if seenOpts.Title != "上传原视频" || len(seenOpts.Filters) != 2 {
		t.Fatalf("unexpected dialog opts: %+v", seenOpts)
	}
	fileMeta := res.Files[0]
	if fileMeta.Name != "sample.mp4" || fileMeta.MimeType != "video/mp4" || fileMeta.Size != int64(len("fake-mp4-payload")) {
		t.Fatalf("unexpected file meta: %+v", fileMeta)
	}

	// Untrusted origin must be rejected without consuming token
	untrustedReq := httptest.NewRequest(http.MethodGet, "/__desktop/picked-file/"+fileMeta.Token, nil)
	untrustedReq.Header.Set("Sec-Fetch-Site", "cross-site")
	untrustedRec := httptest.NewRecorder()
	handler.ServeHTTP(untrustedRec, untrustedReq)
	if untrustedRec.Code != http.StatusForbidden {
		t.Fatalf("cross-site status = %d, want 403", untrustedRec.Code)
	}

	// HEAD must not consume token
	headReq := httptest.NewRequest(http.MethodHead, "/__desktop/picked-file/"+fileMeta.Token, nil)
	headReq.Header.Set("Sec-Fetch-Site", "same-origin")
	headRec := httptest.NewRecorder()
	handler.ServeHTTP(headRec, headReq)
	if headRec.Code != http.StatusOK {
		t.Fatalf("HEAD status = %d, want 200", headRec.Code)
	}

	// Trusted GET returns exact bytes and consumes single-use token
	getReq := httptest.NewRequest(http.MethodGet, "/__desktop/picked-file/"+fileMeta.Token, nil)
	getReq.Header.Set("Sec-Fetch-Site", "same-origin")
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK || getRec.Body.String() != "fake-mp4-payload" {
		t.Fatalf("GET = %d body=%q", getRec.Code, getRec.Body.String())
	}
	if getRec.Header().Get("Cache-Control") != "no-store" || getRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unexpected headers: %v", getRec.Header())
	}

	secondReq := httptest.NewRequest(http.MethodGet, "/__desktop/picked-file/"+fileMeta.Token, nil)
	secondReq.Header.Set("Sec-Fetch-Site", "same-origin")
	secondRec := httptest.NewRecorder()
	handler.ServeHTTP(secondRec, secondReq)
	if secondRec.Code != http.StatusNotFound {
		t.Fatalf("second GET status = %d, want 404 after single-use", secondRec.Code)
	}

	// Multi-file pick
	app.chooseOpenFiles = func(_ context.Context, opts wailsruntime.OpenDialogOptions) ([]string, error) {
		return []string{mp4Path, pngPath}, nil
	}
	multiRes, err := app.PickLocalFiles(DesktopFilePickerOptions{Multiple: true, Accept: "image/*,video/*"})
	if err != nil || multiRes.Cancelled || len(multiRes.Files) != 2 {
		t.Fatalf("multi result = %+v, err = %v", multiRes, err)
	}

	// stop() invalidates remaining tokens
	_ = app.stop(context.Background())
	afterStopReq := httptest.NewRequest(http.MethodGet, "/__desktop/picked-file/"+multiRes.Files[0].Token, nil)
	afterStopReq.Header.Set("Sec-Fetch-Site", "same-origin")
	afterStopRec := httptest.NewRecorder()
	handler.ServeHTTP(afterStopRec, afterStopReq)
	if afterStopRec.Code != http.StatusNotFound {
		t.Fatalf("GET after stop = %d, want 404", afterStopRec.Code)
	}
}

func TestPickLocalFilesCancelNonRegularAndReentrancy(t *testing.T) {
	dir := t.TempDir()
	app := newDesktopApp(t.TempDir())
	app.wailsCtx = context.Background()

	app.chooseOpenFile = func(context.Context, wailsruntime.OpenDialogOptions) (string, error) {
		return "   ", nil
	}
	res, err := app.PickLocalFiles(DesktopFilePickerOptions{})
	if err != nil || !res.Cancelled {
		t.Fatalf("cancel = %+v, err=%v", res, err)
	}

	app.chooseOpenFile = func(context.Context, wailsruntime.OpenDialogOptions) (string, error) {
		return dir, nil
	}
	if _, err := app.PickLocalFiles(DesktopFilePickerOptions{}); err == nil {
		t.Fatal("expected error for directory selection")
	}

	// Re-entrant call while first dialog is open returns Cancelled=true immediately
	entered := make(chan struct{})
	release := make(chan struct{})
	app.chooseOpenFile = func(context.Context, wailsruntime.OpenDialogOptions) (string, error) {
		close(entered)
		<-release
		return "", nil
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = app.PickLocalFiles(DesktopFilePickerOptions{})
	}()
	<-entered
	reentrantRes, err := app.PickLocalFiles(DesktopFilePickerOptions{})
	close(release)
	wg.Wait()
	if err != nil || !reentrantRes.Cancelled {
		t.Fatalf("reentrant call = %+v, err=%v", reentrantRes, err)
	}
}

func TestPickLocalFilesExpiryAndMaxCap(t *testing.T) {
	dir := t.TempDir()
	fPath := filepath.Join(dir, "tiny.txt")
	if err := os.WriteFile(fPath, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	app := newDesktopApp(t.TempDir())
	app.wailsCtx = context.Background()
	app.pickedFileNow = func() time.Time { return now }
	app.chooseOpenFile = func(context.Context, wailsruntime.OpenDialogOptions) (string, error) { return fPath, nil }

	first, err := app.PickLocalFiles(DesktopFilePickerOptions{})
	if err != nil || len(first.Files) != 1 {
		t.Fatalf("first pick failed: %+v, %v", first, err)
	}

	// Expire first token
	now = now.Add(pickedFileTokenTTL + time.Second)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/__desktop/picked-file/"+first.Files[0].Token, nil)
	desktopAssetHandler{app: app}.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expired token status = %d, want 404", rec.Code)
	}

	// Enforce cap
	for i := 0; i < maxPickedFileTokens+10; i++ {
		now = now.Add(time.Millisecond)
		if _, err := app.PickLocalFiles(DesktopFilePickerOptions{}); err != nil {
			t.Fatalf("pick %d failed: %v", i, err)
		}
	}
	app.pickedFilesMu.Lock()
	count := len(app.pickedFileTokens)
	app.pickedFilesMu.Unlock()
	if count > maxPickedFileTokens {
		t.Fatalf("pickedFileTokens len = %d, exceeds max %d", count, maxPickedFileTokens)
	}
}
