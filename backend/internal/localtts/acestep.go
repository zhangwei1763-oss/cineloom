package localtts

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	AceStepOrigin  = "https://ace-music-ace-step-v1-5.hf.space"
	AceStepBaseURL = AceStepOrigin + "/gradio_api"
)

var (
	aceStepSlot     = make(chan struct{}, 1)
	aceStepClient   = &http.Client{Timeout: 4 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	aceDurationExpr = regexp.MustCompile(`(?i)(?:duration|dur|sec|seconds|时长|长度)\s*[:=：]?\s*(\d{1,3})\s*(?:s|sec|秒)?|\b(\d{2,3})\s*(?:s|sec|秒)\b`)
)

// AceStepClient calls the public ACE-Step 1.5 Gradio Space to generate
// instrumental background music without requiring a local GPU.
type AceStepClient struct {
	origin string
}

func DefaultAceStep() *AceStepClient { return &AceStepClient{origin: AceStepOrigin} }

func CheckAceStep(ctx context.Context, token string) error {
	return DefaultAceStep().Check(ctx, token)
}

func (a *AceStepClient) baseOrigin() string {
	if strings.TrimSpace(a.origin) == "" {
		return AceStepOrigin
	}
	return strings.TrimRight(a.origin, "/")
}

func (a *AceStepClient) doRequest(ctx context.Context, method, path, contentType, token string, body []byte, limit int64) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.baseOrigin()+path, reader)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if tok := strings.TrimSpace(token); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	res, err := aceStepClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("ACE-Step 网络异常或等待超时")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return nil, errors.New("ACE-Step 鉴权失败，请检查 Hugging Face Token 是否有效")
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ACE-Step HTTP %d，请稍后重试", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("ACE-Step 响应中断或超限")
	}
	return b, nil
}

type aceGradioConfig struct {
	Components []struct {
		ID    int            `json:"id"`
		Type  string         `json:"type"`
		Props map[string]any `json:"props"`
	} `json:"components"`
	Dependencies []struct {
		ID      int    `json:"id"`
		APIName string `json:"api_name"`
		Inputs  []int  `json:"inputs"`
	} `json:"dependencies"`
}

func (a *AceStepClient) loadGenerationSpec(ctx context.Context, token string) (int, []any, map[string]int, error) {
	b, err := a.doRequest(ctx, http.MethodGet, "/config", "", token, nil, 8<<20)
	if err != nil {
		return 0, nil, nil, err
	}
	var cfg aceGradioConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return 0, nil, nil, errors.New("ACE-Step 服务配置解析失败")
	}
	compByID := make(map[int]struct {
		typ   string
		props map[string]any
	}, len(cfg.Components))
	for _, c := range cfg.Components {
		compByID[c.ID] = struct {
			typ   string
			props map[string]any
		}{typ: c.Type, props: c.Props}
	}
	for _, dep := range cfg.Dependencies {
		if dep.APIName != "generation_wrapper" {
			continue
		}
		defaults := make([]any, len(dep.Inputs))
		byLabel := make(map[string]int, len(dep.Inputs))
		for idx, cid := range dep.Inputs {
			c := compByID[cid]
			if c.typ == "state" {
				defaults[idx] = nil
				continue
			}
			if c.props != nil {
				defaults[idx] = c.props["value"]
				if lbl, ok := c.props["label"].(string); ok && strings.TrimSpace(lbl) != "" {
					key := strings.ToLower(strings.TrimSpace(lbl))
					if _, exists := byLabel[key]; !exists {
						byLabel[key] = idx
					}
				}
			}
		}
		return dep.ID, defaults, byLabel, nil
	}
	return 0, nil, nil, errors.New("ACE-Step 接口未找到 generation_wrapper 端点")
}

func (a *AceStepClient) Check(ctx context.Context, token string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, _, _, err := a.loadGenerationSpec(ctx, token)
	return err
}

func parseAceStepDurationSeconds(instructions string) int {
	text := strings.TrimSpace(instructions)
	if text == "" {
		return 90
	}
	if n, err := strconv.Atoi(text); err == nil {
		return clampAceDuration(n)
	}
	if m := aceDurationExpr.FindStringSubmatch(text); len(m) >= 3 {
		raw := m[1]
		if raw == "" {
			raw = m[2]
		}
		if n, err := strconv.Atoi(raw); err == nil {
			return clampAceDuration(n)
		}
	}
	return 90
}

func clampAceDuration(sec int) int {
	if sec < 10 {
		return 10
	}
	if sec > 240 {
		return 240
	}
	return sec
}

func aceStepSessionHash() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "cl" + hex.EncodeToString(b[:])
}

