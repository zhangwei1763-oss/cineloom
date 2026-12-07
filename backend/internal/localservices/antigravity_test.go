package localservices

import (
	"reflect"
	"testing"

	"infinite-canvas/backend/internal/workspace"
)

func TestSaveAntigravityChannelPreservesDefaultsAndOnlyAdvertisesImages(t *testing.T) {
	store, err := workspace.NewProviderConfig(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveLocalModelConfigRevision([]byte(`{
	  "assistantModel":"local-codex::gpt-fixture",
	  "mediaReviewModel":"video-catalog::review-fixture",
	  "channels":[
	    {"id":"local-codex","baseUrl":"http://127.0.0.1:18624/v1","apiKey":"codex-key","models":["gpt-fixture"],"modelProfiles":[{"model":"gpt-fixture","capability":"text","protocol":"chat-completion"}]},
	    {"id":"video-catalog","baseUrl":"https://example.invalid/v1","apiKey":"fixture","models":["review-fixture"],"modelProfiles":[{"model":"review-fixture","capability":"text","protocol":"chat-completion","inputModalities":["video","audio"]}]}
	  ]
	}`), 0); err != nil {
		t.Fatal(err)
	}
	manager := &Manager{providerConfig: store}
	models := []antigravityCatalogEntry{
		{ID: "gemini-4-hydrogen-low", DisplayName: "Hydrogen", InputModalities: []string{"image", "video", "audio"}},
		{ID: "claude-sonnet-5-5-low", DisplayName: "Sonnet", InputModalities: []string{"image"}},
	}
	for i := 0; i < 2; i++ {
		res, err := manager.saveAntigravityChannel(antigravityBridge.baseURL(), "local-key", models)
		if err != nil {
			t.Fatal(err)
		}
		if res.AlreadyConnected != (i != 0) || !reflect.DeepEqual(res.ImageReviewModels, []string{"gemini-4-hydrogen-low"}) {
			t.Fatalf("unexpected connection: %+v", res)
		}
	}
	loaded, _, err := store.LoadEffectiveModelConfig()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Config["assistantModel"] != "local-codex::gpt-fixture" || loaded.Config["mediaReviewModel"] != "video-catalog::review-fixture" {
		t.Fatalf("existing default models changed")
	}
	found := 0
	for _, value := range loaded.Config["channels"].([]any) {
		row := value.(map[string]any)
		if row["id"] != "local-antigravity" {
			continue
		}
		found++
		for _, item := range row["modelProfiles"].([]any) {
			profile := item.(map[string]any)
			inputs, _ := profile["inputModalities"].([]any)
			if profile["model"] == "gemini-4-hydrogen-low" && !reflect.DeepEqual(inputs, []any{"image"}) {
				t.Fatalf("invalid visual capability: %v", inputs)
			}
			if profile["model"] == "claude-sonnet-5-5-low" && len(inputs) != 0 {
				t.Fatalf("Claude should not be advertised for this review route: %v", inputs)
			}
		}
	}
	if found != 1 {
		t.Fatalf("expected a single Antigravity channel; got %d", found)
	}
}
