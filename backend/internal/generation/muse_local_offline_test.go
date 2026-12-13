package generation

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"infinite-canvas/backend/internal/protocol"
)

func TestMuseLocalOfflineDuringGeneration(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	pkg, err := protocol.ParsePluginPackageDir(filepath.Join("..", "..", "..", "plugin-packages", "beeftv-plugin-muse-local"))
	if err != nil {
		t.Fatal(err)
	}
	adapters, err := protocol.LoadInstalledProviders(pkg.ManifestRaw)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := protocol.NewRegistry(adapters...)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"image", "video"} {
		t.Run(mode, func(t *testing.T) {
			adapter, ok := reg.Resolve("muse-local-" + mode)
			if !ok {
				t.Fatal("missing Muse adapter")
			}
			socket, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			base := "http://" + socket.Addr().String()
			socket.Close()
			input := Input{Mode: mode, Prompt: "test", Config: Config{BaseURL: base, InterfaceType: "muse-local-" + mode, Model: "test", APIKey: "test"}}
			_, err = RunProtocolAdapterTask(context.Background(), input, adapter)
			if f := ClassifyTaskFailure(err); f.Category != CategoryRequestNotSent || f.BlocksManualRetry() || !strings.Contains(f.UserMessage(), museRestartHint) {
				t.Fatalf("create: %v (%+v)", err, f)
			}
			resumed := WithRuntime(context.Background(), Runtime{Call: CallMeta{ProviderRequestID: "task_saved"}})
			pollPolicy := DeclarativeProtocolPollPolicy(mode)
			pollPolicy.InitialDelay = 0
			_, err = RunProtocolAdapterTaskWithPolicy(resumed, input, adapter, pollPolicy)
			if f := ClassifyTaskFailure(err); f.Category != CategorySubmissionUncertain || f.TaskID != "task_saved" || !strings.Contains(f.UserMessage(), museRestartHint) {
				t.Fatalf("resumed task: %v (%+v)", err, f)
			}
			_, _, err = QueryProtocolAdapterVideoTask(context.Background(), input, adapter, "task_saved")
			if f := ClassifyTaskFailure(err); f.Category != CategorySubmissionUncertain || !f.BlocksManualRetry() || f.TaskID != "task_saved" || !strings.Contains(f.UserMessage(), "再查询原任务，不要重复生成") {
				t.Fatalf("poll: %v (%+v)", err, f)
			}
			// A live service may be reporting an upstream failure, not a local outage.
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "upstream unavailable", http.StatusServiceUnavailable)
			}))
			defer server.Close()
			input.Config.BaseURL = server.URL
			_, err = RunProtocolAdapterTask(context.Background(), input, adapter)
			if err == nil || strings.Contains(ClassifyTaskFailure(err).UserMessage(), museOfflineReason) {
				t.Fatalf("HTTP response mislabeled as local outage: %v", err)
			}
		})
	}
}

func TestMuseLocalOfflineDoesNotGuessFromConnectionError(t *testing.T) {
	cfg := Config{BaseURL: "http://127.0.0.1:18620"}
	refusal := &url.Error{Op: "Post", URL: cfg.BaseURL + "/v1/images/tasks",
		Err: &net.OpError{Op: "dial", Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 18620}, Err: syscall.ECONNREFUSED}}
	for _, tc := range []struct {
		adapter string
		base    string
		err     error
	}{
		{"muse-local-image", cfg.BaseURL, refusal}, // No proof that the POST was not dispatched.
		{"muse-local-image", cfg.BaseURL, errors.New("connection refused")},
		{"muse-local-image", "http://127.0.0.1:18621", RequestNotSentError{Cause: refusal}},
		{"muse-local-image", "https://muse.example.test", RequestNotSentError{Cause: refusal}},
		{"openai-image", cfg.BaseURL, RequestNotSentError{Cause: refusal}},
	} {
		if _, ok := asMuseLocalOffline(Config{BaseURL: tc.base}, tc.adapter, "", tc.err); ok {
			t.Fatalf("false offline detection for %+v", tc)
		}
	}
}
