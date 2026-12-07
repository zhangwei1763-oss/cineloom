package localservices

import (
	"testing"

	"infinite-canvas/backend/internal/modelcatalog"
)

func TestDefaultAntigravityVideoRequiresExplicitMultimodalSelection(t *testing.T) {
	model := "gemini-4-hydrogen-medium"
	ch := modelcatalog.AssistantChannel{ID: antigravityChannelID, Enabled: true, BaseURL: antigravityBridge.baseURL(),
		APIKey: "local-fixture", Models: []string{model, "claude-fixture"},
		ModelProfiles: []modelcatalog.AssistantModelProfile{
			{Model: model, Capability: "text", Protocol: "chat-completion", InputModalities: []string{"image"}},
			{Model: "claude-fixture", Capability: "text", Protocol: "chat-completion", InputModalities: []string{"image"}},
		},
	}
	snapshot := modelcatalog.AssistantConfigSnapshot{AssistantModel: antigravityChannelID + "::" + model,
		Channels: []modelcatalog.AssistantChannel{ch}}
	for _, selection := range []string{"", model, "external::" + model, antigravityChannelID + "::claude-fixture"} {
		snapshot.MediaReviewModel = selection
		if _, ok := DefaultAntigravityVideoModel(snapshot, nil); ok {
			t.Fatalf("enabled without a valid default multimodal selection: %q", selection)
		}
	}
	snapshot.AssistantModel = "another-channel::assistant"
	snapshot.MediaReviewModel = antigravityChannelID + "::" + model
	if provider, ok := DefaultAntigravityVideoModel(snapshot, nil); !ok || provider.Model != model {
		t.Fatalf("explicit local default not resolved: %q, %t", provider.Model, ok)
	}
	snapshot.Channels[0].BaseURL = "https://example.invalid/v1"
	if _, ok := DefaultAntigravityVideoModel(snapshot, nil); ok {
		t.Fatal("non-local address accepted under local channel ID")
	}
}
