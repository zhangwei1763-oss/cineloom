package localservices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/workspace"
)

type LocalAntigravityConnectResult struct {
	ModelProfiles     []map[string]any `json:"modelProfiles,omitempty"`
	Models            []string         `json:"models"`
	ImageReviewModels []string         `json:"imageReviewModels"`
	AlreadyConnected  bool             `json:"alreadyConnected"`
}

type antigravityCatalogEntry struct {
	ID              string   `json:"id"`
	DisplayName     string   `json:"display_name"`
	InputModalities []string `json:"input_modalities"`
}

var antigravityModelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/+-]{0,199}$`)

func (m *Manager) ConnectLocalAntigravity(ctx context.Context) (*LocalAntigravityConnectResult, error) {
	return m.localAntigravity(ctx, false)
}

// LocalBridgeCatalog refreshes only the CLI catalog, not the saved workspace or its credentials.
func (m *Manager) LocalBridgeCatalog(ctx context.Context, provider string) (any, error) {
	switch provider {
	case "codex":
		return m.localCodex(ctx, true)
	case "antigravity":
		return m.localAntigravity(ctx, true)
	default:
		return nil, kernel.BadAuthRequest("不支持的本机模型渠道")
	}
}
func (m *Manager) localAntigravity(ctx context.Context, preview bool) (*LocalAntigravityConnectResult, error) {
	if m == nil || m.providerConfig == nil {
		return nil, kernel.BadAuthRequest("当前工作区模型配置尚未初始化")
	}
	m.modelBridgeMu.Lock()
	defer m.modelBridgeMu.Unlock()
	if err := antigravityBridge.ensure(ctx); err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, kernel.BadAuthRequest("无法定位本机用户目录")
	}
	key, err := bridgeKey(antigravityBridge.stateDir(home))
	if err != nil {
		return nil, kernel.BadAuthRequest("本机 Antigravity 桥鉴权文件无效")
	}
	base := antigravityBridge.baseURL()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return nil, kernel.BadAuthRequest("无法读取本机 Antigravity 模型")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := bridgeClient(30 * time.Second).Do(req)
	if err != nil {
		return nil, kernel.NewAppError(kernel.CodeUnavailable, "本机 Antigravity 模型列表读取超时")
	}
	defer resp.Body.Close()
	var catalog struct {
		Data []antigravityCatalogEntry `json:"data"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&catalog) != nil {
		return nil, kernel.NewAppError(kernel.CodeUnavailable, "无法读取 Antigravity 模型列表，请确认已在官方 CLI 登录 Google 账号")
	}
	if preview {
		return antigravityCatalog(catalog.Data)
	}
	return m.saveAntigravityChannel(base, key, catalog.Data)
}

func antigravityCatalog(catalog []antigravityCatalogEntry) (*LocalAntigravityConnectResult, error) {
	result := &LocalAntigravityConnectResult{Models: []string{}, ImageReviewModels: []string{}}
	profiles := make([]map[string]any, 0, len(catalog))
	seen := map[string]bool{}
	for _, row := range catalog {
		row.ID = strings.TrimSpace(row.ID)
		if strings.Contains(row.ID, "::") || strings.HasPrefix(row.ID, "gemini-pro-orchestrator") || !antigravityModelID.MatchString(row.ID) || seen[row.ID] {
			continue
		}
		seen[row.ID] = true
		name := row.DisplayName
		if name == "" {
			name = row.ID
		}
		profile := map[string]any{"model": row.ID, "capability": "text", "protocol": "chat-completion", "displayName": "Antigravity · " + name}
		if strings.HasPrefix(row.ID, "gemini-") {
			if slices.Contains(row.InputModalities, "image") {
				profile["inputModalities"] = []string{"image"}
				result.ImageReviewModels = append(result.ImageReviewModels, row.ID)
			}
		}
		result.Models = append(result.Models, row.ID)
		profiles = append(profiles, profile)
	}
	if len(result.Models) == 0 {
		return nil, kernel.NewAppError(kernel.CodeUnavailable, "Antigravity 账号未返回可用模型；没有改动当前配置")
	}
	result.ModelProfiles = profiles
	return result, nil
}
func (m *Manager) saveAntigravityChannel(base, key string, catalog []antigravityCatalogEntry) (*LocalAntigravityConnectResult, error) {
	const channelID = antigravityChannelID
	result, err := antigravityCatalog(catalog)
	if err != nil {
		return nil, err
	}
	profiles := result.ModelProfiles
	for attempt := 0; attempt < 2; attempt++ {
		effective, _, err := m.providerConfig.LoadEffectiveModelConfig()
		if err != nil {
			return nil, err
		}
		cfg := effective.Config
		if cfg == nil {
			cfg = map[string]any{}
		}
		channels, _ := cfg["channels"].([]any)
		channel := map[string]any{
			"id": channelID, "name": "本机 Antigravity", "enabled": true, "apiFormat": "openai",
			"baseUrl": base, "apiKey": key, "models": result.Models, "modelProfiles": profiles,
		}
		result.AlreadyConnected = false
		for i, value := range channels {
			if old, ok := value.(map[string]any); ok && old["id"] == channelID {
				channels[i] = channel
				result.AlreadyConnected = true
				break
			}
		}
		if !result.AlreadyConnected {
			channels = append(channels, channel)
		}
		cfg["channels"] = channels
		body, err := json.Marshal(cfg)
		if err != nil {
			return nil, err
		}
		_, err = m.providerConfig.SaveLocalModelConfigRevision(body, effective.Revision)
		if errors.Is(err, workspace.ErrProviderConfigRevisionConflict) && attempt == 0 {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("保存本机 Antigravity 渠道失败：%w", err)
		}
		return result, nil
	}
	return nil, workspace.ErrProviderConfigRevisionConflict
}
