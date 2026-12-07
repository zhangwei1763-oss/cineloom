package canvas

import "testing"

func TestStoryboardEcommerceReviewPersistsLargeEditableBoard(t *testing.T) {
	svc, id, _, revision := storyboardFixture(t)
	_, result, err := svc.PrepareUserCanvasStoryboard("owner", id, "", StoryboardPreparation{Script: &StoryboardDraft{
		Title: "电商复刻核对", ReviewPreset: StoryboardEcommerceReviewPreset,
		Rows: []StoryboardRowDraft{{DurationSeconds: floatPtr(1.5), TimeBeats: strPtr("原片 2–4 秒；新片 0–1.5 秒"),
			PlotDescription: strPtr("手持特写"), PerformanceBlocking: strPtr("换商品，保留背景"), Dialogue: strPtr("无口播")}},
	}}, revision)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := svc.loadCanvasDoc("owner", id)
	if err != nil {
		t.Fatal(err)
	}
	node := findCanvasNode(doc, result.ScriptNodeID)
	if node["width"] != 1280.0 || node["height"] != 760.0 || node["metadata"].(map[string]any)["storyboardReviewPreset"] != "ecommerce" {
		t.Fatalf("wrong layout: %+v", node)
	}
	rows := storyboardRowsOf(t, svc, id, result.ScriptNodeID)
	if len(rows) != 1 || rows[0]["performanceBlocking"] != "换商品，保留背景" || rows[0]["durationSeconds"] != 1.5 ||
		rows[0]["dialogue"] != "无口播" || len(result.Created) != 1 || len(result.CreatedEdgeIDs) != 0 {
		t.Fatalf("review board lost authored data or created generation nodes: %+v %+v", rows, result)
	}
}
