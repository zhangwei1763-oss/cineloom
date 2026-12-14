package localservices

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

func TestManagerAdoptsVerifiedExternalIndexTTSWithoutOwningIt(t *testing.T) {
	dataDir := t.TempDir()
	voicesDir := t.TempDir()
	key, err := resolveOrCreateIndexTTSKey(dataDir)
	if err != nil {
		t.Fatalf("resolve key: %v", err)
	}

	// Legacy workers return all voice IDs; a large library exceeds 16 KiB.
	voices := make([]string, 1218)
	for i := range voices {
		voices[i] = "qwen_voice_sample_" + strconv.Itoa(i)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/health" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":            true,
				"voices_dir":    voicesDir,
				"weights_ready": true,
				"voices":        voices,
				"loaded":        false,
				"loading":       false,
				"device":        "mps",
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	_, portStr, _ := net.SplitHostPort(u.Host)
	port, _ := strconv.Atoi(portStr)

	mgr := New(Options{DataDir: dataDir, VoicesDir: voicesDir})
	if _, err := mgr.UpdateConfig(ConfigPatch{IndexTTS: &ServiceConfigPatch{Port: &port}}); err != nil {
		t.Fatalf("UpdateConfig: %v", err)
	}
	if err := mgr.Start(context.Background(), ServiceIndexTTS); err != nil {
		t.Fatalf("Start adopt: %v", err)
	}
	snap := mgr.Status(context.Background())
	var tts *ServiceStatus
	for i := range snap.Services {
		if snap.Services[i].ID == ServiceIndexTTS {
			tts = &snap.Services[i]
		}
	}
	if tts == nil || tts.State != StateExternal || tts.Owned {
		t.Fatalf("expected external non-owned status, got %+v", tts)
	}
	if tts.VoicesDirSynced == nil || !*tts.VoicesDirSynced {
		t.Fatalf("expected voicesDirSynced=true, got %+v", tts)
	}
	// Stop must refuse to kill an external instance.
	if err := mgr.Stop(ServiceIndexTTS); err == nil {
		t.Fatal("expected error when stopping external process")
	}
}

func TestManagerDetectsUnknownPortConflict(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	mgr := New(Options{DataDir: t.TempDir(), VoicesDir: t.TempDir()})
	if _, err := mgr.UpdateConfig(ConfigPatch{Muse: &ServiceConfigPatch{Port: &port}}); err != nil {
		t.Fatalf("UpdateConfig: %v", err)
	}
	if err := mgr.Start(context.Background(), ServiceMuse); err == nil {
		t.Fatal("expected port_conflict error")
	}
	snap := mgr.Status(context.Background())
	if snap.Services[0].State != StatePortConflict {
		t.Fatalf("expected port_conflict state, got %+v", snap.Services[0])
	}
}
