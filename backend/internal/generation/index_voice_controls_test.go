package generation

import (
	"context"
	"encoding/json"
	"infinite-canvas/backend/internal/protocol"
	"testing"
)

func TestIndexVoiceControlsWire(t *testing.T) {
	const params = `{"scene":"replica","target":4,"lang":"JA"}`
	for _, name := range []string{"indextts-local-speech", "openai-audio"} {
		body := map[string]any{"input": "example"}
		r, _, err := ProtocolRequestBody(context.Background(), Config{InterfaceType: name, AudioInstructions: params}, protocol.RequestSpec{Body: body})
		if err != nil {
			t.Fatal(err)
		}
		var wire map[string]any
		if err = json.NewDecoder(r).Decode(&wire); err != nil {
			t.Fatal(err)
		}
		if (wire["instructions"] == params) != (name == "indextts-local-speech") || body["instructions"] != nil {
			t.Fatal(wire)
		}
	}
}
