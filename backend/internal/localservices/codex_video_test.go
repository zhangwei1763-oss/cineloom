package localservices

import (
	"encoding/json"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/modelcatalog"
)

func TestOriginalVideoRouting(t *testing.T) {
	channel := func(id, url, m string) modelcatalog.AssistantChannel {
		return modelcatalog.AssistantChannel{ID: id, Enabled: true, BaseURL: url, APIKey: "fixture", Models: []string{m},
			ModelProfiles: []modelcatalog.AssistantModelProfile{{Model: m, Capability: "text", Protocol: "chat-completion", InputModalities: []string{"image"}}}}
	}
	s := modelcatalog.AssistantConfigSnapshot{Channels: []modelcatalog.AssistantChannel{
		channel(localCodexChannelID, codexBridge.baseURL(), "gpt-6.3-astra"), channel(antigravityChannelID, antigravityBridge.baseURL(), "gemini-4-neo")}}
	for i, ch := range s.Channels {
		other := s.Channels[1-i]
		s.AssistantModel = other.ID + "::" + other.Models[0]
		s.MediaReviewModel = ch.ID + "::" + ch.Models[0]
		if p, ok := DefaultOriginalVideoModel(s, nil); !ok || p.Model != ch.Models[0] || p.ChannelID != ch.ID {
			t.Fatalf("wrong route %s", s.MediaReviewModel)
		}
		s.Channels[i].Enabled = false
		if _, ok := DefaultOriginalVideoModel(s, nil); ok {
			t.Fatal("disabled channel accepted")
		}
		s.Channels[i] = ch
		s.Channels[i].BaseURL = "https://example.invalid"
		if _, ok := DefaultOriginalVideoModel(s, nil); ok {
			t.Fatal("remote channel accepted")
		}
		s.Channels[i] = ch
	}
	s.MediaReviewModel = ""
	if _, ok := DefaultOriginalVideoModel(s, nil); ok {
		t.Fatal("implicit fallback")
	}
}

func TestCodexVideoEvidence(t *testing.T) {
	good := `{"stage":"overview"}{"result":{"id":"test","reader":"native_video_view","model":"gpt-6.3-astra","observations":"ok","audioWindows":[[0,12]],"windows":[[0,12,12],[1,2,6],[3,4,2]]}}`
	for i, data := range []string{good, strings.Replace(good, "astra", "other", 1), strings.Replace(good, "native_video_view", "read_file", 1), strings.Replace(good, "12,12", "12,0", 1), `{"stage":"analysis"}`, `{"error":"timeout"}`} {
		var stage string
		got, err := readVideoEvents(json.NewDecoder(strings.NewReader(data)), "gpt-6.3-astra", func(s string) { stage = s })
		if i == 0 && (err != nil || stage != "overview" || len(got.FrameWindows) != 3 || len(got.AudioWindows) != 1) {
			t.Fatalf("bad proof %v", err)
		}
		if i > 0 && err == nil {
			t.Fatalf("accepted bad result %d", i)
		}
	}
}
