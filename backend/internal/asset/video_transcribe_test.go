package asset

import (
	"context"
	"strings"
	"testing"
)

func TestTranscribeMediaResourceValidation(t *testing.T) {
	svc := &Service{}
	if _, err := svc.TranscribeMediaResource(context.Background(), "u1", "r1", TranscribeResourceRequest{
		Language: strings.Repeat("a", 40),
	}); err == nil {
		t.Fatal("expected error for overly long language")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := svc.TranscribeMediaResource(ctx, "u1", "r1", TranscribeResourceRequest{}); err == nil {
		t.Fatal("expected error for cancelled context")
	}
}
