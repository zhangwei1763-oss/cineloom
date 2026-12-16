package localtts

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"infinite-canvas/backend/internal/desktopnet"
	"infinite-canvas/backend/internal/mediatools"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const voxOrigin = "https://openbmb-voxcpm-demo.hf.space"
const api = "/gradio_api"
const VoxBaseURL = voxOrigin + api

func newCloudSpaceHTTPClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = desktopnet.Proxy
	return &http.Client{
		Transport:     tr,
		Timeout:       4 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

var voxSlot = make(chan struct{}, 1)
var voxClient = newCloudSpaceHTTPClient()

type voxAPI struct{ origin string }

func (v voxAPI) request(ctx context.Context, path, kind string, body []byte, limit int64) ([]byte, error) {
	method := "GET"
	if body != nil {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(ctx, method, v.origin+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	res, err := voxClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("VoxCPM2 网络异常或等待超时")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("VoxCPM2 HTTP %d，请稍后重试", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("VoxCPM2 响应中断或超限")
	}
	return b, nil
}
func CheckVox(ctx context.Context) error { return (voxAPI{voxOrigin}).check(ctx) }
func (v voxAPI) check(ctx context.Context) error {
	checkCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	b, e := v.request(checkCtx, api+"/info", "", nil, 2<<20)
	if e != nil {
		if ctx.Err() == nil && errors.Is(e, context.DeadlineExceeded) {
			return errors.New("VoxCPM2 服务连接超时，请检查网络代理或稍后重试")
		}
		return e
	}
	var info struct {
		Endpoints map[string]struct {
			Parameters []struct {
				Name string `json:"parameter_name"`
			}
		} `json:"named_endpoints"`
	}
	if json.Unmarshal(b, &info) == nil {
		params := info.Endpoints["/generate"].Parameters
		var names []string
		for _, p := range params {
			names = append(names, p.Name)
		}
		if strings.Join(names, ",") == "text_input,control_instruction,reference_wav_path_input,use_prompt_text,prompt_text_input,cfg_value_input,do_normalize,denoise" {
			return nil
		}
	}
	return errors.New("VoxCPM2 接口参数已变化，已停止上传")
}
func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (s *Store) voxRef(id string) ([]byte, error) {
	if !safeIDPattern.MatchString(id) {
		return nil, ErrVoiceNotFound
	}
	p := filepath.Join(s.dir, id+".wav")
	stat, err := os.Lstat(p)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > MaxUploadBytes {
		return nil, ErrVoiceNotFound
	}
	b, e := os.ReadFile(p)
	if e != nil {
		return nil, e
	}
	_, pcm, rate, err := parsePCM(b)
	if err != nil || len(pcm) < 6*rate || len(pcm) > 20*rate {
		return nil, errors.New("云端音色需要 3–10 秒单声道 PCM16 WAV，请先裁剪再导入")
	}
	return b, nil
}
func (s *Store) SetVox(id, prompt string, allowed bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	vs, e := s.loadAndReconcileLocked()
	if e != nil {
		return e
	}
	prompt = strings.TrimSpace(prompt)
	if utf8.RuneCountInString(prompt) > 500 {
		return errors.New("参考原文过长")
	}
	for i, v := range vs {
		if v.ID == id {
			vs[i].CloudDigest = ""
			vs[i].CloudRevoked = !allowed
			vs[i].PromptText = prompt
			if allowed {
				b, e := s.voxRef(id)
				if e != nil {
					return e
				}
				vs[i].CloudDigest = digest(b)
			}
			return s.saveMetadataLocked(vs)
		}
	}
	return ErrVoiceNotFound
}
func (s *Store) approved(id string, precise bool) ([]byte, string, error) {
	if s.voxEnabled == nil || !s.voxEnabled() {
		return nil, "", errors.New("请先在本地服务与音色中启用 VoxCPM2")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	vs, e := s.loadAndReconcileLocked()
	if e != nil {
		return nil, "", e
	}
	for _, v := range vs {
		if v.ID == id && v.CloudDigest != "" {
			b, e := s.voxRef(id)
			if e != nil {
				return nil, "", e
			}
			if digest(b) != v.CloudDigest {
				break
			}
			if !precise {
				return b, "", nil
			}
			if strings.TrimSpace(v.PromptText) == "" {
				return nil, "", errors.New("精准模式需要在音色库填写并核对参考原文")
			}
			return b, v.PromptText, nil
		}
	}
	return nil, "", errors.New("音色未授权或文件已变更，请在音色库确认云端授权")
}
func splitVox(text string) []string {
	var out []string
	rs := []rune(strings.TrimSpace(text))
	for len(rs) > 0 {
		n := min(160, len(rs))
		if n < len(rs) {
			for i := n - 1; i >= 60; i-- {
				if strings.ContainsRune("，。！？；,.!?; \n", rs[i]) {
					n = i + 1
					break
				}
			}
		}
		if part := strings.TrimSpace(string(rs[:n])); part != "" {
			out = append(out, part)
		}
		rs = rs[n:]
	}
	return out
}
func (s *Store) CloneVox(ctx context.Context, id, text string, precise bool, speed string) ([]byte, error) {
	return s.clone(ctx, voxAPI{voxOrigin}, id, text, precise, speed)
}
func (s *Store) clone(ctx context.Context, v voxAPI, id, text string, precise bool, speed string) ([]byte, error) {
	select {
	case voxSlot <- struct{}{}:
		defer func() { <-voxSlot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if speed == "" {
		speed = "1"
	}
	factor, e := strconv.ParseFloat(speed, 64)
	if e != nil || !(factor >= 0.75 && factor <= 1.5) {
		return nil, errors.New("语速范围 0.75–1.5")
	}
	if len(text) > 30000 || strings.TrimSpace(text) == "" {
		return nil, errors.New("配音文案为空或过长")
	}
	ref, prompt, e := s.approved(id, precise)
	if e != nil {
		return nil, e
	}
	cache := filepath.Join(s.dir, ".vox-cache")
	if e = os.MkdirAll(cache, 0700); e != nil {
		return nil, e
	}
	var format, all []byte
	remote := ""
	checked := false
	// Expire old checkpoints and generated audio without touching reference files.
	entries, _ := os.ReadDir(cache)
	for _, entry := range entries {
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) > 7*24*time.Hour {
			_ = os.Remove(filepath.Join(cache, entry.Name()))
		}
	}
	parts := splitVox(text)
	for i, part := range parts {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		key := filepath.Join(cache, digest([]byte("vox2-v1:"+digest(ref)+":"+digest([]byte(prompt))+":"+part)))
		b, err := os.ReadFile(key + ".wav")
		if err != nil {
			if !checked {
				if e = v.check(ctx); e != nil {
					return nil, e
				}
				checked = true
			}
			authorize := func() error {
				r, p, e := s.approved(id, precise)
				if e != nil {
					return e
				}
				if !bytes.Equal(r, ref) || p != prompt {
					return errors.New("音色配置发生变化，请重新开始")
				}
				return nil
			}
			b, err = v.segment(ctx, key, &remote, ref, part, prompt, authorize)
			if err != nil {
				return nil, fmt.Errorf("云配音第 %d/%d 段：%w", i+1, len(parts), err)
			}
		}
		f, pcm, _, err := parsePCM(b)
		if err != nil {
			os.Remove(key + ".wav")
			return nil, err
		}
		if format != nil && !bytes.Equal(format, f) {
			return nil, errors.New("分段音频格式不一致")
		}
		if len(all)+len(pcm) > 30<<20 {
			return nil, errors.New("配音结果超限，请拆分节点")
		}
		format = f
		all = append(all, pcm...)
	}
	wav := wrapPCM(format, all)
	if factor == 1 {
		return wav, nil
	}
	bin, err := mediatools.ResolveFFmpeg()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin, "-v", "error", "-i", "pipe:0", "-af", "atempo="+strconv.FormatFloat(factor, 'f', -1, 64), "-f", "s16le", "pipe:1")
	mediatools.HideConsole(cmd)
	cmd.Stdin = bytes.NewReader(wav)
	pcm, err := cmd.Output()
	if err != nil || len(pcm) == 0 {
		return nil, errors.New("FFmpeg 调速失败")
	}
	return wrapPCM(format, pcm), nil
}
func wrapPCM(f, b []byte) []byte {
	h := make([]byte, 44)
	copy(h, "RIFF")
	copy(h[8:], "WAVEfmt ")
	copy(h[20:], f)
	copy(h[36:], "data")
	for i, n := range map[int]int{4: 36 + len(b), 16: 16, 40: len(b)} {
		binary.LittleEndian.PutUint32(h[i:], uint32(n))
	}
	return append(h, b...)
}
func parsePCM(b []byte) ([]byte, []byte, int, error) {
	bad := errors.New("音频不是有效的单声道 PCM16 WAV")
	if len(b) < 44 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, nil, 0, bad
	}
	var f, data []byte
	for p := 12; p+8 <= len(b); {
		n := int(binary.LittleEndian.Uint32(b[p+4:]))
		if n < 0 || n > len(b)-p-8 {
			return nil, nil, 0, bad
		}
		chunk := b[p+8 : p+8+n]
		switch string(b[p : p+4]) {
		case "fmt ":
			f = chunk
		case "data":
			data = chunk
		}
		p += 8 + n + n%2
	}
	le := binary.LittleEndian
	if len(f) < 16 || le.Uint16(f) != 1 || le.Uint16(f[2:]) != 1 || le.Uint16(f[14:]) != 16 || len(data) == 0 || len(data)%2 != 0 {
		return nil, nil, 0, bad
	}
	rate := int(le.Uint32(f[4:]))
	if rate < 8000 || rate > 96000 || le.Uint16(f[12:]) != 2 || int(le.Uint32(f[8:])) != rate*2 {
		return nil, nil, 0, bad
	}
	return f[:16], data, rate, nil
}

func normalizeVoxAudio(ctx context.Context, raw []byte) ([]byte, error) {
	if _, _, _, err := parsePCM(raw); err == nil {
		return raw, nil
	}
	if len(raw) < 12 {
		return nil, errors.New("云端返回的音频为空或已损坏")
	}
	bin, err := mediatools.ResolveFFmpeg()
	if err != nil {
		return nil, errors.New("音频不是单声道 PCM16 WAV，且未找到本机 FFmpeg 进行规范化")
	}
	cmd := exec.CommandContext(ctx, bin, "-v", "error", "-i", "pipe:0", "-ac", "1", "-ar", "24000", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
	mediatools.HideConsole(cmd)
	cmd.Stdin = bytes.NewReader(raw)
	pcm, err := cmd.Output()
	if err != nil || len(pcm) == 0 || len(pcm)%2 != 0 {
		return nil, errors.New("云端返回的音频格式无法解码为有效 WAV")
	}
	fmtChunk := make([]byte, 16)
	le := binary.LittleEndian
	le.PutUint16(fmtChunk[0:], 1)
	le.PutUint16(fmtChunk[2:], 1)
	le.PutUint32(fmtChunk[4:], 24000)
	le.PutUint32(fmtChunk[8:], 24000*2)
	le.PutUint16(fmtChunk[12:], 2)
	le.PutUint16(fmtChunk[14:], 16)
	return wrapPCM(fmtChunk, pcm), nil
}

func saveVox(path string, b []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".pending-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), path)
}

var eventPattern = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")

func (v voxAPI) segment(ctx context.Context, key string, remote *string, ref []byte, text, prompt string, authorize func() error) ([]byte, error) {
	// Persist both checkpoints: a failed download never starts another generation.
	for attempt := 0; attempt < 2; attempt++ {
		path, err := os.ReadFile(key + ".download")
		if os.IsNotExist(err) {
			event, e := os.ReadFile(key + ".event")
			if os.IsNotExist(e) {
				if e = authorize(); e != nil {
					return nil, e
				}
				if *remote == "" {
					var buf bytes.Buffer
					w := multipart.NewWriter(&buf)
					p, e := w.CreateFormFile("files", "reference.wav")
					if e != nil {
						return nil, e
					}
					p.Write(ref)
					w.Close()
					b, e := v.request(ctx, api+"/upload", w.FormDataContentType(), buf.Bytes(), 65536)
					if e != nil {
						return nil, e
					}
					var files []string
					if json.Unmarshal(b, &files) != nil || len(files) != 1 || files[0] == "" {
						return nil, errors.New("参考音频上传失败")
					}
					*remote = files[0]
				}
				if e = authorize(); e != nil {
					return nil, e
				}
				file := map[string]any{"path": *remote, "meta": map[string]string{"_type": "gradio.FileData"}}
				payload, _ := json.Marshal(map[string]any{"data": []any{text, "", file, prompt != "", prompt, 2.0, false, true}})
				b, e := v.request(ctx, api+"/call/generate", "application/json", payload, 65536)
				if e != nil {
					return nil, e
				}
				var job struct {
					ID string `json:"event_id"`
				}
				if json.Unmarshal(b, &job) != nil || !eventPattern.MatchString(job.ID) {
					return nil, errors.New("未收到有效任务编号")
				}
				event = []byte(job.ID)
				if e = saveVox(key+".event", event); e != nil {
					return nil, e
				}
			} else if e != nil {
				return nil, e
			}
			if !eventPattern.Match(event) {
				return nil, errors.New("云端任务编号损坏")
			}
			b, e := v.request(ctx, api+"/call/generate/"+string(event), "", nil, 2<<20)
			if e != nil {
				return nil, e
			}
			var result []struct{ URL, Path string }
			kind := ""
			scanner := bufio.NewScanner(bytes.NewReader(b))
			scanner.Buffer(nil, 2<<20)
			for scanner.Scan() {
				line := scanner.Text()
				if strings.HasPrefix(line, "event:") {
					kind = strings.TrimSpace(line[6:])
					if kind == "error" {
						break
					}
				}
				if kind == "complete" && strings.HasPrefix(line, "data:") {
					_ = json.Unmarshal([]byte(line[5:]), &result)
					break
				}
			}
			if kind == "error" {
				os.Remove(key + ".event")
				*remote = ""
				continue
			}
			if len(result) == 0 {
				return nil, errors.New("未收到完整音频结果，已保留任务编号")
			}
			path = []byte(result[0].URL)
			if len(path) == 0 && result[0].Path != "" {
				path = []byte(api + "/file=" + result[0].Path)
			}
		} else if err != nil {
			return nil, err
		}
		u, e := url.Parse(string(path))
		if e != nil || u.User != nil || u.Host != "" && u.Scheme+"://"+u.Host != v.origin || !strings.HasPrefix(u.Path, api+"/file=") || strings.Contains(u.Path, "..") {
			return nil, errors.New("云端音频地址无效")
		}
		if err != nil {
			if e = saveVox(key+".download", path); e != nil {
				return nil, e
			}
		}
		audio, e := v.request(ctx, u.RequestURI(), "", nil, 16<<20)
		if e != nil {
			return nil, e
		}
		audio, e = normalizeVoxAudio(ctx, audio)
		if e != nil {
			return nil, e
		}
		if e = saveVox(key+".wav", audio); e != nil {
			return nil, e
		}
		os.Remove(key + ".download")
		os.Remove(key + ".event")
		return audio, nil
	}
	return nil, errors.New("云端明确返回失败，已重试一次，请检查服务额度或稍后再试")
}
