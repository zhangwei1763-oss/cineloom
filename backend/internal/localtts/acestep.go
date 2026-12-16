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
	aceQuotaPattern = regexp.MustCompile(`([0-9]{1,6})s requested vs\. ([0-9]{1,6})s left`)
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

// The public Space can serve /config and accept jobs even when both
// model initializations failed. Never expose its traceback to the user.
func aceReadiness(cfg aceGradioConfig) error {
	disabled := false
	for _, c := range cfg.Components {
		label, _ := c.Props["label"].(string)
		value, _ := c.Props["value"].(string)
		if c.Type == "button" && strings.Contains(strings.ToLower(value), "generate music") && c.Props["interactive"] == false {
			disabled = true
		}
		if c.Type != "textbox" || !strings.EqualFold(strings.TrimSpace(label), "status") {
			continue
		}
		status := strings.ToLower(value)
		if strings.Contains(status, "error initializing model") || strings.Contains(status, "model not fully initialized") {
			if strings.Contains(status, "401") && strings.Contains(status, "is expired") {
				return errors.New("ACE-Step 云端服务加载模型时凭据过期（401），需服务维护方恢复；无需更换个人 Token，未提交生成")
			}
			if strings.Contains(status, "401") || strings.Contains(status, "403") {
				return errors.New("ACE-Step 云端服务下载模型时鉴权失败，需服务维护方恢复，未提交生成")
			}
			return errors.New("ACE-Step 云端模型初始化失败，请稍后测试连接，未提交生成")
		}
	}
	if disabled {
		return errors.New("ACE-Step 云端生成按钮已禁用，模型尚不可用，未提交生成")
	}
	return nil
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
	if err := aceReadiness(cfg); err != nil {
		return 0, nil, nil, err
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

	setByLabel("models", 0, "acestep-v15-turbo")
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
	join, err := a.doRequest(ctx, http.MethodPost, "/gradio_api/queue/join", "application/json", apiKey, joinBody, 1<<20)
	if err != nil {
		return nil, "", err
	}

	var joined struct {
		ID string `json:"event_id"`
	}
	if json.Unmarshal(join, &joined) != nil || joined.ID == "" {
		return nil, "", errors.New("ACE-Step 入队失败，未获得任务编号")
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

	audioPath, err := readAceStepEvents(res.Body, joined.ID)
	if err != nil {
		return nil, "", err
	}
	audioBytes, err := a.downloadAudio(ctx, audioPath, apiKey)
	if err != nil {
		return nil, "", err
	}
	mimeType := "audio/mpeg"
	if string(audioBytes[:4]) == "RIFF" {
		mimeType = "audio/wav"
	}
	return audioBytes, mimeType, nil
}

// generation_wrapper returns eight audio controls followed by All Generated Files.
// The final controls may be gr.skip(); earlier updates can contain the only file.
func aceAudioRef(v any, depth int) string {
	if depth > 8 {
		return ""
	}
	switch x := v.(type) {
	case string:
		ref := strings.TrimSpace(x)
		u, err := url.Parse(ref)
		if err == nil && strings.HasPrefix(u.Path, "/") {
			path := strings.ToLower(u.Path)
			if strings.HasSuffix(path, ".mp3") || strings.HasSuffix(path, ".wav") {
				return ref
			}
		}
	case map[string]any:
		for _, k := range []string{"url", "path", "value", "file", "files", "data"} {
			if ref := aceAudioRef(x[k], depth+1); ref != "" {
				return ref
			}
		}
	case []any:
		for _, item := range x {
			if ref := aceAudioRef(item, depth+1); ref != "" {
				return ref
			}
		}
	}
	return ""
}

// Classify without echoing upstream tracebacks, prompts or credentials.
func aceFailure(status string) error {
	s := strings.ToLower(status)
	has := func(part string) bool { return strings.Contains(s, part) }
	switch {
	case has("model not fully initialized") || has("missing components") || has("error initializing model") || has("checkpoint not found"):
		return errors.New("ACE-Step 云端模型未完整加载或缺少权重，请等待服务恢复后再试")
	case has("quota") || has("额度"):
		if m := aceQuotaPattern.FindStringSubmatch(s); m != nil {
			return fmt.Errorf("ACE-Step 云端额度不足（需 %s 秒，剩余 %s 秒），请检查 Hugging Face Token 或等待额度恢复", m[1], m[2])
		}
		return errors.New("ACE-Step 云端额度不足，请检查 Hugging Face Token 和剩余额度，或等待额度恢复")
	case has("out of memory") || has("显存不足"):
		return errors.New("ACE-Step 云端显存不足，请缩短生成时长后重试")
	case has("queue_full") || has("busy") || has("no gpu") || has("unavailable") || has("queue is full"):
		return errors.New("ACE-Step 云端繁忙或无可用 GPU，请稍后重试")
	case has("invalid") || has("required") || has("validation"):
		return errors.New("ACE-Step 云端参数校验失败，请检查提示词、时长及模型设置")
	case has("failed") || has("error") || has("❌") || has("失败") || has("错误"):
		return errors.New("ACE-Step 云端报告生成失败，未取得可用结果")
	}
	return nil
}

func readAceStepQueueResult(r io.Reader) (string, error) { return readAceStepEvents(r, "") }

func readAceStepEvents(r io.Reader, eventID string) (string, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 8<<20)
	var staged string
	var warning error
	for scanner.Scan() {
		payload, ok := strings.CutPrefix(strings.TrimSpace(scanner.Text()), "data:")
		if !ok {
			continue
		}
		var evt struct {
			Msg     string `json:"msg"`
			ID      string `json:"event_id"`
			Success bool   `json:"success"`
			Message string `json:"message"`
			Output  struct {
				Error string `json:"error"`
				Data  []any  `json:"data"`
			} `json:"output"`
		}
		if json.Unmarshal([]byte(payload), &evt) != nil || (eventID != "" && evt.ID != "" && evt.ID != eventID) {
			continue
		}
		switch evt.Msg {
		case "log":
			if e := aceFailure(evt.Message); e != nil {
				warning = e
			}
			continue
		case "unexpected_error", "queue_full":
			if e := aceFailure(evt.Message + " " + evt.Output.Error + " " + evt.Msg); e != nil {
				return "", e
			}
			return "", errors.New("ACE-Step 云端队列异常")
		case "process_completed", "process_generating", "process_streaming":
		default:
			continue
		}
		data := evt.Output.Data
		var ref string
		for i := 0; i < len(data) && i <= 8; i++ {
			if ref = aceAudioRef(data[i], 0); ref != "" {
				break
			}
		}
		if evt.Msg != "process_completed" {
			if ref != "" {
				staged = ref
			}
			continue
		}
		status := ""
		if len(data) > 10 {
			status, _ = data[10].(string)
			if update, ok := data[10].(map[string]any); ok {
				status, _ = update["value"].(string)
			}
		}
		if e := aceFailure(evt.Output.Error + " " + status); e != nil {
			return "", e
		}
		if !evt.Success || evt.Output.Error != "" {
			if warning != nil {
				return "", warning
			}
			return "", errors.New("ACE-Step 云端生成失败，队列未提供可识别的错误原因")
		}
		if ref != "" {
			return ref, nil
		}
		if warning != nil {
			return "", warning
		}
		if staged != "" {
			return staged, nil
		}
		return "", fmt.Errorf("ACE-Step 队列已完成，但音频和文件列表均为空（返回 %d 项），请检查云端生成状态", len(data))
	}
	if scanner.Err() != nil {
		return "", errors.New("ACE-Step 结果流读取中断")
	}
	return "", errors.New("ACE-Step 未返回完成事件")
}

func (a *AceStepClient) downloadAudio(ctx context.Context, rawRef, token string) ([]byte, error) {
	var targetPath string
	if strings.HasPrefix(rawRef, "http://") || strings.HasPrefix(rawRef, "https://") {
		u, err := url.Parse(rawRef)
		originU, _ := url.Parse(a.baseOrigin())
		if err != nil || originU == nil || u.Scheme != originU.Scheme || !strings.EqualFold(u.Host, originU.Host) || !strings.HasPrefix(u.Path, "/gradio_api/file=") {
			return nil, errors.New("ACE-Step 返回了非法音频地址")
		}
		targetPath = u.RequestURI()
	} else if strings.HasPrefix(rawRef, "/gradio_api/file=") {
		targetPath = rawRef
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
	wav := string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE"
	mp3 := string(data[:3]) == "ID3" || (data[0] == 0xff && data[1]&0xe0 == 0xe0)
	if !wav && !mp3 {
		return nil, errors.New("ACE-Step 下载结果不是有效的 MP3 或 WAV 文件")
	}
	return data, nil
}
