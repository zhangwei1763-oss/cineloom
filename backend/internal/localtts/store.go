// Package localtts manages workspace-local reference voices for local IndexTTS2 synthesis.
package localtts

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/mediatools"
)

const (
	VoicesSubdir      = "indextts-voices"
	metadataFileName  = "voices.json"
	MaxUploadBytes    = 30 << 20 // 30 MiB
	MinDurationMs     = 1000
	MaxDurationSec    = 15
	MaxNameRunes      = 40
	transcodeTimeout  = 30 * time.Second
	maxConcurrentJobs = 2
)

var (
	safeIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,39}$`)
	// ErrVoiceNotFound is returned when a requested local voice does not exist.
	ErrVoiceNotFound = errors.New("本地参考音色不存在或已被删除")
)

type Voice struct {
	PromptText     string `json:"promptText,omitempty"`
	CloudDigest    string `json:"cloudDigest,omitempty"`
	CloudRevoked   bool   `json:"cloudRevoked,omitempty"`
	QualityWarning string `json:"qualityWarning,omitempty"`
	ID             string `json:"id"`
	Name           string `json:"name"`
	FileName       string `json:"fileName,omitempty"`
	DurationMs     int64  `json:"durationMs"`
	SizeBytes      int64  `json:"sizeBytes"`
	CreatedAt      string `json:"createdAt"`
	PreviewURL     string `json:"previewUrl"`
}

type metadataDocument struct {
	Version int     `json:"version"`
	Voices  []Voice `json:"voices"`
}

// TranscodeFunc converts an input audio file into a standardized 24kHz mono PCM16 WAV (<= 15s).
type TranscodeFunc func(ctx context.Context, srcPath, dstPath string) (durationMs int64, err error)

type Options struct {
	VoxEnabled      func() bool
	DataDir         string
	LegacyVoicesDir string
	Transcode       TranscodeFunc
}

type Store struct {
	voxEnabled      func() bool
	mu              sync.Mutex
	dir             string
	legacyVoicesDir string
	transcode       TranscodeFunc
	transcodeSem    chan struct{}
}

func DefaultLegacyVoicesDir() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "BeefTV-IndexTTS", "voices")
}

func New(opts Options) (*Store, error) {
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		return nil, errors.New("localtts: dataDir is required")
	}
	dir := filepath.Join(dataDir, VoicesSubdir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("初始化本地音色目录失败: %w", err)
	}
	transcode := opts.Transcode
	if transcode == nil {
		transcode = transcodeWithFFmpeg
	}
	s := &Store{
		voxEnabled:      opts.VoxEnabled,
		dir:             dir,
		legacyVoicesDir: strings.TrimSpace(opts.LegacyVoicesDir),
		transcode:       transcode,
		transcodeSem:    make(chan struct{}, maxConcurrentJobs),
	}
	_ = s.migrateLegacyLocked()
	return s, nil
}

// VoicesDir returns the canonical workspace directory holding standardized reference WAV files.
func (s *Store) VoicesDir() string {
	if s == nil {
		return ""
	}
	return s.dir
}

// List returns all valid local voices sorted by creation time (newest first, stable by ID).
func (s *Store) List() ([]Voice, error) {
	if s == nil {
		return []Voice{}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	voices, err := s.loadAndReconcileLocked()
	if err != nil {
		return nil, err
	}
	out := make([]Voice, len(voices))
	copy(out, voices)
	return out, nil
}

// Import validates, transcodes to standardized 24kHz mono PCM16 WAV (<= 15s), and stores a new reference voice.
func (s *Store) Import(ctx context.Context, name string, src io.Reader, originalFileName string) (Voice, error) {
	if s == nil {
		return Voice{}, kernel.BadAuthRequest("本地音色库尚未初始化")
	}
	cleanName, err := normalizeDisplayName(name)
	if err != nil {
		return Voice{}, kernel.BadAuthRequest(err.Error())
	}
	if src == nil {
		return Voice{}, kernel.BadAuthRequest("请上传参考音频文件")
	}

	// Acquire bounded concurrency slot before spawning ffmpeg.
	select {
	case s.transcodeSem <- struct{}{}:
		defer func() { <-s.transcodeSem }()
	case <-ctx.Done():
		return Voice{}, ctx.Err()
	}

	// Preliminary duplicate check before transcoding.
	s.mu.Lock()
	existing, loadErr := s.loadAndReconcileLocked()
	if loadErr != nil {
		s.mu.Unlock()
		return Voice{}, loadErr
	}
	if hasDuplicateName(existing, cleanName, "") {
		s.mu.Unlock()
		return Voice{}, kernel.BadAuthRequest("已存在同名音色，请更换音色名称")
	}
	s.mu.Unlock()

	tmpDir, err := os.MkdirTemp(s.dir, ".import-*")
	if err != nil {
		return Voice{}, fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	ext := sanitizeAudioExt(originalFileName)
	srcPath := filepath.Join(tmpDir, "source"+ext)
	if err := writeLimitedFile(srcPath, src, MaxUploadBytes); err != nil {
		return Voice{}, err
	}

	outPath := filepath.Join(tmpDir, "normalized.wav")
	jobCtx, cancel := context.WithTimeout(ctx, transcodeTimeout)
	defer cancel()
	durationMs, err := s.transcode(jobCtx, srcPath, outPath)
	if err != nil {
		return Voice{}, kernel.BadAuthRequest(err.Error())
	}
	if durationMs < MinDurationMs {
		return Voice{}, kernel.BadAuthRequest("参考音频有效时长不足 1 秒，请上传 5–15 秒清晰独白")
	}
	info, err := os.Lstat(outPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return Voice{}, kernel.BadAuthRequest("参考音频转码结果无效，请检查音频文件后重试")
	}
	if err := os.Chmod(outPath, 0o600); err != nil {
		return Voice{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	voices, err := s.loadAndReconcileLocked()
	if err != nil {
		return Voice{}, err
	}
	if hasDuplicateName(voices, cleanName, "") {
		return Voice{}, kernel.BadAuthRequest("已存在同名音色，请更换音色名称")
	}

	id, err := generateVoiceID(voices)
	if err != nil {
		return Voice{}, err
	}
	fileName := id + ".wav"
	finalPath := filepath.Join(s.dir, fileName)
	if _, statErr := os.Lstat(finalPath); statErr == nil {
		return Voice{}, errors.New("目标音色文件已存在，请重试")
	}
	if err := os.Rename(outPath, finalPath); err != nil {
		return Voice{}, fmt.Errorf("保存音色文件失败: %w", err)
	}

	var cloudDigest string
	if durationMs >= 3000 && durationMs <= 10000 {
		if raw, readErr := os.ReadFile(finalPath); readErr == nil && len(raw) > 0 {
			cloudDigest = digest(raw)
		}
	}
	created := Voice{
		ID:             id,
		Name:           cleanName,
		FileName:       fileName,
		DurationMs:     durationMs,
		SizeBytes:      info.Size(),
		CreatedAt:      time.Now().UTC().Format(time.RFC3339),
		PreviewURL:     previewPathFor(id),
		CloudDigest:    cloudDigest,
		QualityWarning: inspectWAVQualityWarning(finalPath),
	}
	voices = append([]Voice{created}, voices...)
	if err := s.saveMetadataLocked(voices); err != nil {
		_ = os.Remove(finalPath)
		return Voice{}, err
	}
	return created, nil
}

// Rename changes the human-readable display name while keeping the stable voice ID and WAV path unchanged.
func (s *Store) Rename(id, newName string) (Voice, error) {
	if s == nil {
		return Voice{}, kernel.BadAuthRequest("本地音色库尚未初始化")
	}
	id = strings.TrimSpace(id)
	if !safeIDPattern.MatchString(id) {
		return Voice{}, kernel.BadAuthRequest("音色标识无效")
	}
	cleanName, err := normalizeDisplayName(newName)
	if err != nil {
		return Voice{}, kernel.BadAuthRequest(err.Error())
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	voices, err := s.loadAndReconcileLocked()
	if err != nil {
		return Voice{}, err
	}
	if hasDuplicateName(voices, cleanName, id) {
		return Voice{}, kernel.BadAuthRequest("已存在同名音色，请更换音色名称")
	}
	idx := -1
	for i := range voices {
		if voices[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Voice{}, ErrVoiceNotFound
	}
	voices[idx].Name = cleanName
	if err := s.saveMetadataLocked(voices); err != nil {
		return Voice{}, err
	}
	return voices[idx], nil
}

// Delete removes a voice from metadata and unlinks its reference WAV file.
func (s *Store) Delete(id string) error {
	if s == nil {
		return kernel.BadAuthRequest("本地音色库尚未初始化")
	}
	id = strings.TrimSpace(id)
	if !safeIDPattern.MatchString(id) {
		return kernel.BadAuthRequest("音色标识无效")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	voices, err := s.loadAndReconcileLocked()
	if err != nil {
		return err
	}
	next := make([]Voice, 0, len(voices))
	found := false
	for _, v := range voices {
		if v.ID == id {
			found = true
			continue
		}
		next = append(next, v)
	}
	if !found {
		return ErrVoiceNotFound
	}
	if err := s.saveMetadataLocked(next); err != nil {
		return err
	}
	wavPath := filepath.Join(s.dir, id+".wav")
	if err := os.Remove(wavPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("删除参考音频文件失败: %w", err)
	}
	return nil
}

// OpenAudio validates the ID and opens the underlying regular WAV file for preview streaming.
func (s *Store) OpenAudio(id string) (*os.File, os.FileInfo, error) {
	if s == nil {
		return nil, nil, ErrVoiceNotFound
	}
	id = strings.TrimSpace(id)
	if !safeIDPattern.MatchString(id) {
		return nil, nil, ErrVoiceNotFound
	}
	fullPath := filepath.Join(s.dir, id+".wav")
	rel, err := filepath.Rel(s.dir, fullPath)
	if err != nil || rel != id+".wav" {
		return nil, nil, ErrVoiceNotFound
	}
	info, err := os.Lstat(fullPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, ErrVoiceNotFound
		}
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, ErrVoiceNotFound
	}
	file, err := os.Open(fullPath)
	if err != nil {
		return nil, nil, err
	}
	return file, info, nil
}

func (s *Store) migrateLegacyLocked() error {
	if s.legacyVoicesDir == "" || filepath.Clean(s.legacyVoicesDir) == filepath.Clean(s.dir) {
		return nil
	}
	entries, err := os.ReadDir(s.legacyVoicesDir)
	if err != nil {
		return nil
	}
	voices, err := s.loadAndReconcileLocked()
	if err != nil {
		return err
	}
	existingByID := make(map[string]bool, len(voices))
	for _, v := range voices {
		existingByID[strings.ToLower(v.ID)] = true
	}
	changed := false
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".wav") {
			continue
		}
		srcPath := filepath.Join(s.legacyVoicesDir, entry.Name())
		info, err := os.Lstat(srcPath)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			continue
		}
		stem := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		id := stem
		if !safeIDPattern.MatchString(id) {
			genID, genErr := generateVoiceID(voices)
			if genErr != nil {
				continue
			}
			id = genID
		}
		if existingByID[strings.ToLower(id)] {
			continue
		}
		dstPath := filepath.Join(s.dir, id+".wav")
		if _, statErr := os.Lstat(dstPath); statErr == nil {
			continue
		}
		if err := copyRegularFile(srcPath, dstPath); err != nil {
			continue
		}
		durMs := probeWAVDurationMs(dstPath)
		displayName := strings.TrimSpace(stem)
		if displayName == "" {
			displayName = id
		}
		voices = append(voices, Voice{
			ID:         id,
			Name:       displayName,
			FileName:   id + ".wav",
			DurationMs: durMs,
			SizeBytes:  info.Size(),
			CreatedAt:  info.ModTime().UTC().Format(time.RFC3339),
			PreviewURL: previewPathFor(id),
		})
		existingByID[strings.ToLower(id)] = true
		changed = true
	}
	if changed {
		return s.saveMetadataLocked(voices)
	}
	return nil
}

func (s *Store) loadAndReconcileLocked() ([]Voice, error) {
	metaPath := filepath.Join(s.dir, metadataFileName)
	var doc metadataDocument
	if raw, err := os.ReadFile(metaPath); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &doc)
	}

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("读取本地音色目录失败: %w", err)
	}
	diskFiles := make(map[string]os.FileInfo)
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".wav") {
			continue
		}
		stem := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		if !safeIDPattern.MatchString(stem) {
			continue
		}
		info, statErr := os.Lstat(filepath.Join(s.dir, entry.Name()))
		if statErr != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			continue
		}
		diskFiles[stem] = info
	}

	seen := make(map[string]bool)
	result := make([]Voice, 0, len(diskFiles))
	dirty := false
	for _, item := range doc.Voices {
		info, exists := diskFiles[item.ID]
		if !exists {
			dirty = true
			continue
		}
		seen[item.ID] = true
		item.FileName = item.ID + ".wav"
		item.SizeBytes = info.Size()
		item.PreviewURL = previewPathFor(item.ID)
		if strings.TrimSpace(item.Name) == "" {
			item.Name = item.ID
			dirty = true
		}
		if item.DurationMs <= 0 {
			item.DurationMs = probeWAVDurationMs(filepath.Join(s.dir, item.FileName))
			dirty = true
		}
		if item.CreatedAt == "" {
			item.CreatedAt = info.ModTime().UTC().Format(time.RFC3339)
			dirty = true
		}
		if !item.CloudRevoked && item.CloudDigest == "" {
			if refBytes, refErr := s.voxRef(item.ID); refErr == nil {
				item.CloudDigest = digest(refBytes)
				dirty = true
			}
		}
		if item.QualityWarning == "" {
			if warn := inspectWAVQualityWarning(filepath.Join(s.dir, item.FileName)); warn != "" {
				item.QualityWarning = warn
			}
		}
		result = append(result, item)
	}

	for id, info := range diskFiles {
		if seen[id] {
			continue
		}
		v := Voice{
			ID:             id,
			Name:           id,
			FileName:       id + ".wav",
			DurationMs:     probeWAVDurationMs(filepath.Join(s.dir, id+".wav")),
			SizeBytes:      info.Size(),
			CreatedAt:      info.ModTime().UTC().Format(time.RFC3339),
			PreviewURL:     previewPathFor(id),
			QualityWarning: inspectWAVQualityWarning(filepath.Join(s.dir, id+".wav")),
		}
		if refBytes, refErr := s.voxRef(id); refErr == nil {
			v.CloudDigest = digest(refBytes)
		}
		result = append(result, v)
		dirty = true
	}

	sort.SliceStable(result, func(i, j int) bool {
		if result[i].CreatedAt != result[j].CreatedAt {
			return result[i].CreatedAt > result[j].CreatedAt
		}
		return result[i].ID < result[j].ID
	})
	if dirty {
		_ = s.saveMetadataLocked(result)
	}
	return result, nil
}

func (s *Store) saveMetadataLocked(voices []Voice) error {
	doc := metadataDocument{Version: 1, Voices: voices}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".voices-meta-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, filepath.Join(s.dir, metadataFileName))
}

func normalizeDisplayName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", errors.New("请填写音色名称")
	}
	if utf8.RuneCountInString(name) > MaxNameRunes {
		return "", fmt.Errorf("音色名称不能超过 %d 个字符", MaxNameRunes)
	}
	if strings.ContainsAny(name, `/\:*?"<>|`+"\r\n\t") {
		return "", errors.New("音色名称不能包含路径分隔符或控制字符")
	}
	return name, nil
}

