package localservices

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"infinite-canvas/backend/internal/workspace"
)

func TestLocalCatalogPreview(t *testing.T) {
	dir := t.TempDir()
	store, err := workspace.NewProviderConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	manager := &Manager{providerConfig: store}
	key := filepath.Join(dir, "test.key")
	if err := os.WriteFile(key, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BEEFTV_CODEX_BRIDGE_KEY_FILE", key)
	t.Setenv("BEEFTV_CODEX_CONFIG_FILE", "")
	t.Setenv("CODEX_HOME", dir)
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[profiles.other]\nmodel='old'"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"data":[{"id":"old"},{"id":"vendor/new","is_default":true},{"id":"vendor/new"}]}`, `{"data":[]}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/models" {
				t.Error(r.URL.Path)
			}
			w.Write([]byte(body))
		}))
		t.Setenv("BEEFTV_CODEX_BRIDGE_URL", srv.URL)
		res, err := manager.LocalBridgeCatalog(context.Background(), "codex")
		srv.Close()
		if body == `{"data":[]}` {
			if err == nil {
				t.Fatal("accepted empty catalog")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		got := res.(*LocalCodexConnectResult)
		if got.DefaultModel != "vendor/new" || len(got.ModelProfiles) != 2 {
			t.Fatal(got)
		}
	}
	loaded, _, err := store.LoadEffectiveModelConfig()
	if err != nil || loaded.Revision != 0 {
		t.Fatalf("preview changed workspace: %v %v", loaded.Revision, err)
	}
}
func TestAntigravityNewProviderIDs(t *testing.T) {
	got, err := antigravityCatalog([]antigravityCatalogEntry{{ID: "o3"}, {ID: "other/new:2"}, {ID: "o3"}, {ID: "x::y"}, {ID: "gemini-pro-orchestrator"}, {ID: "bad id"}})
	if err != nil || !reflect.DeepEqual(got.Models, []string{"o3", "other/new:2"}) {
		t.Fatalf("%v %v", got, err)
	}
}
