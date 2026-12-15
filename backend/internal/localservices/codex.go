package localservices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/workspace"
)

const (
	defaultCodexBridgePort = 18624
	localCodexChannelID    = "local-codex"
	localCodexChannelName  = "本机 Codex"
)

// LocalCodexConnectResult summarizes the connected local Codex Bridge channel without exposing its key.
type LocalCodexConnectResult struct {
	ModelProfiles    []map[string]any `json:"modelProfiles,omitempty"`
	ChannelID        string           `json:"channelId"`
	Name             string           `json:"name"`
	BaseURL          string           `json:"baseUrl"`
	Models           []string         `json:"models"`
	DefaultModel     string           `json:"defaultModel"`
	AlreadyConnected bool             `json:"alreadyConnected"`
}

type codexCatalogEntry struct {
	IsDefault       bool     `json:"is_default"`
	ID              string   `json:"id"`
	DisplayName     string   `json:"display_name"`
	InputModalities []string `json:"input_modalities"`
}

var codexConfigModelRE = regexp.MustCompile(`(?m)^\s*model\s*=\s*["']([^"'\r\n]+)["']`)

// ConnectLocalCodex discovers the local BeefTV-Codex-Bridge service on 127.0.0.1:18624,
// fetches its live Codex model catalog, and upserts the "local-codex" channel into the
// active workspace model configuration.
func (m *Manager) ConnectLocalCodex(ctx context.Context) (*LocalCodexConnectResult, error) {
	return m.localCodex(ctx, false)
}

func (m *Manager) localCodex(ctx context.Context, preview bool) (*LocalCodexConnectResult, error) {
	if m == nil || m.providerConfig == nil {
		return nil, kernel.BadAuthRequest("当前工作区模型配置尚未初始化")
	}

	m.modelBridgeMu.Lock()
	defer m.modelBridgeMu.Unlock()
	if strings.TrimSpace(os.Getenv("BEEFTV_CODEX_BRIDGE_URL")) == "" && strings.TrimSpace(os.Getenv("BEEFTV_CODEX_BRIDGE_KEY_FILE")) == "" {
		if err := codexBridge.ensure(ctx); err != nil {
			return nil, err
		}
	}
	keyPath, err := resolveCodexBridgeKeyPath()
	if err != nil {
		return nil, kernel.BadAuthRequest(err.Error())
	}
	rawKey, err := os.ReadFile(keyPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, kernel.BadAuthRequest("未找到本机 Codex Bridge 密钥（~/Library/Application Support/BeefTV-Codex-Bridge/local.key），请先启动本机 Codex Bridge 服务")
		}
		return nil, kernel.BadAuthRequest(fmt.Sprintf("读取本机 Codex Bridge 密钥失败：%v", err))
	}
	key := strings.TrimSpace(string(rawKey))
	if key == "" {
		return nil, kernel.BadAuthRequest("本机 Codex Bridge 密钥为空，请重启 Codex Bridge 服务后重试")
	}

	baseURL := resolveCodexBridgeBaseURL()
	catalog, err := fetchLocalCodexModels(ctx, baseURL, key)
	if err != nil {
		return nil, err
	}
	if len(catalog) == 0 {
		return nil, kernel.BadAuthRequest("本机 Codex Bridge 未返回可用模型，请确认本机 Codex 已登录")
	}

	models := make([]string, 0, len(catalog))
	profiles := make([]map[string]any, 0, len(catalog))
	defaultID := ""
	for _, entry := range catalog {
		if entry.IsDefault {
			defaultID = entry.ID
		}
		models = append(models, entry.ID)
		name := entry.DisplayName
		if name == "" {
			name = entry.ID
		}
		profile := map[string]any{"model": entry.ID, "capability": "text", "protocol": "chat-completion", "displayName": name}
		if len(entry.InputModalities) > 0 {
			profile["inputModalities"] = entry.InputModalities
		}
		profiles = append(profiles, profile)
	}
	preferred := preferredCodexModel(models, defaultID)
	if preview {
		return &LocalCodexConnectResult{Models: models, ModelProfiles: profiles, DefaultModel: preferred}, nil
	}

	alreadyConnected := false
	qualified := localCodexChannelID + "::" + preferred
	for attempt := 0; attempt < 2; attempt++ {
		effective, _, loadErr := m.providerConfig.LoadEffectiveModelConfig()
		if loadErr != nil {
			return nil, fmt.Errorf("读取本地模型配置失败：%w", loadErr)
		}
		cfg := effective.Config
		if cfg == nil {
			cfg = map[string]any{}
		}
		channels, _ := cfg["channels"].([]any)
		nextChannel := map[string]any{
			"id":            localCodexChannelID,
			"name":          localCodexChannelName,
			"enabled":       true,
			"apiFormat":     "openai",
			"apiKey":        key,
			"baseUrl":       baseURL,
			"models":        models,
			"modelProfiles": profiles,
		}
		replaced := false
		alreadyConnected = false
		for i, item := range channels {
			ch, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if fmt.Sprint(ch["id"]) == localCodexChannelID {
				alreadyConnected = true
				channels[i] = nextChannel
				replaced = true
				break
			}
		}
		if !replaced {
			channels = append(channels, nextChannel)
		}
		cfg["channels"] = channels
		if existing := strings.TrimSpace(fmt.Sprint(cfg["assistantModel"])); existing == "" || cfg["assistantModel"] == nil {
			cfg["assistantModel"] = qualified
		}
		if strings.TrimSpace(fmt.Sprint(cfg["textModel"])) == "" || cfg["textModel"] == nil {
			cfg["textModel"] = qualified
		}
		encoded, marshalErr := json.Marshal(cfg)
		if marshalErr != nil {
			return nil, fmt.Errorf("序列化模型配置失败：%w", marshalErr)
		}
		_, saveErr := m.providerConfig.SaveLocalModelConfigRevision(encoded, effective.Revision)
		if errors.Is(saveErr, workspace.ErrProviderConfigRevisionConflict) && attempt == 0 {
			continue
		}
		if saveErr != nil {
			return nil, fmt.Errorf("保存本机 Codex 渠道配置失败：%w", saveErr)
		}
		break
	}

	return &LocalCodexConnectResult{
		ChannelID:        localCodexChannelID,
		Name:             localCodexChannelName,
		BaseURL:          baseURL,
		Models:           models,
		DefaultModel:     preferred,
		AlreadyConnected: alreadyConnected,
	}, nil
}

