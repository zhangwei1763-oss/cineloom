package operations

import (
	"reflect"
	"testing"
)

func TestSummarizeDigestTimelineDetectsStaleClips(t *testing.T) {
	rawNodes := []any{
		map[string]any{
			"id": "node-audio-1",
			"metadata": map[string]any{
				"storageKey": "resource:new-audio-res",
			},
		},
		map[string]any{
			"id": "node-video-1",
			"metadata": map[string]any{
				"storageKey": "resource:same-video-res",
			},
		},
	}
	timeline := map[string]any{
		"durationMs": float64(17130),
		"clips": []any{
			map[string]any{
				"id":     "part0",
				"kind":   "video",
				"nodeId": "node-video-1",
				"directMedia": map[string]any{
					"storageKey": "resource:same-video-res",
				},
			},
			map[string]any{
				"id":     "narration",
				"kind":   "audio",
				"nodeId": "node-audio-1",
				"directMedia": map[string]any{
					"storageKey": "resource:old-audio-res",
				},
			},
		},
	}

	summary := summarizeDigestTimeline(timeline, rawNodes)
	got, _ := summary["staleClipNodeIds"].([]string)
	want := []string{"node-audio-1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("staleClipNodeIds = %v, want %v", got, want)
	}

	// Once synced to the same resource, staleClipNodeIds must be omitted.
	timeline["clips"].([]any)[1].(map[string]any)["directMedia"].(map[string]any)["storageKey"] = "resource:new-audio-res"
	summary2 := summarizeDigestTimeline(timeline, rawNodes)
	if _, exists := summary2["staleClipNodeIds"]; exists {
		t.Fatalf("expected staleClipNodeIds to be omitted when synced, got %v", summary2["staleClipNodeIds"])
	}
}
