package localservices

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func (m *Manager) buildMuseStatus(ctx context.Context, cfg ServiceConfig, slot serviceSlot) ServiceStatus {
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", cfg.Port)
	st := ServiceStatus{
		ID:          ServiceMuse,
		Label:       "Muse2API（文生图 / 文生视频）",
		State:       slot.state,
		Owned:       slot.owned,
		AutoStart:   cfg.AutoStart,
		Port:        cfg.Port,
		CDPPort:     cfg.CDPPort,
		BaseURL:     baseURL,
		AdminURL:    baseURL + "/admin",
		ServiceDir:  cfg.ServiceDir,
		PythonPath:  cfg.PythonPath,
		ProfileRoot: cfg.ProfileRoot,
		LastError:   slot.lastError,
		Warning:     slot.warning,
	}
	if slot.child != nil && !slot.child.exited && slot.child.cmd != nil && slot.child.cmd.Process != nil {
		st.PID = slot.child.cmd.Process.Pid
	}
	if slot.starting {
		st.State = StateStarting
		return st
	}
	key, _ := resolveOrCreateMuseKey(m.dataDir, cfg.ServiceDir)
	if key != "" {
		st.AdminURL = baseURL + "/admin?key=" + url.QueryEscape(key)
	}
	if slot.owned && slot.child != nil && !slot.child.exited {
		if m.probeMuseIdentity(ctx, cfg.Port, slot.child.nonce) {
			st.State = StateRunning
		} else {
			st.State = StateError
			if st.LastError == "" {
				st.LastError = "Muse2API 进程存活但健康检查未响应"
			}
		}
		return st
	}
	if tcpPortInUse(cfg.Port) {
		if m.probeMuseRunning(ctx, cfg.Port, key, "") {
			st.State = StateExternal
			st.Owned = false
			st.LastError = ""
			st.Warning = "外部 Muse2API 实例正在运行并已接入"
		} else {
			st.State = StatePortConflict
			st.LastError = fmt.Sprintf("端口 %d 被其他程序占用", cfg.Port)
		}
		return st
	}
	if cfg.ServiceDir == "" || !isFile(filepath.Join(cfg.ServiceDir, "app.py")) {
		st.State = StateUnconfigured
	} else if st.State == StateRunning || st.State == StateExternal || st.State == StatePortConflict {
		st.State = StateStopped
	}
	return st
}

type indexTTSHealthPayload struct {
	OK           bool   `json:"ok"`
	Nonce        string `json:"nonce"`
	VoicesDir    string `json:"voices_dir"`
	WeightsReady bool   `json:"weights_ready"`
	WhisperReady bool   `json:"whisper_ready"`
	Loaded       bool   `json:"loaded"`
	Loading      bool   `json:"loading"`
	Hardware     string `json:"hardware"`
	Device       string `json:"device"`
	Error        string `json:"error"`
}

func (m *Manager) buildIndexTTSStatus(ctx context.Context, cfg ServiceConfig, slot serviceSlot) ServiceStatus {
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", cfg.Port)
	st := ServiceStatus{
		ID:           ServiceIndexTTS,
		PortableMode: runtime.GOOS == "windows",
		Label:        "IndexTTS 2.5（本地声音克隆）",
		State:        slot.state,
		Owned:        slot.owned,
		AutoStart:    cfg.AutoStart,
		Port:         cfg.Port,
		BaseURL:      baseURL,
		ServiceDir:   cfg.ServiceDir,
		PythonPath:   cfg.PythonPath,
		ModelDir:     cfg.ModelDir,
		LastError:    slot.lastError,
		Warning:      slot.warning,
	}
	if st.PortableMode {
		st.PortableURL = indexShareURL()
		root := filepath.Dir(cfg.ServiceDir)
		if cfg.PythonPath == filepath.Join(root, "runtime", "python.exe") {
			st.PortableDir = root
		}
	}
	if slot.child != nil && !slot.child.exited && slot.child.cmd != nil && slot.child.cmd.Process != nil {
		st.PID = slot.child.cmd.Process.Pid
	}
	if slot.starting {
		st.State = StateStarting
		return st
	}
	key, _ := resolveOrCreateIndexTTSKey(m.dataDir)
	if health, ok := m.probeIndexTTSHealth(ctx, cfg.Port, key); ok {
		wr := health.WeightsReady
		ld := health.Loaded
		lg := health.Loading
		synced := sameDirPath(health.VoicesDir, m.voicesDir)
		st.WeightsReady = &wr
		st.ModelLoaded = &ld
		st.ModelLoading = &lg
		st.Device = health.Device
		st.Hardware = health.Hardware
		st.VoicesDirSynced = &synced
		if slot.owned && slot.child != nil && !slot.child.exited && health.Nonce == slot.child.nonce {
			st.State = StateRunning
			st.LastError = health.Error
		} else {
			st.State = StateExternal
			st.Owned = false
			st.LastError = health.Error
			if !synced && m.voicesDir != "" {
				st.Warning = "外部 IndexTTS 2.5 使用了旧音色目录，请关闭外部终端后在软件内启动以同步内置音色库"
			} else {
				st.Warning = "外部 IndexTTS 2.5 实例正在运行并已接入"
			}
		}
		return st
	}
	if tcpPortInUse(cfg.Port) {
		st.State = StatePortConflict
		st.LastError = fmt.Sprintf("端口 %d 被其他程序占用或密钥不匹配", cfg.Port)
		return st
	}
	if cfg.ServiceDir == "" {
		st.State = StateUnconfigured
	} else if st.State == StateRunning || st.State == StateExternal || st.State == StatePortConflict {
		st.State = StateStopped
	}
	return st
}

