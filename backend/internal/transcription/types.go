package transcription

import (
	"context"
	"io"
	"os"
	"strings"
	"sync"
)

const BaseURLEnv = "CANVAS_WHISPER_BASE_URL"

const LocalWhisperUnconfiguredMessage = "未配置语音转写服务：请在字幕设置中选择可用的云端转写模型，或参考使用文档配置本地 Whisper 服务"

var (
	localWhisperResolverMu sync.RWMutex
	localWhisperResolver   func() (baseURL string, apiKey string)
)

// SetDefaultLocalWhisperResolver registers an in-process desktop runtime fallback
// (e.g. CineLoom's managed localservices Whisper endpoint) used when BaseURLEnv is unset.
func SetDefaultLocalWhisperResolver(fn func() (baseURL string, apiKey string)) {
	localWhisperResolverMu.Lock()
	localWhisperResolver = fn
	localWhisperResolverMu.Unlock()
}

// ResolveLocalWhisper returns the local Whisper HTTP base URL and optional loopback API key.
func ResolveLocalWhisper() (string, string) {
	if envURL := strings.TrimRight(strings.TrimSpace(os.Getenv(BaseURLEnv)), "/"); envURL != "" {
		return envURL, ""
	}
	localWhisperResolverMu.RLock()
	fn := localWhisperResolver
	localWhisperResolverMu.RUnlock()
	if fn == nil {
		return "", ""
	}
	baseURL, apiKey := fn()
	return strings.TrimRight(strings.TrimSpace(baseURL), "/"), strings.TrimSpace(apiKey)
}

func LocalWhisperConfigured() bool {
	baseURL, _ := ResolveLocalWhisper()
	return baseURL != ""
}

type Segment struct {
	StartMs int64  `json:"startMs"`
	EndMs   int64  `json:"endMs"`
	Text    string `json:"text"`
}

type TranscriptWord struct {
	Word    string `json:"word"`
	StartMs int64  `json:"startMs"`
	EndMs   int64  `json:"endMs"`
}

type Transcript struct {
	Segments                []Segment
	Words                   []TranscriptWord
	WordTimestampsAvailable bool
	Language                string
}

type Result struct {
	Segments                []Segment        `json:"segments"`
	Words                   []TranscriptWord `json:"words,omitempty"`
	WordTimestampsAvailable bool             `json:"wordTimestampsAvailable,omitempty"`
	SRT                     string           `json:"srt"`
	Language                string           `json:"language"`
}

type Media struct {
	MimeType string
}

// MediaOpener opens an authorized transcribable resource. Ownership stays in the adapter.
type MediaOpener interface {
	Open(ctx context.Context, resourceID string) (Media, io.ReadCloser, error)
}

// Progress reports transcribe stages. A nil Progress is ignored.
type Progress func(stage string, percent int) error
