package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCLBackgroundPreference(t *testing.T) {
	dir := t.TempDir()
	app := newDesktopApp(dir)
	ctx := context.Background()
	hidden := false
	app.hideWindowFn = func(context.Context, bool) { hidden = true }
	if !app.BackgroundOnClose() || !app.beforeClose(ctx) || !hidden {
		t.Fatal("expected hide-to-background by default")
	}
	app.markExplicitQuit()
	if app.beforeClose(ctx) {
		t.Fatal("explicit quit prevented")
	}
	if err := app.SetBackgroundOnClose(false); err != nil || newDesktopApp(dir).BackgroundOnClose() {
		t.Fatal(err)
	}
	app = newDesktopApp(dir)
	if app.beforeClose(ctx) {
		t.Fatal("unexpected hide after opt-out")
	}
	if err := app.SetBackgroundOnClose(true); err != nil || !newDesktopApp(dir).BackgroundOnClose() {
		t.Fatal(err)
	}
}
func TestCLCacheReview(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	makeFile := func(name string, age time.Duration) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("abc"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
		return p
	}
	old := makeFile("cache/previews/x/poster-v1.jpg", 48*time.Hour)
	protected := []string{makeFile("resources/poster-v1.jpg", 48*time.Hour), makeFile("cache/previews/preview-new.jpg", time.Hour), makeFile("cache/previews/other.wav", 48*time.Hour), makeFile("cache/tmp/reference-generation-123", 48*time.Hour)}
	if err := os.Symlink(filepath.Join(dir, "resources"), filepath.Join(dir, "cache/previews/escape")); err != nil {
		t.Log(err)
	}
	idle := func() error { return nil }
	scan, err := reviewCache(dir, "preview", "", now, idle)
	if err != nil || scan.Count != 1 || scan.Bytes != 3 {
		t.Fatal(scan, err)
	}
	if _, e := reviewCache(dir, "preview", scan.Digest, now, func() error { return errors.New("busy") }); e == nil {
		t.Fatal("busy")
	}
	if _, e := reviewCache(dir, "preview", "stale", now, idle); e == nil {
		t.Fatal("stale")
	}
	if _, e := reviewCache(dir, "../resources", "", now, idle); e == nil {
		t.Fatal("bad kind")
	}
	if _, e := os.Stat(old); e != nil {
		t.Fatal(e)
	}
	if _, e := reviewCache(dir, "preview", scan.Digest, now, idle); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(old); !os.IsNotExist(e) {
		t.Fatal("old preview left")
	}
	for _, file := range protected {
		if _, e := os.Stat(file); e != nil {
			t.Fatal(e)
		}
	}
}
