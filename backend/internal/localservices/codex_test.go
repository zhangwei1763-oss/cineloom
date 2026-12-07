package localservices

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"infinite-canvas/backend/internal/workspace"
)

func TestConnectLocalCodexUpsertsChannelAndDefault(t *testing.T) {
	tmp := t.TempDir()
	keyPath := filepath.Join(tmp, "local.key")
	if err := os.WriteFile(keyPath, []byte("codex-secret-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	codexCfgPath := filepath.Join(tmp, "config.toml")
	if err := os.WriteFile(codexCfgPath, []byte("model = \"gpt-6.2-sol\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data": []map[string]any{
				{"id": "gpt-6.1-sol"},
				{"id": "gpt-6.2-sol"},
			},
		})
	}))
	defer srv.Close()

	t.Setenv("BEEFTV_CODEX_BRIDGE_KEY_FILE", keyPath)
	t.Setenv("BEEFTV_CODEX_BRIDGE_URL", srv.URL)
	t.Setenv("BEEFTV_CODEX_CONFIG_FILE", codexCfgPath)

	store, err := workspace.NewProviderConfig(filepath.Join(tmp, "data"))
	if err != nil {
		t.Fatal(err)
	}
	mgr := &Manager{providerConfig: store}

	res, err := mgr.ConnectLocalCodex(context.Background())
	if err != nil {
		t.Fatalf("ConnectLocalCodex failed: %v", err)
	}
	if seenAuth != "Bearer codex-secret-token" {
		t.Fatalf("unexpected auth header: %q", seenAuth)
	}
	if res.ChannelID != localCodexChannelID || res.DefaultModel != "gpt-6.2-sol" || len(res.Models) != 2 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.AlreadyConnected {
		t.Fatal("expected AlreadyConnected=false on first connect")
	}

	stored, _, err := store.LoadEffectiveModelConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got := stored.Config["assistantModel"]; got != "local-codex::gpt-6.2-sol" {
		t.Fatalf("expected assistantModel local-codex::gpt-6.2-sol, got %v", got)
	}

	// Second call updates in-place without duplicating channel.
	res2, err := mgr.ConnectLocalCodex(context.Background())
	if err != nil {
		t.Fatalf("second ConnectLocalCodex failed: %v", err)
	}
	if !res2.AlreadyConnected {
		t.Fatal("expected AlreadyConnected=true on second connect")
	}
	stored2, _, err := store.LoadEffectiveModelConfig()
	if err != nil {
		t.Fatal(err)
	}
	channels, _ := stored2.Config["channels"].([]any)
	localCodexCount := 0
	for _, item := range channels {
		if ch, ok := item.(map[string]any); ok && ch["id"] == localCodexChannelID {
			localCodexCount++
		}
	}
	if localCodexCount != 1 {
		t.Fatalf("expected 1 local-codex channel after upsert, got %d", localCodexCount)
	}
}

func TestConnectLocalCodexMissingKeyFailsCleanly(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("BEEFTV_CODEX_BRIDGE_KEY_FILE", filepath.Join(tmp, "missing.key"))
	store, err := workspace.NewProviderConfig(filepath.Join(tmp, "data"))
	if err != nil {
		t.Fatal(err)
	}
	mgr := &Manager{providerConfig: store}
	if _, err := mgr.ConnectLocalCodex(context.Background()); err == nil {
		t.Fatal("expected error when local.key is missing")
	}
}
