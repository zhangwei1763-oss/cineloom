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

	catalog := []map[string]any{{"id": "gpt-6.1-sol"}, {"id": "gpt-6.2-sol"}}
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
			"data":   catalog,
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

	// Reconnecting refreshes a changed catalog without resetting the chosen model.
	catalog = append(catalog, map[string]any{"id": "new-cli-model"})
	res2, err := mgr.ConnectLocalCodex(context.Background())
	if err != nil {
		t.Fatalf("second ConnectLocalCodex failed: %v", err)
	}
	if len(res2.Models) != 3 || res2.Models[2] != "new-cli-model" {
		t.Fatalf("catalog was not refreshed: %+v", res2.Models)
	}
	if !res2.AlreadyConnected {
		t.Fatal("expected AlreadyConnected=true on second connect")
	}
	stored2, _, err := store.LoadEffectiveModelConfig()
	if err != nil {
		t.Fatal(err)
	}
	if stored2.Config["assistantModel"] != stored.Config["assistantModel"] {
		t.Fatal("refresh changed the selected assistant model")
	}
	channels, _ := stored2.Config["channels"].([]any)
	localCodexCount := 0
	for _, item := range channels {
		if ch, ok := item.(map[string]any); ok && ch["id"] == localCodexChannelID {
			localCodexCount++
			models, _ := ch["models"].([]any)
			if len(models) != 3 || models[2] != "new-cli-model" {
				t.Fatalf("saved catalog was not refreshed: %v", ch["models"])
			}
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

func TestConnectLocalCodexPreservesMultimodalCapabilitiesAndSelection(t *testing.T) {
	tmp := t.TempDir()
	key := filepath.Join(tmp, "local.key")
	if err := os.WriteFile(key, []byte("test-key"), 0600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
			{"id": "vision-fixture", "display_name": "Vision Fixture", "input_modalities": []string{"text", "image"}},
			{"id": "text-fixture"},
		}})
	}))
	defer srv.Close()
	t.Setenv("BEEFTV_CODEX_BRIDGE_URL", srv.URL)
	t.Setenv("BEEFTV_CODEX_BRIDGE_KEY_FILE", key)
	store, err := workspace.NewProviderConfig(filepath.Join(tmp, "data"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveLocalModelConfigRevision([]byte(`{"mediaReviewModel":"other::chosen"}`), 0); err != nil {
		t.Fatal(err)
	}
	mgr := &Manager{providerConfig: store}
	for i := 0; i < 2; i++ {
		if _, err := mgr.ConnectLocalCodex(context.Background()); err != nil {
			t.Fatal(err)
		}
		saved, _, err := store.LoadEffectiveModelConfig()
		if err != nil {
			t.Fatal(err)
		}
		if saved.Config["mediaReviewModel"] != "other::chosen" {
			t.Fatal("existing multimodal selection changed")
		}
		channels := saved.Config["channels"].([]any)
		var profiles []any
		for _, ch := range channels {
			c := ch.(map[string]any)
			if c["id"] == localCodexChannelID {
				profiles = c["modelProfiles"].([]any)
			}
		}
		if len(profiles) != 2 {
			t.Fatalf("unexpected profiles: %v", profiles)
		}
		vision := profiles[0].(map[string]any)
		inputs, _ := vision["inputModalities"].([]any)
		if len(inputs) != 2 || inputs[1] != "image" || vision["displayName"] != "Vision Fixture" {
			t.Fatalf("vision metadata lost: %v", vision)
		}
		plain := profiles[1].(map[string]any)
		if _, ok := plain["inputModalities"]; ok {
			t.Fatal("invented input capabilities for plain model")
		}
	}
}
