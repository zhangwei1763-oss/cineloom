package operations

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/model"
)

type productSummaryDomain struct {
	*mediaDomain
	calls int
	sent  []byte
}

func (d *productSummaryDomain) PrepareProductImageSummary() (func(context.Context, MediaPart) (MediaReviewObservation, error), error) {
	return func(_ context.Context, part MediaPart) (MediaReviewObservation, error) {
		d.calls++
		raw, err := base64.StdEncoding.DecodeString(part.Data)
		d.sent = raw
		return MediaReviewObservation{Model: "gemini-fixture", Text: "橙色瓶身，标签小字不清楚"}, err
	}, nil
}

func TestProductImageSummaryReturnsTextAndVersionWithoutImageBytes(t *testing.T) {
	var pixels bytes.Buffer
	if err := png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 24, 16))); err != nil {
		t.Fatal(err)
	}
	d := &productSummaryDomain{mediaDomain: &mediaDomain{owner: "owner", data: pixels.Bytes(), mimeType: "image/png"}}
	request := json.RawMessage(`{"canvasId":"canvas","nodeId":"node"}`)
	ctx := &Context{Context: context.Background(), UserID: "owner", Domain: d}
	raw, err := runProductImageSummary(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	result := raw.(map[string]any)
	bytesReturned, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if d.calls != 1 || !bytes.Equal(d.sent, pixels.Bytes()) || !strings.Contains(string(bytesReturned), "橙色瓶身") ||
		strings.Contains(string(bytesReturned), base64.StdEncoding.EncodeToString(pixels.Bytes())) ||
		result["source"].(MediaSource).Version == "" || result["content"] != nil {
		t.Fatalf("unexpected summary: %v", result)
	}
	ctx.Caller.Kind = CallerAssistant
	_, err = runProductImageSummary(ctx, request)
	if failure := AsError(err); failure == nil || failure.Reason != "media_product_not_selected" || d.calls != 1 {
		t.Fatalf("unauthorized media reached the reviewer: %v", err)
	}

	db := openTranscribeTestDB(t)
	if err := db.Create(&model.AssistantTurn{TurnID: "turn", UserID: "owner", CanvasID: "canvas", State: "open", SelectedNodeIDs: `["node"]`}).Error; err != nil {
		t.Fatal(err)
	}
	ctx.TurnID, ctx.Tx = "turn", db
	value, err := runProductImageSummary(ctx, request)
	if err != nil || d.calls != 2 || value.(map[string]any)["evidenceKind"] != "product_image_text_summary" {
		t.Fatalf("selected image did not reach the text-only reviewer: %v", err)
	}
}
