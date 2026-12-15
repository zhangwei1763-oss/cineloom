package localtts

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestVoxFlow(t *testing.T) {
	s, e := New(Options{VoxEnabled: func() bool { return true }, DataDir: t.TempDir()})
	if e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(s.dir, "demo.wav")
	if e = os.WriteFile(p, makePCM16WAV(4, 24000), 0600); e != nil {
		t.Fatal(e)
	}
	var calls, downloads, uploads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case api + "/info":
			var params []map[string]string
			for _, n := range strings.Fields("text_input control_instruction reference_wav_path_input use_prompt_text prompt_text_input cfg_value_input do_normalize denoise") {
				params = append(params, map[string]string{"parameter_name": n})
			}
			json.NewEncoder(w).Encode(map[string]any{"named_endpoints": map[string]any{"/generate": map[string]any{"parameters": params}}})
		case api + "/upload":
			uploads.Add(1)
			f, _, e := r.FormFile("files")
			if e != nil {
				t.Error(e)
			} else {
				f.Close()
			}
			fmt.Fprint(w, `["/tmp/ref.wav"]`)
		case api + "/call/generate":
			var payload struct{ Data []any }
			json.NewDecoder(r.Body).Decode(&payload)
			a := payload.Data
			n := calls.Add(1)
			if len(a) != 8 || a[3] != (n > 2) || (n <= 2 && a[4] != "") || (n > 2 && a[4] != "原文") {
				t.Errorf("payload %v", a)
			}
			fmt.Fprintf(w, `{"event_id":"job%d"}`, n)
		case api + "/call/generate/job3":
			fmt.Fprint(w, "event: error\ndata: null\n\n")
		case api + "/file=/tmp/out.wav":
			if downloads.Add(1) == 2 {
				w.WriteHeader(503)
				return
			}
			w.Write(makePCM16WAV(1, 24000))
		default:
			if !strings.HasPrefix(r.URL.Path, api+"/call/generate/") {
				t.Error(r.URL.Path)
			}
			fmt.Fprint(w, "event: heartbeat\ndata: null\n\nevent: complete\ndata: [{\"url\":\"/gradio_api/file=/tmp/out.wav\"}]\n\n")
		}
	}))
	defer srv.Close()
	run := func(precise bool) ([]byte, error) {
		return s.clone(context.Background(), voxAPI{srv.URL}, "demo", strings.Repeat("甲", 159)+"。乙", precise, "1")
	}
	// Voices are cloud-authorized by default; revoking blocks cloud use until re-authorized.
	if e = s.SetVox("demo", "", false); e != nil {
		t.Fatal(e)
	}
	if _, e := run(false); e == nil {
		t.Fatal("revoked should be unauthorized")
	}
	if e = s.SetVox("demo", "", true); e != nil {
		t.Fatal(e)
	}
	if _, e := run(true); e == nil || uploads.Load() != 0 {
		t.Fatal("missing transcript")
	}
	if e = s.SetVox("demo", "原文", true); e != nil {
		t.Fatal(e)
	}
	if _, e := run(false); e == nil || calls.Load() != 2 {
		t.Fatalf("missing download error %v calls %d", e, calls.Load())
	}
	b, e := run(false)
	if e != nil || len(b) != 96044 || calls.Load() != 2 || uploads.Load() != 1 {
		t.Fatalf("resume %v %d %d", e, len(b), calls.Load())
	}
	if _, e = run(true); e != nil || calls.Load() != 5 {
		t.Fatalf("retry %v %d", e, calls.Load())
	}
	if e = os.WriteFile(p, makePCM16WAV(5, 24000), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = run(false); e == nil {
		t.Fatal("changed voice")
	}
	if e = s.SetVox("demo", "", false); e != nil {
		t.Fatal(e)
	}
	if _, e = run(false); e == nil {
		t.Fatal("revoked")
	}
}

func TestVoxQueueCancellation(t *testing.T) {
	s, e := New(Options{DataDir: t.TempDir()})
	if e != nil {
		t.Fatal(e)
	}
	voxSlot <- struct{}{}
	defer func() { <-voxSlot }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = s.CloneVox(ctx, "demo", "文案", false, "1"); e != context.Canceled {
		t.Fatalf("queued task was not cancelled: %v", e)
	}
}
func TestVoxDisabled(t *testing.T) {
	s, e := New(Options{DataDir: t.TempDir(), VoxEnabled: func() bool { return false }})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.CloneVox(context.Background(), "demo", "文案", false, "1"); e == nil || !strings.Contains(e.Error(), "启用") {
		t.Fatalf("missing opt-in: %v", e)
	}
}