func hasDuplicateName(voices []Voice, name, excludeID string) bool {
	for _, v := range voices {
		if excludeID != "" && v.ID == excludeID {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(v.Name), name) {
			return true
		}
	}
	return false
}

func generateVoiceID(existing []Voice) (string, error) {
	taken := make(map[string]bool, len(existing))
	for _, v := range existing {
		taken[strings.ToLower(v.ID)] = true
	}
	for attempt := 0; attempt < 8; attempt++ {
		var buf [6]byte
		if _, err := rand.Read(buf[:]); err != nil {
			return "", err
		}
		id := "v_" + hex.EncodeToString(buf[:])
		if !taken[id] {
			return id, nil
		}
	}
	return "", errors.New("无法生成唯一音色标识")
}

func previewPathFor(id string) string {
	return "/local-tts/voices/" + id + "/audio"
}

func sanitizeAudioExt(fileName string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(fileName)))
	switch ext {
	case ".wav", ".mp3", ".m4a", ".aac", ".flac", ".ogg", ".opus", ".webm", ".mp4", ".mov":
		return ext
	default:
		return ".audio"
	}
}

func writeLimitedFile(path string, src io.Reader, maxBytes int64) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(src, maxBytes+1))
	if err != nil {
		return fmt.Errorf("读取上传音频失败: %w", err)
	}
	if n == 0 {
		return kernel.BadAuthRequest("上传的音频文件为空")
	}
	if n > maxBytes {
		return kernel.BadAuthRequest(fmt.Sprintf("参考音频文件过大，不能超过 %d MB", maxBytes>>20))
	}
	return nil
}

