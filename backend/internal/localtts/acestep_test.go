package localtts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseAceStepDurationSeconds(t *testing.T) {
	cases := map[string]int{
		"":            90,
		"85":          85,
		"80s":         80,
		"时长 120秒":     120,
		"duration=45": 45,
		"3":           10,
		"500":         240,
		"温柔古风":        90,
	}
	for in, want := range cases {
		if got := parseAceStepDurationSeconds(in); got != want {
			t.Fatalf("parseAceStepDurationSeconds(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestAceStepClientFlow(t *testing.T) {
	var sawAuth string
	var sawPayload map[string]any
	fakeMP3 := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), make([]byte, 512)...)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		switch {
		case r.URL.Path == "/config":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"components": []map[string]any{
					{"id": 1, "type": "dropdown", "props": map[string]any{"label": "models", "value": "acestep-v15-xl-turbo"}},
					{"id": 2, "type": "radio", "props": map[string]any{"label": "", "value": "custom"}},
					{"id": 3, "type": "textbox", "props": map[string]any{"label": "Prompt", "value": ""}},
					{"id": 4, "type": "textbox", "props": map[string]any{"label": "Lyrics", "value": ""}},
					{"id": 5, "type": "number", "props": map[string]any{"label": "Audio Duration (seconds)", "value": -1}},
					{"id": 6, "type": "number", "props": map[string]any{"label": "batch size", "value": 2}},
					{"id": 7, "type": "dropdown", "props": map[string]any{"label": "Audio Format", "value": "mp3"}},
					{"id": 8, "type": "checkbox", "props": map[string]any{"label": "Thinking", "value": true}},
					{"id": 9, "type": "state", "props": map[string]any{}},
				},
				"dependencies": []map[string]any{
					{"id": 77, "api_name": "generation_wrapper", "inputs": []int{1, 2, 3, 4, 5, 6, 7, 8, 9}},
				},
			})
		case r.URL.Path == "/gradio_api/queue/join":
			_ = json.NewDecoder(r.Body).Decode(&sawPayload)
			_ = json.NewEncoder(w).Encode(map[string]any{"event_id": "evt1"})
		case r.URL.Path == "/gradio_api/queue/data":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"msg\":\"process_starts\"}\n\n"))
			_, _ = w.Write([]byte("data: {\"msg\":\"process_completed\",\"success\":true,\"output\":{\"data\":[{\"path\":\"/tmp/bgm.mp3\"}]}}\n\n"))
		case strings.HasPrefix(r.URL.Path, "/gradio_api/file="):
			_, _ = w.Write(fakeMP3)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := &AceStepClient{origin: srv.URL}
	if err := client.Check(context.Background(), "hf_test_token"); err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if sawAuth != "Bearer hf_test_token" {
		t.Fatalf("auth header = %q, want Bearer hf_test_token", sawAuth)
	}

	data, mime, err := client.GenerateAceStep(context.Background(), "guzheng, royal court", "时长 75s", "mp3", "hf_test_token", false)
	if err != nil {
		t.Fatalf("GenerateAceStep failed: %v", err)
	}
	if mime != "audio/mpeg" || len(data) != len(fakeMP3) {
		t.Fatalf("unexpected result mime=%q len=%d", mime, len(data))
	}
	arr, _ := sawPayload["data"].([]any)
	if len(arr) != 9 {
		t.Fatalf("expected 9 inputs, got %d", len(arr))
	}
	if arr[4] != float64(75) || arr[5] != float64(1) || arr[7] != false {
		t.Fatalf("unexpected duration/batch/thinking: %v %v %v", arr[4], arr[5], arr[7])
	}
}

func TestAceStepZeroGPUQuotaError(t *testing.T) {
	sse := "data: {\"msg\":\"process_completed\",\"success\":false,\"output\":{\"error\":\"You have exceeded your ZeroGPU quota (180s requested vs. 10s left).\"}}\n\n"
	_, err := readAceStepQueueResult(strings.NewReader(sse))
	if err == nil || !strings.Contains(err.Error(), "Hugging Face Token") {
		t.Fatalf("expected friendly ZeroGPU quota error, got: %v", err)
	}
}
