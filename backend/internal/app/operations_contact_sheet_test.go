package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"

	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/operations"
)

func TestContactSheetUsesOrderedCurrentCanvasImagesAndPersistsOneNode(t *testing.T) {
	svc, canvasID, _ := newAssistantTurnService(t)
	db := svc.repo.DB()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	palette := []color.RGBA{
		{240, 25, 25, 255}, {20, 230, 20, 255}, {20, 20, 230, 255},
		{240, 240, 20, 255}, {20, 230, 230, 255}, {230, 20, 230, 255},
		{20, 20, 20, 255}, {130, 130, 130, 255}, {250, 250, 250, 255},
	}
	nodes := make([]any, 0, len(palette))
	ids := make([]string, 0, len(palette))
	for i, swatch := range palette {
		width, height := 40, 72
		if i == 4 {
			width, height = 72, 40
		}
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.Draw(img, img.Bounds(), image.NewUniform(swatch), image.Point{}, draw.Src)
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, img); err != nil {
			t.Fatal(err)
		}
		res, err := svc.UploadLocalResourceFile("local", fmt.Sprintf("frame-%d.png", i+1), int64(encoded.Len()), "image", width, height, 0, bytes.NewReader(encoded.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("tile-%d", i+1)
		ids = append(ids, id)
		nodes = append([]any{map[string]any{"id": id, "type": "image", "title": id, "metadata": map[string]any{
			"status": "success", "storageKey": "resource:" + res.ID, "content": "/api/resources/" + res.ID + "/file",
		}}}, nodes...) // reverse canvas order to distinguish it from explicit shot order
	}
	doc, _ := json.Marshal(map[string]any{"id": canvasID, "title": "Contact sheet test", "revision": canvasRevisionOf(t, svc, canvasID), "nodes": nodes, "connections": []any{}})
	if _, err := svc.UpsertUserCanvasProject("local", doc); err != nil {
		t.Fatal(err)
	}
	registry := operations.NewRegistry(svc, operations.NewStore(db))
	operations.RegisterDefaultOps(registry)
	rev := canvasRevisionOf(t, svc, canvasID)
	run := func(opID string, revision int64, input []string) (operations.Result, error) {
		params, _ := json.Marshal(map[string]any{"canvasId": canvasID, "expectedRevision": revision, "nodeIds": input, "title": "第 1 组 · 换品九宫格"})
		return registry.Execute(operations.Request{UserID: "local", Op: "canvas.image.contact_sheet", OpID: opID, Params: params, Caller: operations.ManualCaller(false)})
	}
	bad := append([]string(nil), ids...)
	bad[8] = bad[0]
	if _, err := run("grid-duplicate", rev, bad); err == nil || operations.AsError(err).Reason != "invalid_contact_sheet_inputs" {
		t.Fatalf("duplicate inputs should be rejected: %v", err)
	}
	bad[8] = "not-on-this-canvas"
	if _, err := run("grid-wrong-node", rev, bad); err == nil || operations.AsError(err).Reason != "contact_sheet_image_required" {
		t.Fatalf("foreign/missing node should be rejected: %v", err)
	}
	if _, err := run("grid-stale", rev-1, ids); err == nil || operations.AsError(err).Reason != "revision_conflict" {
		t.Fatalf("stale revision should be rejected: %v", err)
	}
	got, err := run("grid-success", rev, ids)
	if err != nil || got.Revision != rev+1 {
		t.Fatalf("did not make one canvas revision: %+v %v", got, err)
	}
	again, err := run("grid-success", rev, ids)
	if err != nil || !again.Replayed || canvasRevisionOf(t, svc, canvasID) != rev+1 {
		t.Fatalf("replay created another image: %+v %v", again, err)
	}
	var receipt struct {
		NodeID, ResourceID, MimeType string
		Width, Height                int
		Local, Charged, Lossless     bool
	}
	receiptJSON, _ := json.Marshal(got.Result)
	if err := json.Unmarshal(receiptJSON, &receipt); err != nil || receipt.NodeID == "" || !receipt.Local || receipt.Charged || receipt.Width != 216 || receipt.Height != 216 || receipt.MimeType != "image/png" || !receipt.Lossless {
		t.Fatalf("incorrect receipt: %+v %v", receipt, err)
	}
	resource, body, err := svc.OpenResource("local", receipt.ResourceID)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	if resource.Kind != "image" || resource.MimeType != "image/png" || resource.Status != model.ResourceStatusReady {
		t.Fatalf("result is not a ready image: %+v", resource)
	}
	out, err := png.Decode(body)
	if err != nil {
		t.Fatal(err)
	}
	at := func(x, y int, want color.RGBA) {
		t.Helper()
		r, g, b, _ := out.At(x, y).RGBA()
		for _, pair := range [][2]int{{int(r >> 8), int(want.R)}, {int(g >> 8), int(want.G)}, {int(b >> 8), int(want.B)}} {
			if diff := pair[0] - pair[1]; diff != 0 {
				t.Fatalf("pixel (%d, %d) mismatch: rgb=%d,%d,%d want %v", x, y, r>>8, g>>8, b>>8, want)
			}
		}
	}
	for i, want := range palette {
		at(i%3*72+36, i/3*72+36, want)
	}
	// The only landscape tile is centered without resizing. Its top padding is transparent.
	if _, _, _, alpha := out.At(108, 76).RGBA(); alpha != 0 {
		t.Fatalf("expected transparent padding, alpha=%d", alpha)
	}
	params, _ := json.Marshal(map[string]any{"canvasId": canvasID, "expectedRevision": rev + 1, "nodeIds": ids[:6], "columns": 3, "rows": 2})
	six, err := registry.Execute(operations.Request{UserID: "local", Op: "canvas.image.contact_sheet", OpID: "grid-six-tiles", Params: params, Caller: operations.ManualCaller(false)})
	if err != nil || six.Revision != rev+2 {
		t.Fatalf("six-image grid was not created: %+v %v", six, err)
	}
	var layout struct{ Columns, Rows, Width, Height int }
	raw, _ := json.Marshal(six.Result)
	if err := json.Unmarshal(raw, &layout); err != nil || layout.Columns != 3 || layout.Rows != 2 || layout.Width != 216 || layout.Height != 144 {
		t.Fatalf("incorrect 3×2 result: %+v %v", layout, err)
	}

}