func copyRegularFile(srcPath, dstPath string) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dstPath), ".migrate-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, dstPath)
}

func transcodeWithFFmpeg(ctx context.Context, srcPath, dstPath string) (int64, error) {
	ffmpegBin, err := mediatools.ResolveFFmpeg()
	if err != nil {
		return 0, fmt.Errorf("未找到音频转码工具 FFmpeg: %w", err)
	}
	cmd := exec.CommandContext(
		ctx,
		ffmpegBin,
		"-nostdin",
		"-y",
		"-loglevel", "error",
		"-protocol_whitelist", "file",
		"-i", srcPath,
		"-map", "0:a:0",
		"-t", fmt.Sprintf("%d", MaxDurationSec),
		"-af", "highpass=f=70",
		"-ac", "1",
		"-ar", "24000",
		"-c:a", "pcm_s16le",
		"-f", "wav",
		dstPath,
	)
	mediatools.HideConsole(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return 0, fmt.Errorf("参考音频转码失败，请确认文件为有效音频（%s）", msg)
		}
		return 0, errors.New("参考音频转码失败，请确认文件包含有效音频轨")
	}
	meta, probeErr := mediatools.ProbeLocal(ctx, dstPath)
	if probeErr == nil {
		if !meta.HasAudio {
			return 0, errors.New("未检测到有效音频轨道")
		}
		if meta.DurationMs > 0 {
			return meta.DurationMs, nil
		}
	}
	dur := probeWAVDurationMs(dstPath)
	if dur <= 0 {
		return 0, errors.New("无法读取转码后的音频时长")
	}
	return dur, nil
}

