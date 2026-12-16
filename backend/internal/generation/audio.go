package generation

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"infinite-canvas/backend/internal/assets"
	"infinite-canvas/backend/internal/beeftv"
	"infinite-canvas/backend/internal/channelurl"
	"net/http"
	"strings"
)

// One local inference slot shared by all canvases, not just a single proposal.
var indexTTSInference = make(chan struct{}, 1)

func isVoxConfig(c Config) bool {
	return strings.TrimRight(c.BaseURL, "/") == "https://openbmb-voxcpm-demo.hf.space/gradio_api" && (c.Model == "voxcpm2-quick" || c.Model == "voxcpm2-precise")
}

func isAceStepConfig(c Config) bool {
	return strings.TrimRight(c.BaseURL, "/") == "https://ace-music-ace-step-v1-5.hf.space/gradio_api" && (c.Model == "acestep-v15-turbo" || c.Model == "acestep-v15-thinking")
}

func isOpenAIPresetVoice(voice string) bool {
	switch strings.ToLower(strings.TrimSpace(voice)) {
	case "", "alloy", "ash", "ballad", "coral", "echo", "fable", "nova", "onyx", "sage", "shimmer", "verse", "marin", "cedar":
		return true
	default:
		return false
	}
}

func RunAudioTask(ctx context.Context, input Input) (map[string]interface{}, error) {
	isIndexTTS := strings.EqualFold(strings.TrimSpace(input.Config.InterfaceType), "indextts-local-speech")
	if isIndexTTS {
		if isOpenAIPresetVoice(input.Config.AudioVoice) {
			return nil, RequestPreparationError{Cause: PreparationUserError{
				Category: CategoryInvalidParams,
				Reason:   "参考音色不存在或未选择本地音色",
				Action:   "请在音频设置中选择或导入本地参考音色后重试",
			}}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case indexTTSInference <- struct{}{}:
		}
		defer func() { <-indexTTSInference }()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if input.Mode == "" {
		input.Mode = "audio"
	}
	if resolved, ok := input.Metadata["resolvedCharacterVersions"].([]interface{}); ok && len(resolved) > 0 {
		voice := metadataString(input.Metadata, "resolvedCharacterVoiceKey")
		hasOmniReference := len(input.ReferenceImages) > 0 || len(input.ReferenceAudios) > 0 || strings.TrimSpace(input.Config.AudioInstructions) != ""
		if (voice == "" && !hasOmniReference) || (voice != "" && strings.TrimSpace(input.Config.AudioVoice) != voice) {
			return nil, RequestPreparationError{Cause: PreparationUserError{
				Category: CategoryInvalidParams,
				Reason:   "角色配音缺少已解析的声音绑定",
				Action:   "请先为该角色配置音色或重新选择角色后重试",
			}}
		}
	}
	voxEndpoint := strings.TrimRight(input.Config.BaseURL, "/") == "https://openbmb-voxcpm-demo.hf.space/gradio_api"
	if voxEndpoint || input.Config.Model == "voxcpm2-quick" || input.Config.Model == "voxcpm2-precise" {
		rt, _ := RuntimeFromContext(ctx)
		if rt.Vox == nil || !isVoxConfig(input.Config) {
			return nil, errors.New("VoxCPM2 渠道不可用，请在桌面端重新接入")
		}
		data, err := rt.Vox.CloneVox(ctx, input.Config.AudioVoice, input.Prompt, input.Config.Model == "voxcpm2-precise", input.Config.AudioSpeed)
		if err != nil {
			return nil, err
		}
		return map[string]any{"mode": "audio", "audio": map[string]any{"dataUrl": DataURL("audio/wav", data), "mimeType": "audio/wav", "format": "wav"}}, nil
	}
	aceStepEndpoint := strings.TrimRight(input.Config.BaseURL, "/") == "https://ace-music-ace-step-v1-5.hf.space/gradio_api"
	if aceStepEndpoint || input.Config.Model == "acestep-v15-turbo" || input.Config.Model == "acestep-v15-thinking" {
		rt, _ := RuntimeFromContext(ctx)
		if rt.AceStep == nil || !isAceStepConfig(input.Config) {
			return nil, errors.New("ACE-Step 渠道不可用，请在桌面端重新启用")
		}
		data, mimeType, err := rt.AceStep.GenerateAceStep(ctx, input.Prompt, input.Config.AudioInstructions, input.Config.AudioFormat, input.Config.APIKey, input.Config.Model == "acestep-v15-thinking")
		if err != nil {
			return nil, err
		}
		audioFmt := "mp3"
		if mimeType == "audio/wav" {
			audioFmt = "wav"
		}
		return map[string]any{"mode": "audio", "audio": map[string]any{"dataUrl": DataURL(mimeType, data), "mimeType": mimeType, "format": audioFmt}}, nil
	}
	if client, unified, err := useManagedMediaEnvelope(ctx, input.Config, "audio"); err != nil {
		return nil, err
	} else if unified {
		return runManagedAudioTask(ctx, client, input)
	}
	if managedConnection(input.Config) {
		return runLegacyManagedAudio(ctx, input)
	}
	if input.Config.InterfaceType == "" {
		input.Config.InterfaceType = "openai-audio"
	}
	ctx = EnsureOfficialProtocolAdapter(ctx, input.Config.InterfaceType)
	if _, ok := DeclarativeProtocolAdapterForContext(ctx, input.Config.InterfaceType); !ok {
		return nil, RequestPreparationError{Cause: PreparationUserError{
			Category: CategoryInvalidParams,
			Reason:   fmt.Sprintf("当前音频协议插件未安装或已停用（%s）", input.Config.InterfaceType),
			Action:   "请在设置中启用对应协议插件或切换模型后重试",
		}}
	}
	result, err := RunDeclarativeProtocolTask(ctx, input)
	if err != nil && isIndexTTS && strings.Contains(err.Error(), "参考音色不存在") {
		return nil, RequestPreparationError{Cause: PreparationUserError{
			Category: CategoryInvalidParams,
			Reason:   "参考音色不存在或已被删除",
			Action:   "请在音频设置中导入或重新选择本地参考音色后重试",
		}}
	}
	return result, err
}

// Frozen managed tasks retain their old speech wire; new admissions use media-v1.
func runLegacyManagedAudio(ctx context.Context, input Input) (map[string]interface{}, error) {
	body, format := beeftv.LegacySpeechPayload(beeftv.LegacySpeechOptions{Model: input.Config.Model, Prompt: input.Prompt, Voice: input.Config.AudioVoice, Format: input.Config.AudioFormat, Speed: input.Config.AudioSpeed, Instructions: input.Config.AudioInstructions})
	data, mimeType, err := managedMediaClient(ctx, input.Config).LegacySpeech(ctx, body)
	if err != nil {
		return nil, err
	}
	if strings.Contains(strings.ToLower(mimeType), "text/event-stream") {
		data, mimeType, err = readSpeechAudioEvents(ctx, data)
	}
	if err != nil {
		return nil, err
	}
	mimeType, err = ValidateGeneratedAudio(mimeType, data, format)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"mode": "audio", "audio": map[string]interface{}{"dataUrl": DataURL(mimeType, data), "mimeType": mimeType, "format": format}}, nil
}