func (m *Manager) probeMuseIdentity(ctx context.Context, port int, expectedNonce string) bool {
	url := fmt.Sprintf("http://127.0.0.1:%d/_cineloom/identity", port)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var body struct {
		Service string `json:"service"`
		Nonce   string `json:"nonce"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body) != nil {
		return false
	}
	return body.Service == "muse2api" && (expectedNonce == "" || body.Nonce == expectedNonce)
}

func (m *Manager) probeMuseRunning(ctx context.Context, port int, key, expectedNonce string) bool {
	if expectedNonce != "" {
		return m.probeMuseIdentity(ctx, port, expectedNonce)
	}
	healthURL := fmt.Sprintf("http://127.0.0.1:%d/healthz", port)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
	if err != nil {
		return false
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	// Verify it is actually Muse2API by querying /v1/models with Bearer key.
	modelsURL := fmt.Sprintf("http://127.0.0.1:%d/v1/models", port)
	mreq, err := http.NewRequestWithContext(ctx, http.MethodGet, modelsURL, nil)
	if err != nil {
		return false
	}
	if key != "" {
		mreq.Header.Set("Authorization", "Bearer "+key)
	}
	mresp, err := m.httpClient.Do(mreq)
	if err != nil {
		return false
	}
	defer mresp.Body.Close()
	return mresp.StatusCode == http.StatusOK
}

func (m *Manager) probeIndexTTSHealth(ctx context.Context, port int, key string) (indexTTSHealthPayload, bool) {
	var payload indexTTSHealthPayload
	url := fmt.Sprintf("http://127.0.0.1:%d/health", port)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return payload, false
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return payload, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return payload, false
	}
	// Older IndexTTS 2.5 workers include all voice IDs in /health. A large library can exceed 16 KiB.
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return payload, false
	}
	return payload, true
}

func museVideoCapabilityConfig() map[string]any {
	return map[string]any{
		"version": 1,
		"video": map[string]any{
			"references": map[string]any{
				"promptMaxChars":          0,
				"minImages":               0,
				"maxImages":               10,
				"maxImageBytes":           40 * 1024 * 1024,
				"maxVideos":               3,
				"maxVideoBytes":           40 * 1024 * 1024,
				"maxVideoDurationSeconds": 120,
				"maxAudios":               3,
				"maxAudioBytes":           40 * 1024 * 1024,
				"maxAudioDurationSeconds": 120,
			},
			"duration":          map[string]any{"selection": "range", "min": 4, "max": 30, "step": 1, "default": 6},
			"ratios":            []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9"},
			"defaultRatio":      "16:9",
			"resolutions":       []string{"720p"},
			"defaultResolution": "720p",
			"generateAudio":     map[string]any{"supported": true, "default": true},
			"watermark":         map[string]any{"supported": false, "default": false},
			"operations":        []string{"text_to_video", "image_to_video", "reference_to_video"},
			"defaultOperation":  "text_to_video",
		},
	}
}

func (m *Manager) ensureMuseChannel(port int, key string) {
	if m.providerConfig == nil || key == "" {
		return
	}
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	_, _, _ = m.providerConfig.UpdateCatalog("", func(config map[string]any) (string, error) {
		channels, _ := config["channels"].([]any)
		for _, item := range channels {
			ch, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if ch["id"] == "muse-standalone" {
				// Preserve user edits; keep local key aligned and backfill default audio capability if missing.
				if strings.HasPrefix(fmt.Sprint(ch["baseUrl"]), "http://127.0.0.1:") {
					ch["baseUrl"] = baseURL
					ch["apiKey"] = key
				}
				if profiles, ok := ch["modelProfiles"].([]any); ok {
					for _, rawProfile := range profiles {
						profile, ok := rawProfile.(map[string]any)
						if !ok || fmt.Sprint(profile["model"]) != "muse-video" {
							continue
						}
						// Always keep muse-standalone's muse-video capability aligned with Muse Video 2 (4-30s, 720p, 6 ratios).
						profile["capabilityConfig"] = museVideoCapabilityConfig()
					}
				}
				return "", nil
			}
		}
		channels = append(channels, map[string]any{
			"id":      "muse-standalone",
			"name":    "独立 muse2api",
			"enabled": true,
			"apiKey":  key,
			"baseUrl": baseURL,
			"models":  []string{"muse-image", "muse-video"},
			"modelProfiles": []map[string]any{
				{"model": "muse-image", "capability": "image", "protocol": "muse-local-image", "displayName": "Muse · 图片"},
				{"model": "muse-video", "capability": "video", "protocol": "muse-local-video", "displayName": "Muse · 视频", "capabilityConfig": museVideoCapabilityConfig()},
			},
		})
		config["channels"] = channels
		return "", nil
	})
}

// LocalWhisperEndpoint returns the loopback Whisper /inference endpoint hosted
// inside CineLoom's managed IndexTTS 2.5 Python environment, along with its Bearer token,
// only after verifying that the local service is reachable and reports whisper_ready=true.
func (m *Manager) LocalWhisperEndpoint() (string, string) {
	if m == nil {
		return "", ""
	}
	cfg := m.Config().IndexTTS
	if cfg.Port <= 0 || cfg.Port > 65535 || strings.TrimSpace(cfg.PythonPath) == "" {
		return "", ""
	}
	key, err := resolveOrCreateIndexTTSKey(m.dataDir)
	if err != nil || strings.TrimSpace(key) == "" {
		return "", ""
	}
	probeCtx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	health, ok := m.probeIndexTTSHealth(probeCtx, cfg.Port, key)
	if !ok || !health.WhisperReady {
		return "", ""
	}
	return fmt.Sprintf("http://127.0.0.1:%d", cfg.Port), key
}

func (m *Manager) ensureIndexTTSChannel(port int, key string) {
	if m.providerConfig == nil || key == "" {
		return
	}
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	_, _, _ = m.providerConfig.UpdateCatalog("", func(config map[string]any) (string, error) {
		channels, _ := config["channels"].([]any)
		for _, item := range channels {
			ch, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if ch["id"] == "local-indextts" {
				// Do NOT overwrite audio.voices; voice library is served dynamically from /api/local-tts/voices.
				if strings.HasPrefix(fmt.Sprint(ch["baseUrl"]), "http://127.0.0.1:") {
					ch["baseUrl"] = baseURL
					ch["apiKey"] = key
					ch["name"] = "本机 IndexTTS 2.5"
					profiles, _ := ch["modelProfiles"].([]any)
					for _, raw := range profiles {
						p, _ := raw.(map[string]any)
						if p["model"] != "indextts-voice-clone" {
							continue
						}
						p["displayName"] = "IndexTTS 2.5 · 本机声音克隆"
						cap, _ := p["capabilityConfig"].(map[string]any)
						if cap == nil {
							cap = map[string]any{"version": 1}
							p["capabilityConfig"] = cap
						}
						audio, _ := cap["audio"].(map[string]any)
						if audio == nil {
							audio = map[string]any{}
							cap["audio"] = audio
						}
						audio["speedMin"], audio["speedMax"], audio["supportsInstructions"] = 0.5, 2.0, true
					}
				}
				return "", nil
			}
		}
		channels = append(channels, map[string]any{
			"id":      "local-indextts",
			"name":    "本机 IndexTTS 2.5",
			"enabled": true,
			"apiKey":  key,
			"baseUrl": baseURL,
			"models":  []string{"indextts-voice-clone"},
			"modelProfiles": []map[string]any{
				{
					"model":       "indextts-voice-clone",
					"capability":  "audio",
					"protocol":    "indextts-local-speech",
					"displayName": "IndexTTS 2.5 · 本机声音克隆",
					"capabilityConfig": map[string]any{
						"version": 1,
						"audio": map[string]any{
							"operations":           []string{"synthesize"},
							"formats":              []string{"wav"},
							"defaultFormat":        "wav",
							"supportsInstructions": true, "speedMin": 0.5,
							"speedMax": 2.0,
						},
					},
				},
			},
		})
		config["channels"] = channels
		return "", nil
	})
}

func tcpPortInUse(port int) bool {
	if port <= 0 {
		return false
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// pickFreeLoopbackPort finds an available TCP port on 127.0.0.1, scanning upward
// from preferred+1 first and falling back to an OS-assigned ephemeral port.
func pickFreeLoopbackPort(preferred int) int {
	start := preferred + 1
	if start < 1024 {
		start = DefaultMuseCDPPort + 1
	}
	for p := start; p <= start+60 && p <= 65535; p++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			_ = ln.Close()
			return p
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0
	}
	defer ln.Close()
	if addr, ok := ln.Addr().(*net.TCPAddr); ok {
		return addr.Port
	}
	return 0
}

func sameDirPath(a, b string) bool {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	if ra, err := filepath.EvalSymlinks(a); err == nil {
		a = ra
	}
	if rb, err := filepath.EvalSymlinks(b); err == nil {
		b = rb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}