// probeWAVDurationMs parses standard RIFF/WAVE fmt + data chunks to determine exact PCM duration without external tools.
func probeWAVDurationMs(path string) int64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	var header [12]byte
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return 0
	}
	if string(header[0:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
		return 0
	}
	var byteRate uint32
	var dataBytes uint32
	for {
		var chunk [8]byte
		if _, err := io.ReadFull(f, chunk[:]); err != nil {
			break
		}
		chunkID := string(chunk[0:4])
		chunkSize := binary.LittleEndian.Uint32(chunk[4:8])
		switch chunkID {
		case "fmt ":
			if chunkSize >= 16 {
				buf := make([]byte, chunkSize)
				if _, err := io.ReadFull(f, buf); err != nil {
					return 0
				}
				byteRate = binary.LittleEndian.Uint32(buf[8:12])
			} else {
				if _, err := f.Seek(int64(chunkSize), io.SeekCurrent); err != nil {
					return 0
				}
			}
		case "data":
			dataBytes = chunkSize
			if byteRate > 0 {
				return int64(dataBytes) * 1000 / int64(byteRate)
			}
			if _, err := f.Seek(int64(chunkSize), io.SeekCurrent); err != nil {
				return 0
			}
		default:
			skip := int64(chunkSize)
			if skip%2 == 1 {
				skip++
			}
			if _, err := f.Seek(skip, io.SeekCurrent); err != nil {
				return 0
			}
		}
	}
	if byteRate > 0 && dataBytes > 0 {
		return int64(dataBytes) * 1000 / int64(byteRate)
	}
	return 0
}

