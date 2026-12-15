package localservices

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"os/exec"
	"strings"
	"time"

	"infinite-canvas/backend/internal/kernel"
)

//go:embed muse_popup.py
var musePopupScript string

type MuseLoginStatus struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

type museLogin struct {
	status MuseLoginStatus
	cancel context.CancelFunc
	done   chan struct{}
}

func (m *Manager) MuseLoginStatus() MuseLoginStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.museLogin == nil {
		return MuseLoginStatus{Status: "idle"}
	}
	return m.museLogin.status
}

func (m *Manager) CancelMuseLogin() MuseLoginStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.museLogin == nil {
		return MuseLoginStatus{Status: "idle"}
	}
	if m.museLogin.cancel != nil {
		m.museLogin.cancel()
		m.museLogin.status = MuseLoginStatus{"cancelled", "已取消 Muse 登录"}
	}
	return m.museLogin.status
}

func (m *Manager) StartMuseLogin(label string) (MuseLoginStatus, error) {
	if len(label) > 256 {
		return MuseLoginStatus{}, kernel.BadAuthRequest("备注过长")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return MuseLoginStatus{}, kernel.NewAppError(503, "应用正在关闭")
	}
	if m.museLogin != nil && m.museLogin.cancel != nil {
		return MuseLoginStatus{}, kernel.NewAppError(409, "已有 Muse 登录窗口正在处理")
	}
	cfg := m.cfg.Muse
	if cfg.PythonPath == "" {
		return MuseLoginStatus{}, kernel.NewAppError(503, "请先配置 Muse2API Python 路径")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	job := &museLogin{MuseLoginStatus{"opening", "正在打开独立 Chrome 窗口…"}, cancel, make(chan struct{})}
	m.museLogin = job
	go m.runMuseLogin(ctx, job, cfg, strings.TrimSpace(label))
	return job.status, nil
}

func (m *Manager) runMuseLogin(ctx context.Context, job *museLogin, cfg ServiceConfig, label string) {
	final := MuseLoginStatus{"failed", "Muse 登录未完成，请重试或手动导入"}
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if job.status.Status != "cancelled" {
			job.status = final
		}
		job.cancel()
		job.cancel = nil
		close(job.done)
	}()
	cmd := exec.CommandContext(ctx, cfg.PythonPath, "-u", "-c", musePopupScript)
	cmd.Dir = cfg.ServiceDir
	input, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	defer input.Close()
	cmd.Cancel = input.Close
	cmd.WaitDelay = 14 * time.Second
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	defer pipe.Close()
	if err := cmd.Start(); err != nil {
		return
	}
	var credentials map[string]any
	scan := bufio.NewScanner(pipe)
	scan.Buffer(make([]byte, 4096), 128<<10)
	for scan.Scan() {
		var event struct {
			Status  string
			Reason  string
			Detail  string
			Cookies map[string]string
			Expires map[string]int64
		}
		if json.Unmarshal(scan.Bytes(), &event) != nil {
			continue
		}
		switch event.Status {
		case "waiting_login":
			m.mu.Lock()
			if ctx.Err() == nil {
				job.status = MuseLoginStatus{"waiting_login", "请在新窗口登录 Muse；登录后会将 Muse 会话导入本机账号池"}
			}
			m.mu.Unlock()
		case "uploading":
			if event.Cookies["hatch_sess"] != "" {
				credentials = map[string]any{"label": label, "cookies": event.Cookies, "expires": event.Expires}
			}
		case "failed":
			switch event.Reason {
			case "chrome_missing":
				final.Message = "未找到 Chrome、Edge 或 Chromium 浏览器"
			case "dependency_missing":
				final.Message = "Muse2API 的 Python 环境缺少 websocket-client（请执行 pip install -r services/muse2api/requirements.txt）"
			case "devtools_unavailable":
				final.Message = "浏览器调试端口启动超时，请关闭占用后重试"
			case "window_closed_or_expired":
				final.Message = "登录窗口已关闭或等待超时"
			default:
				if d := strings.TrimSpace(event.Detail); d != "" {
					final.Message = "Muse 登录失败：" + d
				}
			}
		}
	}
	if scan.Err() != nil {
		_ = cmd.Cancel()
		_ = pipe.Close()
	}
	waitErr := cmd.Wait()
	if credentials == nil || ctx.Err() != nil {
		_ = waitErr
		return
	}
	m.mu.Lock()
	if ctx.Err() == nil {
		job.status = MuseLoginStatus{"uploading", "正在将账号写入本机 Muse2API…"}
	}
	m.mu.Unlock()
	result, err := m.addMuseAccount(ctx, cfg, credentials)
	if err != nil {
		final.Message = err.Error()
		return
	}
	if result.Count > 0 && !result.Incomplete {
		final = MuseLoginStatus{"succeeded", "Muse 账号已导入"}
	} else if result.Count > 0 {
		final = MuseLoginStatus{"succeeded", "Muse 账号已导入（部分伴生会话字段待刷新，可点击测试确认）"}
	}
}

func (m *Manager) closeMuseLogin(ctx context.Context) {
	m.CancelMuseLogin()
	m.mu.Lock()
	job := m.museLogin
	m.mu.Unlock()
	if job != nil {
		select {
		case <-job.done:
		case <-ctx.Done():
		}
	}
}