func resolveCodexBridgeBaseURL() string {
	if override := strings.TrimRight(strings.TrimSpace(os.Getenv("BEEFTV_CODEX_BRIDGE_URL")), "/"); override != "" {
		if strings.HasSuffix(override, "/v1") {
			return override
		}
		return override + "/v1"
	}
	return fmt.Sprintf("http://127.0.0.1:%d/v1", defaultCodexBridgePort)
}

func resolveCodexBridgeKeyPath() (string, error) {
	if override := strings.TrimSpace(os.Getenv("BEEFTV_CODEX_BRIDGE_KEY_FILE")); override != "" {
		return override, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", errors.New("无法定位用户目录以查找本机 Codex Bridge 密钥")
	}
	return filepath.Join(codexBridge.stateDir(home), "local.key"), nil
}

func fetchLocalCodexModels(ctx context.Context, baseURL, key string) ([]codexCatalogEntry, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/models", nil)
	if err != nil {
		return nil, kernel.BadAuthRequest("构建本机 Codex 请求失败")
	}
	req.Header.Set("Authorization", "Bearer "+key)

	client := &http.Client{
		Timeout:   28 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, context.Canceled
		}
		return nil, kernel.NewAppError(kernel.CodeUnavailable, "无法连接本机 Codex Bridge（127.0.0.1:18624），请确认 Codex Bridge 后台服务正在运行")
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, kernel.NewAppError(kernel.CodeUnavailable, "读取本机 Codex 模型列表失败")
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, kernel.BadAuthRequest("本机 Codex Bridge 鉴权失败，请检查 local.key 或重启 Codex Bridge")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, kernel.NewAppError(kernel.CodeUnavailable, fmt.Sprintf("本机 Codex Bridge 返回异常状态（HTTP %d）", resp.StatusCode))
	}

	var parsed struct {
		Data []codexCatalogEntry `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, kernel.NewAppError(kernel.CodeUnavailable, "无法解析本机 Codex 返回的模型目录")
	}
	seen := make(map[string]struct{}, len(parsed.Data))
	out := make([]codexCatalogEntry, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		item.ID = id
		out = append(out, item)
	}
	return out, nil
}

func preferredCodexModel(models []string, defaults ...string) string {
	if len(models) == 0 {
		return ""
	}
	configPath := strings.TrimSpace(os.Getenv("BEEFTV_CODEX_CONFIG_FILE"))
	if configPath == "" {
		if root := strings.TrimSpace(os.Getenv("CODEX_HOME")); root != "" {
			configPath = filepath.Join(root, "config.toml")
		} else if home, err := os.UserHomeDir(); err == nil && home != "" {
			configPath = filepath.Join(home, ".codex", "config.toml")
		}
	}
	if configPath != "" {
		if raw, err := os.ReadFile(configPath); err == nil {
			top := regexp.MustCompile(`(?m)^[ \t]*\[`).Split(string(raw), 2)[0]
			if m := codexConfigModelRE.FindStringSubmatch(top); len(m) >= 2 {
				wanted := strings.TrimSpace(string(m[1]))
				for _, id := range models {
					if id == wanted {
						return id
					}
				}
			}
		}
	}
	for _, id := range models {
		if len(defaults) > 0 && id == defaults[0] {
			return id
		}
	}
	return models[0]
}
