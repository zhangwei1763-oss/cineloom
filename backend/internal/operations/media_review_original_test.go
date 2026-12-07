package operations

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"testing"
)

type originalReviewDomain struct {
	*mediaDomain
	received []byte
	calls    int
}

func (d *originalReviewDomain) PrepareOriginalVideoReview() (func(context.Context, *os.File, int64, string) (MediaReviewObservation, error), error) {
	return func(_ context.Context, f *os.File, _ int64, question string) (MediaReviewObservation, error) {
		d.calls++
		data, err := io.ReadAll(f)
		d.received = data
		return MediaReviewObservation{Model: "fixture", Text: question}, err
	}, nil
}

func TestReviewOriginalCopiesExactMP4WithoutReencoding(t *testing.T) {
	data := nativeMediaFixture(t, true, false)
	sha := sha256.Sum256(data)
	domain := &originalReviewDomain{mediaDomain: &mediaDomain{owner: "owner", data: data}}
	ctx := &Context{Context: context.Background(), UserID: "owner", Domain: domain}
	value, err := runOriginalVideoReview(ctx, json.RawMessage(`{"canvasId":"canvas","nodeId":"node","question":"画面和声音"}`))
	if err != nil {
		t.Fatal(err)
	}
	result := value.(map[string]any)
	if domain.calls != 1 || !bytes.Equal(data, domain.received) || result["hasAudio"] != true ||
		result["mediaSHA256"] != hex.EncodeToString(sha[:]) || result["evidenceKind"] != "original_mp4_read_file" {
		t.Fatalf("original review did not receive the identical MP4: %+v", result)
	}
	for _, bad := range []json.RawMessage{
		json.RawMessage(`{"canvasId":"canvas","nodeId":"node","expectedVersion":"stale","question":"审片"}`),
		json.RawMessage(`{"canvasId":"canvas","nodeId":"node","resourceId":"not-linked","question":"审片"}`),
	} {
		if _, err := runOriginalVideoReview(ctx, bad); err == nil {
			t.Fatal("accepted invalid reference")
		}
	}
	ctx.Caller.Kind = CallerAssistant
	if _, err := runOriginalVideoReview(ctx, json.RawMessage(`{"canvasId":"canvas","nodeId":"node","question":"审片"}`)); AsError(err) == nil || AsError(err).Reason != "media_original_not_selected" {
		t.Fatalf("expected assistant without an authorized selection to fail: %v", err)
	}
	if domain.calls != 1 {
		t.Fatalf("invalid references incurred review calls: %d", domain.calls)
	}
}
