package protocol

import (
	"fmt"
	"strings"
)

// applyMultimodalTextBodyFields normalizes the Chat-Completions-shaped
// `request.messages` content arrays emitted by manifestRequestValues into the
// native multimodal block schema required by OpenAI Responses, Anthropic
// Messages, and Google Gemini generateContent endpoints.
func applyMultimodalTextBodyFields(manifestID string, spec *RequestSpec, body map[string]any, req GenerationRequest) {
	if req.Capability != CapabilityText {
		return
	}
	id := strings.ToLower(strings.TrimSpace(manifestID))
	path := strings.ToLower(strings.TrimSpace(spec.Path))
	switch {
	case id == "openai-response" || id == "openai-responses" || strings.HasSuffix(path, "/responses"):
		normalizeOpenAIResponsesInput(body)
	case id == "claude-api" || id == "anthropic-messages":
		normalizeAnthropicMessagesInput(body)
	case id == "gemini-generate-content" || id == "google-gemini-generate-content" || id == "vertex-gemini":
		normalizeGeminiContentsInput(body)
	}
}

func normalizeOpenAIResponsesInput(body map[string]any) {
	items, ok := body["input"].([]any)
	if !ok {
		return
	}
	for i, rawMsg := range items {
		msg, ok := rawMsg.(map[string]any)
		if !ok {
			continue
		}
		blocks, ok := msg["content"].([]any)
		if !ok {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(fmt.Sprint(msg["role"])))
		converted := make([]any, 0, len(blocks))
		for _, rawBlock := range blocks {
			block, ok := rawBlock.(map[string]any)
			if !ok {
				converted = append(converted, rawBlock)
				continue
			}
			kind := strings.ToLower(strings.TrimSpace(fmt.Sprint(block["type"])))
			switch kind {
			case "text":
				textType := "input_text"
				if role == "assistant" {
					textType = "output_text"
				}
				converted = append(converted, map[string]any{
					"type": textType,
					"text": block["text"],
				})
			case "image_url":
				url, detail := extractMediaURLAndDetail(block["image_url"])
				if url != "" {
					part := map[string]any{
						"type":      "input_image",
						"image_url": url,
					}
					if detail != "" {
						part["detail"] = detail
					}
					converted = append(converted, part)
				}
			case "video_url":
				url, _ := extractMediaURLAndDetail(block["video_url"])
				if url != "" {
					converted = append(converted, map[string]any{
						"type":      "input_video",
						"video_url": url,
					})
				}
			case "audio_url":
				url, _ := extractMediaURLAndDetail(block["audio_url"])
				if mime, payload, ok := splitDataURL(url); ok {
					converted = append(converted, map[string]any{
						"type": "input_audio",
						"input_audio": map[string]any{
							"data":   payload,
							"format": audioFormatFromMIME(mime),
						},
					})
				}
			default:
				converted = append(converted, block)
			}
		}
		msg["content"] = converted
		items[i] = msg
	}
}

func normalizeAnthropicMessagesInput(body map[string]any) {
	items, ok := body["messages"].([]any)
	if !ok {
		return
	}
	for i, rawMsg := range items {
		msg, ok := rawMsg.(map[string]any)
		if !ok {
			continue
		}
		blocks, ok := msg["content"].([]any)
		if !ok {
			continue
		}
		converted := make([]any, 0, len(blocks))
		for _, rawBlock := range blocks {
			block, ok := rawBlock.(map[string]any)
			if !ok {
				converted = append(converted, rawBlock)
				continue
			}
			kind := strings.ToLower(strings.TrimSpace(fmt.Sprint(block["type"])))
			if kind == "image_url" {
				url, _ := extractMediaURLAndDetail(block["image_url"])
				if url == "" {
					continue
				}
				if mime, payload, ok := splitDataURL(url); ok {
					converted = append(converted, map[string]any{
						"type": "image",
						"source": map[string]any{
							"type":       "base64",
							"media_type": mime,
							"data":       payload,
						},
					})
				} else {
					converted = append(converted, map[string]any{
						"type": "image",
						"source": map[string]any{
							"type": "url",
							"url":  url,
						},
					})
				}
				continue
			}
			converted = append(converted, block)
		}
		msg["content"] = converted
		items[i] = msg
	}
}

func normalizeGeminiContentsInput(body map[string]any) {
	contents, ok := body["contents"].([]any)
	if !ok {
		return
	}
	for i, rawContent := range contents {
		content, ok := rawContent.(map[string]any)
		if !ok {
			continue
		}
		parts, ok := content["parts"].([]any)
		if !ok || len(parts) != 1 {
			continue
		}
		first, ok := parts[0].(map[string]any)
		if !ok {
			continue
		}
		blocks, ok := first["text"].([]any)
		if !ok {
			continue
		}
		converted := make([]any, 0, len(blocks))
		for _, rawBlock := range blocks {
			block, ok := rawBlock.(map[string]any)
			if !ok {
				continue
			}
			kind := strings.ToLower(strings.TrimSpace(fmt.Sprint(block["type"])))
			switch kind {
			case "text":
				converted = append(converted, map[string]any{"text": block["text"]})
			case "image_url", "video_url", "audio_url":
				url, _ := extractMediaURLAndDetail(block[kind])
				if mime, payload, ok := splitDataURL(url); ok {
					converted = append(converted, map[string]any{
						"inlineData": map[string]any{
							"mimeType": mime,
							"data":     payload,
						},
					})
				} else if url != "" {
					converted = append(converted, map[string]any{
						"fileData": map[string]any{
							"fileUri": url,
						},
					})
				}
			}
		}
		if len(converted) > 0 {
			content["parts"] = converted
			contents[i] = content
		}
	}
}

func extractMediaURLAndDetail(raw any) (string, string) {
	switch typed := raw.(type) {
	case string:
		return strings.TrimSpace(typed), ""
	case map[string]any:
		url, _ := typed["url"].(string)
		detail, _ := typed["detail"].(string)
		return strings.TrimSpace(url), strings.TrimSpace(detail)
	default:
		return "", ""
	}
}

func audioFormatFromMIME(mime string) string {
	lower := strings.ToLower(strings.TrimSpace(mime))
	switch {
	case strings.Contains(lower, "wav"):
		return "wav"
	case strings.Contains(lower, "mp3"), strings.Contains(lower, "mpeg"):
		return "mp3"
	case strings.Contains(lower, "ogg"):
		return "ogg"
	case strings.Contains(lower, "flac"):
		return "flac"
	default:
		return "mp3"
	}
}
