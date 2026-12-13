package operations

import (
	"encoding/json"
	"testing"
)

func TestTimelineRenderSnapshotLeavesSavedTimelineIntact(t *testing.T) {
	p := &deliverProbe{doc: json.RawMessage(deliverDocument)}
	value, err := opCanvasTimelineRender(&Context{UserID: "owner", Domain: p, OperationID: "ugc-version-b"},
		json.RawMessage(`{"canvasId":"canvas","expectedRevision":4,"snapshotTimeline":{"version":2,"durationMs":1400,"tracks":[{"id":"v2","kind":"video"}],"clips":[{"id":"cut","kind":"video","nodeId":"source","trackId":"v2","startMs":0,"sourceStartMs":200,"durationMs":1400}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if result := value.(map[string]any); result["taskId"] != "render-task" || result["charged"] != false {
		t.Fatalf("bad render receipt: %#v", result)
	}
	if p.commits != 0 || len(p.created) != 0 || string(p.doc) != deliverDocument {
		t.Fatal("snapshot modified the saved document")
	}
	if clips := p.render.Timeline.Clips; len(clips) != 1 || clips[0].DurationMs != 1400 || clips[0].SourceStartMs != 200 ||
		clips[0].DirectMedia == nil || clips[0].DirectMedia.StorageKey != "resource:media" {
		t.Fatalf("render did not use the independent resolved cut: %#v", clips)
	}
	_, err = opCanvasTimelineRender(&Context{UserID: "owner", Domain: p, OperationID: "saved"},
		json.RawMessage(`{"canvasId":"canvas","expectedRevision":4}`))
	if err != nil || p.render.Timeline.Clips[0].DurationMs != 2000 {
		t.Fatalf("saved timeline path regressed: %v", err)
	}
}

func TestTimelineRenderSnapshotRejectsInvalidSource(t *testing.T) {
	for _, snapshot := range []string{
		`null`,
		`{"version":1,"clips":[{"id":"x"}]}`,
		`{"version":2,"clips":[{"id":"x","kind":"video","directMedia":{"storageKey":"resource:media"}}]}`,
		`{"version":2,"clips":[{"id":"x","kind":"video","nodeId":"foreign-clip","directMedia":{"storageKey":"resource:media"}}]}`,
		`{"version":2,"durationMs":1000,"tracks":[{"id":"v","kind":"video"}],"clips":[{"id":"x","kind":"video","nodeId":"foreign-clip","trackId":"v","startMs":0,"durationMs":1000}]}`,
	} {
		p := &deliverProbe{doc: json.RawMessage(deliverDocument)}
		_, err := opCanvasTimelineRender(&Context{UserID: "owner", Domain: p, OperationID: "unsafe"},
			json.RawMessage(`{"canvasId":"canvas","expectedRevision":4,"snapshotTimeline":`+snapshot+`}`))
		if err == nil || p.render.ProjectID != "" || string(p.doc) != deliverDocument {
			t.Fatalf("invalid snapshot was accepted: %s (%v)", snapshot, err)
		}
	}
}
