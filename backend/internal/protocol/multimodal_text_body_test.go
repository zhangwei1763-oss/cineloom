package protocol

import (
	"context"
	"testing"
)

func TestOfficialResponsesBuildCreateConvertsMultimodalBlocks(t *testing.T) {
	adapter := officialPackageAdapter(t, "openai-responses.beeftv-plugin", "openai-response")
	spec, err := adapter.BuildCreate(context.Background(), RequestContext{
		Request: GenerationRequest{
			Capability:   CapabilityText,
			Model:        "gpt-5.4",
			Instructions: "分析九宫格分镜",
			Prompt:       "请拆解角色动作与对白归属",
			Images: []MediaReference{
				{DataURL: "data:image/jpeg;base64,AAAA"},
				{DataURL: "data:image/jpeg;base64,BBBB"},
			},
		},
	})
	if err != nil {
		t.Fatalf("BuildCreate failed: %v", err)
	}
	body, ok := spec.Body.(map[string]any)
	if !ok {
		t.Fatalf("expected map body, got %T", spec.Body)
	}
	input, ok := body["input"].([]any)
	if !ok || len(input) != 1 {
		t.Fatalf("expected 1 input message, got %#v", body["input"])
	}
	msg, ok := input[0].(map[string]any)
	if !ok {
		t.Fatalf("expected message map, got %T", input[0])
	}
	content, ok := msg["content"].([]any)
	if !ok || len(content) != 3 {
		t.Fatalf("expected 3 content parts, got %#v", msg["content"])
	}
	p0, _ := content[0].(map[string]any)
	if p0["type"] != "input_text" || p0["text"] != "请拆解角色动作与对白归属" {
		t.Fatalf("expected input_text part, got %#v", p0)
	}
	p1, _ := content[1].(map[string]any)
	if p1["type"] != "input_image" || p1["image_url"] != "data:image/jpeg;base64,AAAA" {
		t.Fatalf("expected input_image string url, got %#v", p1)
	}
	p2, _ := content[2].(map[string]any)
	if p2["type"] != "input_image" || p2["image_url"] != "data:image/jpeg;base64,BBBB" {
		t.Fatalf("expected second input_image string url, got %#v", p2)
	}
}

func TestOfficialAnthropicBuildCreateConvertsMultimodalImages(t *testing.T) {
	adapter := officialPackageAdapter(t, "anthropic-messages.beeftv-plugin", "claude-api")
	spec, err := adapter.BuildCreate(context.Background(), RequestContext{
		Request: GenerationRequest{
			Capability: CapabilityText,
			Model:      "claude-sonnet-4-5",
			Prompt:     "看图说话",
			Images: []MediaReference{
				{DataURL: "data:image/jpeg;base64,CCCC"},
			},
		},
	})
	if err != nil {
		t.Fatalf("BuildCreate failed: %v", err)
	}
	body, _ := spec.Body.(map[string]any)
	messages, _ := body["messages"].([]any)
	msg, _ := messages[0].(map[string]any)
	content, _ := msg["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("expected 2 content parts, got %#v", content)
	}
	img, _ := content[1].(map[string]any)
	source, _ := img["source"].(map[string]any)
	if img["type"] != "image" || source["type"] != "base64" || source["media_type"] != "image/jpeg" || source["data"] != "CCCC" {
		t.Fatalf("unexpected anthropic image block: %#v", img)
	}
}

func TestOfficialGeminiBuildCreateConvertsMultimodalImages(t *testing.T) {
	adapter := officialPackageAdapter(t, "google-gemini-generate-content.beeftv-plugin", "gemini-generate-content")
	spec, err := adapter.BuildCreate(context.Background(), RequestContext{
		Request: GenerationRequest{
			Capability: CapabilityText,
			Model:      "gemini-2.5-pro",
			Prompt:     "看图说话",
			Images: []MediaReference{
				{DataURL: "data:image/jpeg;base64,DDDD"},
			},
		},
	})
	if err != nil {
		t.Fatalf("BuildCreate failed: %v", err)
	}
	body, _ := spec.Body.(map[string]any)
	contents, _ := body["contents"].([]any)
	first, _ := contents[0].(map[string]any)
	parts, _ := first["parts"].([]any)
	if len(parts) != 2 {
		t.Fatalf("expected 2 gemini parts, got %#v", parts)
	}
	p0, _ := parts[0].(map[string]any)
	p1, _ := parts[1].(map[string]any)
	inline, _ := p1["inlineData"].(map[string]any)
	if p0["text"] != "看图说话" || inline["mimeType"] != "image/jpeg" || inline["data"] != "DDDD" {
		t.Fatalf("unexpected gemini parts: %#v", parts)
	}
}
