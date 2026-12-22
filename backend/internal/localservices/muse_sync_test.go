package localservices

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncBundledMuseSourceUpgradesAndPreservesUserData(t *testing.T) {
	dir := t.TempDir()
	// Seed an older v1.6.14 install with user accounts and a venv python.
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".venv", "Scripts"), 0o700); err != nil {
		t.Fatal(err)
	}
	accountsPath := filepath.Join(dir, "data", "accounts.json")
	venvPy := filepath.Join(dir, ".venv", "Scripts", "python.exe")
	_ = os.WriteFile(accountsPath, []byte(`{"accounts":[{"id":"keep-me"}]}`), 0o600)
	_ = os.WriteFile(venvPy, []byte("fake-python"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "version.json"), []byte(`{"version":"1.6.14"}`), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "app.py"), []byte("# old app"), 0o600)

	updated, oldVer, newVer, err := syncBundledMuseSource(dir)
	if err != nil {
		t.Fatalf("syncBundledMuseSource failed: %v", err)
	}
	if !updated || oldVer != "1.6.14" || newVer != "1.6.18" {
		t.Fatalf("unexpected sync result: updated=%v old=%q new=%q", updated, oldVer, newVer)
	}
	// User data and venv must remain intact.
	if got, _ := os.ReadFile(accountsPath); !strings.Contains(string(got), "keep-me") {
		t.Fatalf("accounts.json was modified or deleted: %q", string(got))
	}
	if got, _ := os.ReadFile(venvPy); string(got) != "fake-python" {
		t.Fatalf(".venv python was modified: %q", string(got))
	}
	// Upgraded app.py must contain CineLoom's role-aware route.
	if appRaw, _ := os.ReadFile(filepath.Join(dir, "app.py")); !strings.Contains(string(appRaw), "/v1/videos/role-aware") {
		t.Fatalf("upgraded app.py missing /v1/videos/role-aware")
	}

	// Second call is a no-op.
	updated2, _, _, err := syncBundledMuseSource(dir)
	if err != nil || updated2 {
		t.Fatalf("expected second sync to be no-op, got updated=%v err=%v", updated2, err)
	}

	// If upstream upgrade strips role-aware while keeping version 1.6.17, sync self-heals.
	_ = os.WriteFile(filepath.Join(dir, "app.py"), []byte("# upstream app without role-aware"), 0o600)
	updated3, _, _, err := syncBundledMuseSource(dir)
	if err != nil || !updated3 {
		t.Fatalf("expected self-heal when role-aware is missing, got updated=%v err=%v", updated3, err)
	}
}