func isBeefTVHostFromURL(raw string) bool {
	trimmed := strings.TrimSuffix(strings.TrimRight(raw, "/"), "/v1")
	if _, ok := channelurl.CanonicalBeefTVOrigin(trimmed); ok {
		return true
	}
	origin, err := beeftv.CanonicalOrigin("")
	return err == nil && trimmed == origin
}

func DecodeProviderDataURL(value string) (string, []byte, error) {
	header, encoded, ok := strings.Cut(value, ",")
	if !ok || !strings.HasPrefix(header, "data:") || !strings.HasSuffix(strings.ToLower(header), ";base64") {
		return "", nil, errors.New("data URL 格式无效")
	}
	if int64(len(encoded)) > int64(base64.StdEncoding.EncodedLen(int(assets.MaxInlineMediaBytes))) {
		return "", nil, errors.New("内联媒体数据超过 256 MiB 上限")
	}
	mimeType := strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64")
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", nil, err
	}
	if int64(len(data)) > assets.MaxInlineMediaBytes {
		return "", nil, errors.New("内联媒体数据超过 256 MiB 上限")
	}
	return mimeType, data, nil
}

func ValidateGeneratedAudio(declared string, data []byte, format string) (string, error) {
	if len(data) == 0 {
		return "", errors.New("音频内容为空")
	}
	detected := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0]))
	if strings.Contains(detected, "json") || strings.HasPrefix(detected, "text/") || strings.HasPrefix(detected, "image/") || strings.HasPrefix(detected, "video/") {
		return "", fmt.Errorf("上游返回了非音频内容：%s", detected)
	}
	mimeType := strings.ToLower(strings.TrimSpace(strings.Split(declared, ";")[0]))
	resolved := ""
	if strings.HasPrefix(mimeType, "audio/") {
		resolved = mimeType
	} else if strings.HasPrefix(detected, "audio/") {
		resolved = detected
	} else if fallback := AudioFormatMimeType(format); fallback != "" && (mimeType == "" || mimeType == "application/octet-stream") {
		resolved = fallback
	}
	if resolved == "" {
		return "", fmt.Errorf("上游响应类型不是音频：%s", defaultString(mimeType, detected))
	}
	if !AudioSignatureMatches(resolved, data) {
		return "", fmt.Errorf("音频内容与格式不匹配：%s", resolved)
	}
	return resolved, nil
}

func AudioSignatureMatches(mimeType string, data []byte) bool {
	if strings.Contains(mimeType, "pcm") || mimeType == "audio/l16" {
		return len(data) > 0
	}
	if strings.Contains(mimeType, "mpeg") || strings.Contains(mimeType, "mp3") {
		return bytes.HasPrefix(data, []byte("ID3")) || (len(data) >= 2 && data[0] == 0xff && data[1]&0xe0 == 0xe0)
	}
	if strings.Contains(mimeType, "wav") || strings.Contains(mimeType, "wave") {
		return len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE"))
	}
	if strings.Contains(mimeType, "opus") || strings.Contains(mimeType, "ogg") {
		return bytes.HasPrefix(data, []byte("OggS"))
	}
	if strings.Contains(mimeType, "flac") {
		return bytes.HasPrefix(data, []byte("fLaC"))
	}
	if strings.Contains(mimeType, "aac") {
		return bytes.HasPrefix(data, []byte("ADIF")) || (len(data) >= 2 && data[0] == 0xff && data[1]&0xf0 == 0xf0)
	}
	return false
}

func AudioFormatMimeType(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "wav":
		return "audio/wav"
	case "opus":
		return "audio/opus"
	case "aac":
		return "audio/aac"
	case "flac":
		return "audio/flac"
	case "pcm":
		return "audio/pcm"
	case "mp3":
		return "audio/mpeg"
	default:
		return ""
	}
}
