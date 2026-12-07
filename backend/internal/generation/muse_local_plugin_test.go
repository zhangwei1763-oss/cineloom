package generation

import (
	"context"
	"path/filepath"
	"testing"

	"infinite-canvas/backend/internal/protocol"
)

func TestMuseLocalPluginForwardsStartFrameAndReferenceMedia(t *testing.T) {
	pkg, err := protocol.ParsePluginPackageDir(filepath.Join("..", "..", "..", "plugin-packages", "beeftv-plugin-muse-local"))
	if err != nil {
		t.Fatalf("ParsePluginPackageDir: %v", err)
	}
	adapters, err := protocol.LoadInstalledProviders(pkg.ManifestRaw)
	if err != nil {
		t.Fatalf("LoadInstalledProviders: %v", err)
	}
	reg, err := protocol.NewRegistry(adapters...)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	videoAdapter, ok := reg.Resolve("muse-local-video")
	if !ok {
		t.Fatal("muse-local-video adapter missing")
	}
	input := Input{
		Mode:   "video",
		Prompt: "动画从首帧开始",
		Config: Config{
			Model:              "muse-video",
			Size:               "9:16",
			VQuality:           "480p",
			VideoSeconds:       "5",
			VideoGenerateAudio: "true",
		},
		Metadata: map[string]any{
			"videoEditOperation":    "image_to_video",
			"videoStartFrameNodeId": "start-node",
		},
		ReferenceImages: []Media{
			{ID: "ref-sheet", URL: "http://127.0.0.1:9999/api/resources/ref/file", DataURL: "data:image/png;base64,UkVG"},
			{ID: "start-node", URL: "http://127.0.0.1:9999/api/resources/start/file", DataURL: "data:image/png;base64,U1RBUlQ="},
		},
	}
	spec, err := videoAdapter.BuildCreate(context.Background(), protocol.RequestContext{
		Request: ProtocolRequestFromInput(input),
	})
	if err != nil {
		t.Fatalf("video BuildCreate: %v", err)
	}
	if spec.Path != "/v1/videos/role-aware" {
		t.Fatalf("expected role-aware endpoint (legacy server must not silently ignore roles), got %q", spec.Path)
	}
	body := ProtocolBodyObject(spec.Body)
	images, _ := body["images"].([]any)
	if len(images) != 2 || images[0] != "data:image/png;base64,UkVG" || images[1] != "data:image/png;base64,U1RBUlQ=" {
		t.Fatalf("image order must preserve the original prompt numbering: %#v", images)
	}
	roles, _ := body["image_roles"].([]any)
	if len(roles) != 2 || roles[0] != "reference_image" || roles[1] != "first_frame" {
		t.Fatalf("expected roles to align with attachment indices, got %#v", body["image_roles"])
	}
	if body["resolution"] != "480p" {
		t.Fatalf("expected resolution=480p, got %#v", body["resolution"])
	}
	if body["generate_audio"] != true {
		t.Fatalf("expected generate_audio=true, got %#v", body["generate_audio"])
	}
	mutedInput := input
	mutedInput.Config.VideoGenerateAudio = "false"
	mutedSpec, err := videoAdapter.BuildCreate(context.Background(), protocol.RequestContext{
		Request: ProtocolRequestFromInput(mutedInput),
	})
	if err != nil {
		t.Fatalf("muted video BuildCreate: %v", err)
	}
	if ProtocolBodyObject(mutedSpec.Body)["generate_audio"] != false {
		t.Fatalf("expected generate_audio=false, got %#v", ProtocolBodyObject(mutedSpec.Body)["generate_audio"])
	}

	for _, tc := range []struct {
		name        string
		operation   string
		singleImage bool
		want        string
	}{
		{name: "no images", operation: "text_to_video"},
		{name: "single reference", operation: "reference_to_video", singleImage: true, want: "reference_image"},
		{name: "single image-to-video source", operation: "image_to_video", singleImage: true, want: "first_frame"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var media []Media
			if tc.singleImage {
				media = input.ReferenceImages[:1]
			}
			request := ProtocolRequestFromInput(Input{
				Mode: "video", Metadata: map[string]any{"videoEditOperation": tc.operation}, ReferenceImages: media,
			})
			requestSpec, buildErr := videoAdapter.BuildCreate(context.Background(), protocol.RequestContext{Request: request})
			if buildErr != nil {
				t.Fatal(buildErr)
			}
			got, ok := ProtocolBodyObject(requestSpec.Body)["image_roles"].([]any)
			if !ok || (tc.singleImage && (len(got) != 1 || got[0] != tc.want)) || (!tc.singleImage && len(got) != 0) {
				t.Fatalf("unexpected image_roles for %s: %#v", tc.operation, got)
			}
		})
	}

	// Poll extracts video.url and result.url, and supports /v1/videos/{taskId}/content binary fallback
	// (matching Spiral/MuseProtocol & OpenAI Videos contract).
	polledVideoObj, err := videoAdapter.ParsePoll(context.Background(), protocol.PollContext{TaskID: "task_1"}, []byte(`{"id":"task_1","status":"completed","video":{"url":"http://127.0.0.1:18620/v1/media/clip.mp4"}}`))
	if err != nil || polledVideoObj.Status != protocol.StatusSucceeded || polledVideoObj.Result == nil || len(polledVideoObj.Result.Videos) != 1 || polledVideoObj.Result.Videos[0].URL != "http://127.0.0.1:18620/v1/media/clip.mp4" {
		t.Fatalf("ParsePoll(video.url) = %#v, err=%v", polledVideoObj, err)
	}
	polledNoURL, err := videoAdapter.ParsePoll(context.Background(), protocol.PollContext{TaskID: "task_2"}, []byte(`{"id":"task_2","status":"completed"}`))
	if err != nil || polledNoURL.Status != protocol.StatusSucceeded {
		t.Fatalf("ParsePoll(completed without url) = %#v, err=%v", polledNoURL, err)
	}
	resAdapter, ok := videoAdapter.(protocol.ResultAdapter)
	if !ok {
		t.Fatal("muse-local-video must implement ResultAdapter for /v1/videos/{taskId}/content fallback")
	}
	resCap, hasCap := videoAdapter.(protocol.ResultCapability)
	if !hasCap || !resCap.ResultAvailable() {
		t.Fatal("muse-local-video ResultCapability must report available")
	}
	resSpec, err := resAdapter.BuildResult(context.Background(), protocol.PollContext{TaskID: "task_2"})
	if err != nil || resSpec.Method != "GET" || resSpec.Path != "/v1/videos/task_2/content" || resSpec.Headers["Accept"] != "video/mp4" {
		t.Fatalf("BuildResult = %#v, err=%v", resSpec, err)
	}

	imageAdapter, ok := reg.Resolve("muse-local-image")
	if !ok {
		t.Fatal("muse-local-image adapter missing")
	}
	imgSpec, err := imageAdapter.BuildCreate(context.Background(), protocol.RequestContext{
		Request: ProtocolRequestFromInput(Input{
			Mode:   "image",
			Prompt: "保持角色造型",
			Config: Config{Model: "muse-image", Size: "9:16"},
			ReferenceImages: []Media{
				{ID: "sheet-1", DataURL: "data:image/webp;base64,U0hFRVQ="},
			},
		}),
	})
	if err != nil {
		t.Fatalf("image BuildCreate: %v", err)
	}
	imgBody := ProtocolBodyObject(imgSpec.Body)
	imgRefs, ok := imgBody["images"].([]any)
	if !ok || len(imgRefs) != 1 || imgRefs[0] != "data:image/webp;base64,U0hFRVQ=" {
		t.Fatalf("expected reference image forwarded to muse2api /v1/images/tasks, got %#v", imgBody["images"])
	}
}
