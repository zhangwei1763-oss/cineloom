package localservices

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"infinite-canvas/backend/internal/kernel"
)

type MuseAccount struct {
	ID          string     `json:"id"`
	Label       string     `json:"label"`
	Enabled     bool       `json:"enabled"`
	OK          *bool      `json:"ok"`
	EssentialOK *bool      `json:"essential_ok"`
	ExpiresAt   int64      `json:"expires_at"`
	Quota       *MuseQuota `json:"quota,omitempty"`
}

type MuseQuota struct {
	Found         bool     `json:"found"`
	WeeklyUsedPct *float64 `json:"weekly_used_pct,omitempty"`
	ExtraLeft     string   `json:"extra_left,omitempty"`
}

type MuseAccounts struct {
	Accounts []MuseAccount `json:"accounts"`
}

type MuseImport struct {
	Label      string `json:"label"`
	Credential string `json:"credential"`
}

type MuseActionResult struct {
	OK               *bool    `json:"ok,omitempty"`
	Count            int      `json:"count,omitempty"`
	Status           string   `json:"status,omitempty"`
	EssentialMissing []string `json:"essential_missing,omitempty"`
	Incomplete       bool     `json:"incomplete,omitempty"`
}

func readMuseKey(dir string) string {
	if key := strings.TrimSpace(os.Getenv("MUSE2API_KEY")); key != "" {
		return key
	}
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ".env"))
	if parts := envMuseKeyRe.FindSubmatch(raw); len(parts) == 2 {
		if key := strings.Trim(strings.TrimSpace(string(parts[1])), `"'`); key != "" {
			return key
		}
	}
	raw, _ = os.ReadFile(filepath.Join(dir, "data", "apikey.txt"))
	return strings.TrimSpace(string(raw))
}

var museAdminClient = &http.Client{
	Timeout:       115 * time.Second,
	Transport:     &http.Transport{},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (m *Manager) museAdmin(ctx context.Context, cfg ServiceConfig, method, path string, payload, result any) error {
	key := readMuseKey(cfg.ServiceDir)
	if key == "" {
		raw, _ := os.ReadFile(filepath.Join(m.dataDir, "local-services", "muse.key"))
		key = strings.TrimSpace(string(raw))
	}
	if key == "" {
		return kernel.NewAppError(503, "未找到本地 Muse2API 管理密钥")
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return kernel.NewAppError(503, "Muse2API 本地端口无效")
	}
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return kernel.BadAuthRequest("Muse 账号请求格式无效")
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d/admin%s", cfg.Port, path), body)
	if err != nil {
		return kernel.NewAppError(502, "无法构造 Muse2API 请求")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := museAdminClient.Do(req)
	if err != nil {
		return kernel.NewAppError(502, "无法连接本地 Muse2API，操作结果可能未确认，请刷新列表")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 400, 422:
		return kernel.BadAuthRequest("Muse2API 拒绝该操作，请检查账号凭证")
	case 401, 403:
		return kernel.NewAppError(502, "Muse2API 管理鉴权失败，请检查本地配置")
	case 404:
		return kernel.NotFound("本地 Muse2API 接口或账号不存在")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return kernel.NewAppError(502, "Muse2API 管理请求失败")
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(result); err != nil {
		return kernel.NewAppError(502, "Muse2API 管理响应无效")
	}
	return nil
}

func (m *Manager) ListMuseAccounts(ctx context.Context) (MuseAccounts, error) {
	out := MuseAccounts{Accounts: []MuseAccount{}}
	err := m.museAdmin(ctx, m.Config().Muse, http.MethodGet, "/accounts", nil, &out)
	return out, err
}

func (m *Manager) ImportMuseAccount(ctx context.Context, in MuseImport) (MuseActionResult, error) {
	credential := strings.TrimSpace(in.Credential)
	if credential == "" || len(credential) > 65536 || len(in.Label) > 256 {
		return MuseActionResult{}, kernel.BadAuthRequest("请输入有效的账号凭证及备注")
	}
	return m.addMuseAccount(ctx, m.Config().Muse, map[string]any{"label": strings.TrimSpace(in.Label), "cookie_header": credential})
}

func (m *Manager) addMuseAccount(ctx context.Context, cfg ServiceConfig, input any) (MuseActionResult, error) {
	var out MuseActionResult
	err := m.museAdmin(ctx, cfg, http.MethodPost, "/accounts", input, &out)
	out.Incomplete = len(out.EssentialMissing) > 0
	out.EssentialMissing = nil
	return out, err
}

var museID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func (m *Manager) MuseAccountAction(ctx context.Context, id string, remove bool) (MuseActionResult, error) {
	var out MuseActionResult
	if !museID.MatchString(id) {
		return out, kernel.BadAuthRequest("Muse 账号 ID 无效")
	}
	method, path := http.MethodPost, "/accounts/"+id+"/test"
	if remove {
		method, path = http.MethodDelete, "/accounts/"+id
	}
	err := m.museAdmin(ctx, m.Config().Muse, method, path, nil, &out)
	return out, err
}

func (m *Manager) KeepaliveMuseAccounts(ctx context.Context) (MuseActionResult, error) {
	var out MuseActionResult
	err := m.museAdmin(ctx, m.Config().Muse, http.MethodPost, "/accounts/keepalive", nil, &out)
	return out, err
}
