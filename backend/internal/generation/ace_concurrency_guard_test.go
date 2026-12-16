package generation

import "testing"

func TestCineLoomImageConcurrencyGuard(t *testing.T) {
	for _, tc := range []struct {
		body  string
		retry bool
	}{
		{`{"error":{"code":"user_concurrency_limit_reached"}}`, true},
		{`{"error":{"code":"external_api_concurrency_limit_reached"}}`, true},
		{`{"error":{"code":"user_concurrency_limit_reached","task_id":"reserved"}}`, false},
		{`{"error":{"code":"rate_limit_exceeded"},"data":{"jobId":"pending"}}`, false},
		{`{"error":{"code":"rate_limit_exceeded"}}`, true},
	} {
		if got := definiteImageThrottle(HTTPError{StatusCode: 429, Body: tc.body}); got != tc.retry {
			t.Errorf("%s retry=%v want %v", tc.body, got, tc.retry)
		}
	}
}
