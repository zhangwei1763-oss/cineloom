package handler

import (
	"github.com/gin-gonic/gin"
	"testing"
)

func TestDesktopTaskConcurrencyRoundTrip(t *testing.T) {
	t.Setenv("CANVAS_WORKER_CONCURRENCY", "")
	env := newAssistantTestEnv(t, nil)
	registerTaskConcurrency(env.router.Group("/api"), env.service)
	check := func(body string, status, limit int) {
		t.Helper()
		verb := "PUT"
		if body == "" {
			verb = "GET"
		}
		rec := env.call(t, verb, "/workspace/task-concurrency", body)
		if rec.Code != status {
			t.Fatalf("status=%d %s", rec.Code, rec.Body.String())
		}
		policy, err := env.service.RuntimePolicy()
		if err != nil || policy.Task.WorkerConcurrency != limit {
			t.Fatalf("limit=%d error=%v", policy.Task.WorkerConcurrency, err)
		}
	}
	check("", 200, 4)
	check(`{"limit":8}`, 200, 8)
	check(`{"limit":0}`, 400, 8)
	check(`{"limit":101}`, 400, 8)
	registerTaskConcurrency(gin.New().Group("/api"), env.service)
	check("", 200, 8)
	t.Setenv("CANVAS_WORKER_CONCURRENCY", "3")
	check(`{"limit":7}`, 409, 3)
}