func (a *AceStepClient) GenerateAceStep(ctx context.Context, prompt, instructions, format, apiKey string, thinking bool) ([]byte, string, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil, "", errors.New("请输入音乐风格提示词")
	}
	select {
	case aceStepSlot <- struct{}{}:
		defer func() { <-aceStepSlot }()
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}

	fnIndex, values, byLabel, err := a.loadGenerationSpec(ctx, apiKey)
	if err != nil {
		return nil, "", err
	}
	setByLabel := func(label string, fallbackIdx int, val any) {
		if idx, ok := byLabel[strings.ToLower(label)]; ok && idx >= 0 && idx < len(values) {
			values[idx] = val
			return
		}
		if fallbackIdx >= 0 && fallbackIdx < len(values) {
			values[fallbackIdx] = val
		}
	}

	durationSec := parseAceStepDurationSeconds(instructions)
	audioFmt := "mp3"
	if strings.EqualFold(strings.TrimSpace(format), "wav") {
		audioFmt = "wav"
	}

	// Build final music prompt; keep instrumental by default unless explicit lyrics tags provided.
	lyrics := "[Instrumental]"
	extra := strings.TrimSpace(instructions)
	if strings.Contains(extra, "[verse]") || strings.Contains(extra, "[chorus]") {
		lyrics = extra
	} else if extra != "" {
		cleaned := strings.TrimSpace(aceDurationExpr.ReplaceAllString(extra, ""))
		if cleaned != "" && !strings.Contains(strings.ToLower(prompt), strings.ToLower(cleaned)) {
			prompt = prompt + ", " + cleaned
		}
	}
	if lyrics == "[Instrumental]" && !strings.Contains(strings.ToLower(prompt), "instrumental") && !strings.Contains(prompt, "纯音乐") {
		prompt = prompt + ", instrumental, no vocals"
	}

	setByLabel("models", 0, "acestep-v15-xl-turbo")
	if len(values) > 1 {
		values[1] = "custom"
	}
	setByLabel("Prompt", 4, prompt)
	setByLabel("Lyrics", 5, lyrics)
	setByLabel("Audio Duration (seconds)", 15, durationSec)
	setByLabel("batch size", 16, 1)
	setByLabel("Audio Format", 30, audioFmt)
	setByLabel("Thinking", 32, thinking)

	sessionHash := aceStepSessionHash()
	joinBody, _ := json.Marshal(map[string]any{
		"fn_index":     fnIndex,
		"session_hash": sessionHash,
		"data":         values,
	})
	if _, err := a.doRequest(ctx, http.MethodPost, "/gradio_api/queue/join", "application/json", apiKey, joinBody, 1<<20); err != nil {
		return nil, "", err
	}

	dataURL := a.baseOrigin() + "/gradio_api/queue/data?session_hash=" + url.QueryEscape(sessionHash)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dataURL, nil)
	if err != nil {
		return nil, "", err
	}
	if tok := strings.TrimSpace(apiKey); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	res, err := aceStepClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		return nil, "", errors.New("ACE-Step 队列等待超时或网络中断")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("ACE-Step 队列 HTTP %d，请稍后重试", res.StatusCode)
	}

	audioPath, err := readAceStepQueueResult(res.Body)
	if err != nil {
		return nil, "", err
	}
	audioBytes, err := a.downloadAudio(ctx, audioPath, apiKey)
	if err != nil {
		return nil, "", err
	}
	mimeType := "audio/mpeg"
	if audioFmt == "wav" || (len(audioBytes) >= 4 && string(audioBytes[:4]) == "RIFF") {
		mimeType = "audio/wav"
	}
	return audioBytes, mimeType, nil
}

func readAceStepQueueResult(r io.Reader) (string, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 8<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" {
			continue
		}
		var evt struct {
			Msg     string `json:"msg"`
			Success bool   `json:"success"`
			Output  struct {
				Error string            `json:"error"`
				Data  []json.RawMessage `json:"data"`
			} `json:"output"`
		}
		if json.Unmarshal([]byte(payload), &evt) != nil {
			continue
		}
		switch evt.Msg {
		case "unexpected_error":
			return "", errors.New("ACE-Step 云端推理发生未知错误，请稍后重试")
		case "process_completed":
			if !evt.Success {
				msg := strings.TrimSpace(evt.Output.Error)
				if strings.Contains(strings.ToLower(msg), "zerogpu quota") {
					return "", errors.New("ACE-Step 免费 ZeroGPU 额度已用完，请在渠道设置中填写免费 Hugging Face Token（hf_...）或稍后重试")
				}
				if msg == "" {
					msg = "服务暂时不可用"
				}
				return "", fmt.Errorf("ACE-Step 生成失败：%s", msg)
			}
			for _, raw := range evt.Output.Data {
				var fileObj struct {
					URL  string `json:"url"`
					Path string `json:"path"`
				}
				if json.Unmarshal(raw, &fileObj) == nil {
					if strings.TrimSpace(fileObj.URL) != "" {
						return strings.TrimSpace(fileObj.URL), nil
					}
					if strings.TrimSpace(fileObj.Path) != "" {
						return strings.TrimSpace(fileObj.Path), nil
					}
				}
			}
			return "", errors.New("ACE-Step 未返回音频文件")
		}
	}
	if err := scanner.Err(); err != nil {
		return "", errors.New("ACE-Step 结果流读取中断")
	}
	return "", errors.New("ACE-Step 未返回完成事件")
}

func (a *AceStepClient) downloadAudio(ctx context.Context, rawRef, token string) ([]byte, error) {
	var targetPath string
	if strings.HasPrefix(rawRef, "http://") || strings.HasPrefix(rawRef, "https://") {
		u, err := url.Parse(rawRef)
		originU, _ := url.Parse(a.baseOrigin())
		if err != nil || originU == nil || !strings.EqualFold(u.Host, originU.Host) {
			return nil, errors.New("ACE-Step 返回了非法音频地址")
		}
		targetPath = u.RequestURI()
	} else {
		targetPath = "/gradio_api/file=" + rawRef
	}
	data, err := a.doRequest(ctx, http.MethodGet, targetPath, "", token, nil, 64<<20)
	if err != nil {
		return nil, err
	}
	if len(data) < 256 {
		return nil, errors.New("ACE-Step 返回的音频为空或已损坏")
	}
	return data, nil
}
