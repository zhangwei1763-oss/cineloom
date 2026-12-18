package desktopupdate

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCineLoomVerifiedCacheRestart(t *testing.T) {
	ctx := context.Background()
	pub, priv, err := GenerateTestKey()
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("test archive bytes")
	srv := signedFeedServer(t, priv, testPayload("v1.6.0", "darwin-arm64", "", "", 0, "notes"), body)
	e := testEngine(t, pub, srv, "v1.5.0", "darwin-arm64")
	if _, err = e.CheckForUpdate(ctx); err != nil {
		t.Fatal(err)
	}
	e.locate = func() (Target, error) {
		return Target{Platform: "darwin-arm64", Path: "/private/tmp/AppTranslocation/demo/d/CineLoom.app"}, nil
	}
	e.preflight = e.checkInstallDirectory
	if s, err := e.DownloadUpdate(ctx); err == nil || s.Error != TranslocationNotice {
		t.Fatal(s, err)
	}
	if files, _ := os.ReadDir(e.stagingRoot); len(files) != 0 {
		t.Fatal(files)
	}
	parent := t.TempDir()
	e.locate = func() (Target, error) {
		return Target{Platform: "darwin-arm64", Path: filepath.Join(parent, "CineLoom.app")}, nil
	}
	if _, err = e.DownloadUpdate(ctx); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(parent); len(files) != 0 {
		t.Fatal("preflight left files")
	}
	path := e.staged.archive
	again := testEngine(t, pub, srv, "v1.5.0", "darwin-arm64")
	again.stagingRoot = e.stagingRoot
	if _, err = again.CheckForUpdate(ctx); err != nil {
		t.Fatal(err)
	}
	srv.Close()
	if s, err := again.DownloadUpdate(ctx); err != nil || s.Status != StatusReady || again.staged.archive != path {
		t.Fatal(s, err)
	}
	body[0] ^= 1
	if err = os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	if again.findCached(ctx, again.verified, DeltaArtifact{}, Target{}, false) != nil {
		t.Fatal("accepted corrupt archive")
	}
}

func TestCineLoomCleanupScope(t *testing.T) {
	e := NewWithOptions(Options{StagingRoot: t.TempDir(), CurrentVersion: "v1.3.0-beta.3"})
	for _, name := range []string{"v1.3.0-beta.2-123", "v1.3.0-beta.3-123", "v1.3.0-beta.3-234", "v1.3.0-beta.4-123", "v1.2.0-123", "downloads", "v1.3.0-beta.3-456"} {
		dir := filepath.Join(e.stagingRoot, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "update.zip"), []byte("file"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(e.stagingRoot, "v1.3.0-beta.3-456", "backup"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	e.cleanInstalledArchives()
	for _, name := range []string{"v1.3.0-beta.2-123", "v1.3.0-beta.3-123", "v1.3.0-beta.3-234"} {
		if _, err := os.Stat(filepath.Join(e.stagingRoot, name)); !os.IsNotExist(err) {
			t.Fatal(name)
		}
	}
	for _, name := range []string{"v1.3.0-beta.4-123", "v1.2.0-123", "downloads", "v1.3.0-beta.3-456"} {
		if _, err := os.Stat(filepath.Join(e.stagingRoot, name, "update.zip")); err != nil {
			t.Fatal(name, err)
		}
	}
}
