package app_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"infinite-canvas/backend/internal/agentops"
	"infinite-canvas/backend/internal/app"
)

// Opt-in live acceptance against the installed local Antigravity bridge.
// Only a synthetic test MP4 is supplied; the normal workspace is never changed.
func TestLiveAntigravitySelectedOriginalMP4(t *testing.T) {
	file := os.Getenv("CINELOOM_TEST_ORIGINAL_MP4")
	if file == "" {
		t.Skip("set CINELOOM_TEST_ORIGINAL_MP4 to a synthetic MP4 to use the real signed-in bridge")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "CineLoom-Antigravity-Bridge", "local.key"))
	if err != nil {
		t.Fatal(err)
	}
	h := newTurnOperations(t)
	resource, err := h.s.UploadLocalResourceFile("local", "original.mp4", int64(len(data)), "video", 320, 192, 6000, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	doc := h.document(t)
	doc["nodes"] = []any{map[string]any{"id": "video-original", "type": "video", "title": "Original MP4 evidence",
		"metadata": map[string]any{"status": "success", "storageKey": "resource:" + resource.ID}}}
	encoded, _ := json.Marshal(doc)
	if _, err := h.s.UpsertUserCanvasProject("local", encoded); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.BeginAssistantTurn("local", "c", "abcd3210", app.AssistantTurnInput{SelectedNodeIDs: []string{"video-original"}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 94*time.Second)
	defer cancel()
	request := agentops.Request{
		Context: ctx, UserID: "local", Op: "media.review_original", TurnID: "abcd3210", TurnCanvasID: "c",
		Params: json.RawMessage(`{"canvasId":"c","nodeId":"video-original","question":"按时间写出画面三种主色，再把音轨里五个数字合写成连续数字（不加空格或标点）；不要猜。"}`),
		Caller: agentops.AssistantCaller(&agentops.AssistantScope{CanvasID: "c", PermissionMode: "canvas"}, false),
	}
	channel := map[string]any{"id": "local-antigravity", "enabled": true, "apiKey": strings.TrimSpace(string(key)), "baseUrl": "http://127.0.0.1:18625/v1",
		"models": []string{"gemini-4-hydrogen-medium"}, "modelProfiles": []any{map[string]any{
			"model": "gemini-4-hydrogen-medium", "capability": "text", "protocol": "chat-completion", "inputModalities": []string{"image"},
		}},
	}
	config := map[string]any{"assistantModel": "local-antigravity::gemini-4-hydrogen-medium", "channels": []any{channel}}
	put := func() {
		t.Helper()
		raw, _ := json.Marshal(config)
		if err := h.s.SaveLocalModelConfig(raw); err != nil {
			t.Fatal(err)
		}
	}
	put()
	if h.s.OriginalVideoReviewEnabled() {
		t.Fatal("assistant selector alone enabled video review")
	}
	if _, err := h.r.Execute(request); err == nil || agentops.AsError(err).Reason != "media_original_not_configured" {
		t.Fatalf("wrong route without configured default: %v", err)
	}

	config["mediaReviewModel"] = "local-antigravity::gemini-4-hydrogen-medium"
	put()
	if !h.s.OriginalVideoReviewEnabled() {
		t.Fatal("local multimodal default did not enable original video review")
	}
	result, err := h.r.Execute(request)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(result.Result)
	sha := sha256.Sum256(data)
	var got struct {
		SHA256 string `json:"mediaSHA256"`
		Audio  bool   `json:"hasAudio"`
		Kind   string `json:"evidenceKind"`
		Review struct {
			Text string `json:"observations"`
		} `json:"review"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.SHA256 != hex.EncodeToString(sha[:]) || !got.Audio || got.Kind != "original_mp4_read_file" || got.Review.Text == "" {
		t.Fatalf("wrong result: %s", raw)
	}
	if digits := os.Getenv("CINELOOM_TEST_ORIGINAL_MP4_DIGITS"); digits != "" && !strings.Contains(got.Review.Text, digits) {
		t.Fatalf("model did not report the spoken challenge: %s", got.Review.Text)
	}
	t.Logf("selected canvas original was read unchanged: %s", got.Review.Text)
}
