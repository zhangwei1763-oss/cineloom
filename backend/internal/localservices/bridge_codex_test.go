package localservices

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestCodexExecutablePrefersStandaloneAndHonorsOverride(t *testing.T) {
	home := t.TempDir()
	cli := filepath.Join(home, ".local", "bin", "codex")
	if err := os.MkdirAll(filepath.Dir(cli), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cli, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BEEFTV_CODEX_BIN", "")
	if got := codexExecutable(home); got != cli {
		t.Fatalf("standalone CLI not preferred: %q", got)
	}
	override := filepath.Join(home, "custom-codex")
	if err := os.WriteFile(override, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BEEFTV_CODEX_BIN", override)
	if got := codexExecutable(home); got != override {
		t.Fatalf("explicit CLI override ignored: %q", got)
	}
}

func TestCodexBridgeRequiresVersionedUpgrade(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "local.key"), []byte("test-key"), 0600); err != nil {
		t.Fatal(err)
	}
	version := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" || r.Header.Get("Authorization") != "Bearer test-key" {
			w.WriteHeader(401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "service": "codex-bridge", "bridgeVersion": version})
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	bridge := codexBridge
	bridge.port, err = strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	if bridge.ready(context.Background(), dir) {
		t.Fatal("unversioned legacy bridge must be upgraded")
	}
	version = bridge.version
	if !bridge.ready(context.Background(), dir) {
		t.Fatal("current bridge was not accepted")
	}
}