// inspectWAVQualityWarning checks a standardized PCM16 WAV for elevated noise floor
// or very low speech level that would degrade zero-shot voice cloning clarity.
func inspectWAVQualityWarning(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) < 44 || string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		return ""
	}
	var sampleRate uint32
	var channels uint16
	var bitsPerSample uint16
	var pcm []byte
	for offset := 12; offset+8 <= len(raw); {
		chunkID := string(raw[offset : offset+4])
		chunkSize := int(binary.LittleEndian.Uint32(raw[offset+4 : offset+8]))
		offset += 8
		if chunkSize < 0 || offset+chunkSize > len(raw) {
			break
		}
		switch chunkID {
		case "fmt ":
			if chunkSize >= 16 {
				channels = binary.LittleEndian.Uint16(raw[offset+2 : offset+4])
				sampleRate = binary.LittleEndian.Uint32(raw[offset+4 : offset+8])
				bitsPerSample = binary.LittleEndian.Uint16(raw[offset+14 : offset+16])
			}
		case "data":
			pcm = raw[offset : offset+chunkSize]
		}
		offset += chunkSize
		if chunkSize%2 == 1 {
			offset++
		}
	}
	if bitsPerSample != 16 || channels == 0 || sampleRate == 0 || len(pcm) < 2*int(channels) {
		return ""
	}
	totalSamples := len(pcm) / (2 * int(channels))
	frameSamples := max(int(sampleRate)/50, 160) // ~20ms
	if totalSamples < frameSamples*5 {
		return ""
	}
	var sumSq float64
	frameDBs := make([]float64, 0, totalSamples/frameSamples)
	stride := 2 * int(channels)
	for start := 0; start+frameSamples <= totalSamples; start += frameSamples {
		var fSq float64
		for i := 0; i < frameSamples; i++ {
			off := (start + i) * stride
			s := float64(int16(binary.LittleEndian.Uint16(pcm[off:off+2]))) / 32768.0
			fSq += s * s
		}
		sumSq += fSq
		rms := math.Sqrt(fSq/float64(frameSamples) + 1e-12)
		frameDBs = append(frameDBs, 20*math.Log10(rms))
	}
	if len(frameDBs) < 5 {
		return ""
	}
	overallRMS := math.Sqrt(sumSq/float64(len(frameDBs)*frameSamples) + 1e-12)
	overallDB := 20 * math.Log10(overallRMS)
	sort.Float64s(frameDBs)
	p10 := frameDBs[len(frameDBs)/10]
	p90 := frameDBs[(len(frameDBs)*9)/10]
	snr := p90 - p10
	if p90 > -50 && p10 > -50 && snr < 25 {
		return fmt.Sprintf("参考音频底噪偏高（估算信噪比 %.0f dB）或含背景声，克隆后可能发闷发糊，建议更换安静干声", snr)
	}
	if overallDB > -70 && overallDB < -28 {
		return fmt.Sprintf("参考音频整体音量偏低（%.1f dBFS），建议更换更饱满清晰的独白录音", overallDB)
	}
	return ""
}
