package handler

import (
	"github.com/gin-gonic/gin"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/platform"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

type workerPreferences struct {
	path  string
	mu    sync.Mutex
	limit atomic.Int32
}

func (w *workerPreferences) load() int { return int(w.limit.Load()) }
func (w *workerPreferences) save(n int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	f, err := os.CreateTemp(filepath.Dir(w.path), ".concurrency-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(strconv.Itoa(n))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), w.path); err == nil {
		w.limit.Store(int32(n))
	}
	return err
}
func registerTaskConcurrency(r *gin.RouterGroup, svc CanvasAPIService) {
	local, enabled := svc.(interface {
		IsLocalMode() bool
		SetLocalWorkerConcurrencyProvider(func() int)
		RuntimePolicy() (platform.RuntimePolicySetting, error)
	})
	if !enabled || !local.IsLocalMode() || svc.DataDir() == "" {
		return
	}
	w := &workerPreferences{path: filepath.Join(svc.DataDir(), "task-concurrency.txt")}
	if b, e := os.ReadFile(w.path); e == nil {
		if n, e := strconv.Atoi(strings.TrimSpace(string(b))); e == nil && n >= 1 && n <= 100 {
			w.limit.Store(int32(n))
		}
	}
	local.SetLocalWorkerConcurrencyProvider(w.load)
	handle := func(c *gin.Context) {
		if _, ext := externalBusiness(c); ext || c.GetHeader("X-Beeftv-Client") != "" || !isLoopbackRequest(c.Request) {
			fail(c, 403, kernel.BadAuthRequest("仅本机工作区可调整并发"))
			return
		}
		if _, err := workspaceForLocalRequest(c, svc); err != nil {
			fail(c, 401, err)
			return
		}
		override, _ := strconv.Atoi(strings.TrimSpace(os.Getenv("CANVAS_WORKER_CONCURRENCY")))
		if c.Request.Method == "PUT" {
			if override > 0 {
				fail(c, 409, kernel.BadAuthRequest("已由环境变量指定并发数"))
				return
			}
			var req struct {
				Limit int `json:"limit"`
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
			if c.ShouldBindJSON(&req) != nil || req.Limit < 1 || req.Limit > 100 {
				fail(c, 400, kernel.BadAuthRequest("并发数应为 1–100 的整数"))
				return
			}
			if err := w.save(req.Limit); err != nil {
				fail(c, 500, kernel.NewAppError(500, "无法保存并发设置"))
				return
			}
		}
		policy, err := local.RuntimePolicy()
		if err != nil {
			fail(c, 500, err)
			return
		}
		c.Header("Cache-Control", "private, no-store")
		ok(c, gin.H{"limit": policy.Task.WorkerConcurrency, "locked": override > 0})
	}
	r.GET("/workspace/task-concurrency", handle)
	r.PUT("/workspace/task-concurrency", handle)
}
