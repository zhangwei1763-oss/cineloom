package transcription

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveLocalWhisperEnvAndResolverPriority(t *testing.T) {
	t.Setenv("CANVAS_WHISPER_BASE_URL", "")
	SetDefaultLocalWhisperResolver(nil)
	defer SetDefaultLocalWhisperResolver(nil)

	if url, key := ResolveLocalWhisper(); url != "" || key != "" {
		t.Fatalf("expected empty without env or resolver, got %q %q", url, key)
	}

	SetDefaultLocalWhisperResolver(func() (string, string) {
		return "http://127.0.0.1:18631/", "local-token"
	})
	if url, key := ResolveLocalWhisper(); url != "http://127.0.0.1:18631" || key != "local-token" {
		t.Fatalf("expected resolver endpoint, got %q %q", url, key)
	}
	if !LocalWhisperConfigured() {
		t.Fatal("expected LocalWhisperConfigured to be true when resolver returns URL")
	}

	t.Setenv("CANVAS_WHISPER_BASE_URL", "http://127.0.0.1:19999/")
	if url, key := ResolveLocalWhisper(); url != "http://127.0.0.1:19999" || key != "" {
		t.Fatalf("expected env override to take priority, got %q %q", url, key)
	}
}

func TestLocalClientSendsBearerToken(t *testing.T) {
	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"language": "zh",
			"segments": []map[string]any{
				{"start": 0.0, "end": 1.2, "text": "你好世界"},
			},
		})
	}))
	defer srv.Close()

	wavPath := filepath.Join(t.TempDir(), "test.wav")
	if err := os.WriteFile(wavPath, []byte("RIFF0000WAVEfmt "), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := NewLocalClient(srv.URL, "secret-key-123").Transcribe(context.Background(), wavPath, "zh")
	if err != nil {
		t.Fatalf("local transcribe failed: %v", err)
	}
	if seenAuth != "Bearer secret-key-123" {
		t.Fatalf("expected Bearer auth header, got %q", seenAuth)
	}
	if len(res.Segments) != 1 || res.Segments[0].Text != "你好世界" {
		t.Fatalf("unexpected segments: %+v", res.Segments)
	}
}
