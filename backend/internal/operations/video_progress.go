package operations

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sync"
)

type reviewKey struct{}
type reviewScope struct{ canvas, hash string }

var videoProgress struct {
	sync.RWMutex
	send func(string, string)
}

func SetVideoReviewProgress(send func(string, string)) {
	videoProgress.Lock()
	defer videoProgress.Unlock()
	videoProgress.send = send
}
func scopedReview(ctx context.Context, user, canvas string) context.Context {
	return context.WithValue(ctx, reviewKey{}, reviewScope{canvas, fmt.Sprintf("%x", sha256.Sum256([]byte(user+"\x00"+canvas)))})
}
func VideoReviewProgress(ctx context.Context) (string, func(string)) {
	scope, _ := ctx.Value(reviewKey{}).(reviewScope)
	return scope.hash, func(stage string) {
		videoProgress.RLock()
		fn := videoProgress.send
		videoProgress.RUnlock()
		if fn != nil && scope.canvas != "" {
			fn(scope.canvas, stage)
		}
	}
}
