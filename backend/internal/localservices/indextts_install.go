package localservices

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"infinite-canvas/backend/internal/kernel"
)

//go:embed indextts_runtime.json
var indexttsRuntimeManifestRaw []byte

//go:embed indextts_weights.json
var indexttsWeightsManifestRaw []byte

type indexttsArtifact struct {
	URL    string `json:"url"`
	Mirror string `json:"mirror,omitempty"`
	Path   string `json:"path,omitempty"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type IndexTTSInstallStatus struct {
	Status         string `json:"status"`
	Phase          string `json:"phase,omitempty"`
	Message        string `json:"message,omitempty"`
	CurrentFile    string `json:"currentFile,omitempty"`
	CompletedFiles int    `json:"completedFiles,omitempty"`
	TotalFiles     int    `json:"totalFiles,omitempty"`
	CompletedBytes int64  `json:"completedBytes,omitempty"`
	TotalBytes     int64  `json:"totalBytes,omitempty"`
	Percent        int    `json:"percent,omitempty"`
	Error          string `json:"error,omitempty"`
}

type indexttsInstallJob struct {
	status IndexTTSInstallStatus
	cancel context.CancelFunc
	done   chan struct{}
}

func isIndexTTSInstallActiveStatus(status string) bool {
	switch status {
	case "preparing", "downloading_runtime", "installing_deps", "downloading_weights", "starting":
		return true
	default:
		return false
	}
}

func (m *Manager) IndexTTSInstallStatus() IndexTTSInstallStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.indexttsInstall == nil {
		return IndexTTSInstallStatus{Status: "idle"}
	}
	return m.indexttsInstall.status
}

func (m *Manager) CancelIndexTTSInstall() IndexTTSInstallStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.indexttsInstall == nil {
		return IndexTTSInstallStatus{Status: "idle"}
	}
	if m.indexttsInstall.cancel != nil {
		m.indexttsInstall.cancel()
		m.indexttsInstall.status.Status = "cancelled"
		m.indexttsInstall.status.Message = "已取消 IndexTTS 2.5 下载与安装"
	}
	return m.indexttsInstall.status
}

func (m *Manager) StartIndexTTSInstall() (IndexTTSInstallStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return IndexTTSInstallStatus{}, kernel.NewAppError(503, "应用正在关闭")
	}
	if strings.TrimSpace(m.dataDir) == "" {
		return IndexTTSInstallStatus{}, kernel.NewAppError(503, "未配置本地数据目录，无法安装 IndexTTS 2.5")
	}
	if m.indexttsInstall != nil && m.indexttsInstall.cancel != nil {
		if m.indexttsInstall.status.Status == "cancelled" {
			return m.indexttsInstall.status, kernel.BadAuthRequest("上一次安装正在停止，请稍后重试")
		}
		return m.indexttsInstall.status, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &indexttsInstallJob{
		status: IndexTTSInstallStatus{
			Status:  "preparing",
			Phase:   "preparing",
			Message: "正在准备 IndexTTS 2.5 安装环境…",
		},
		cancel: cancel,
		done:   make(chan struct{}),
	}
	m.indexttsInstall = job
	go m.runIndexTTSInstall(ctx, job)
	return job.status, nil
}

func (m *Manager) closeIndexTTSInstall(ctx context.Context) {
	m.CancelIndexTTSInstall()
	m.mu.Lock()
	job := m.indexttsInstall
	m.mu.Unlock()
	if job != nil {
		select {
		case <-job.done:
		case <-ctx.Done():
		}
	}
}

func (m *Manager) setIndexTTSInstallStatus(job *indexttsInstallJob, update func(*IndexTTSInstallStatus)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if job.status.Status == "cancelled" {
		return
	}
	update(&job.status)
}

func loadIndexTTSManifests() (map[string]indexttsArtifact, []indexttsArtifact, error) {
	var runtimeMap map[string]indexttsArtifact
	if err := json.Unmarshal(indexttsRuntimeManifestRaw, &runtimeMap); err != nil {
		return nil, nil, fmt.Errorf("解析 IndexTTS 2.5 运行时清单失败: %w", err)
	}
	var weights []indexttsArtifact
	if err := json.Unmarshal(indexttsWeightsManifestRaw, &weights); err != nil {
		return nil, nil, fmt.Errorf("解析 IndexTTS 2.5 权重清单失败: %w", err)
	}
	return runtimeMap, weights, nil
}

func managedIndexTTSPaths(dataDir string) (installRoot, binDir, uvBin, engineDir, venvPython, checkpointsDir string) {
	installRoot = filepath.Join(dataDir, "local-services", "indextts2")
	binDir = filepath.Join(installRoot, "bin")
	if runtime.GOOS == "windows" {
		uvBin = filepath.Join(binDir, "uv.exe")
	} else {
		uvBin = filepath.Join(binDir, "uv")
	}
	engineDir = filepath.Join(installRoot, "engine")
	if runtime.GOOS == "windows" {
		venvPython = filepath.Join(engineDir, ".venv", "Scripts", "python.exe")
	} else {
		venvPython = filepath.Join(engineDir, ".venv", "bin", "python")
	}
	checkpointsDir = filepath.Join(installRoot, "checkpoints")
	return
}

func (m *Manager) runIndexTTSInstall(ctx context.Context, job *indexttsInstallJob) {
	finalStatus := IndexTTSInstallStatus{
		Status:  "failed",
		Phase:   "failed",
		Message: "IndexTTS 2.5 安装未完成",
	}
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if job.status.Status != "cancelled" {
			job.status = finalStatus
		}
		if job.cancel != nil {
			job.cancel()
			job.cancel = nil
		}
		close(job.done)
	}()

	runtimeMap, weights, err := loadIndexTTSManifests()
	if err != nil {
		finalStatus.Error = err.Error()
		finalStatus.Message = err.Error()
		return
	}

	platformKey := runtime.GOOS + "/" + runtime.GOARCH
	uvSpec, ok := runtimeMap[platformKey]
	if !ok {
		msg := fmt.Sprintf("当前系统架构（%s）暂不支持一键下载，请展开路径配置手动指定 IndexTTS 2.5 目录", platformKey)
		finalStatus.Error = msg
		finalStatus.Message = msg
		return
	}
	engineSpec, ok := runtimeMap["engine"]
	if !ok {
		msg := "缺少 IndexTTS 2.5 引擎下载清单"
		finalStatus.Error = msg
		finalStatus.Message = msg
		return
	}

	installRoot, binDir, uvBin, engineDir, venvPython, checkpointsDir := managedIndexTTSPaths(m.dataDir)
	downloadsDir := filepath.Join(installRoot, "downloads")
	for _, dir := range []string{installRoot, binDir, engineDir, checkpointsDir, downloadsDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			finalStatus.Error = err.Error()
			finalStatus.Message = "创建 IndexTTS 2.5 安装目录失败"
			return
		}
	}

	downloadClient := &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
		},
	}

	// Step 1: Download & extract uv + IndexTTS 2.5 engine source
	m.setIndexTTSInstallStatus(job, func(s *IndexTTSInstallStatus) {
		s.Status = "downloading_runtime"
		s.Phase = "downloading_runtime"
		s.Message = "正在下载独立 Python 管理工具（uv）与 IndexTTS 2.5 引擎源码…"
		s.Percent = 2
	})

	if !isFile(uvBin) {
		uvWheelPath := filepath.Join(downloadsDir, "uv.whl")
		if err := m.downloadAndVerify(ctx, downloadClient, uvSpec, uvWheelPath, func(done, total int64) {
			m.setIndexTTSInstallStatus(job, func(s *IndexTTSInstallStatus) {
				s.CurrentFile = "uv"
				s.CompletedBytes = done
				s.TotalBytes = total
				if total > 0 {
					s.Percent = 2 + int(done*4/total)
				}
			})
		}); err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			finalStatus.Error = err.Error()
			finalStatus.Message = "下载 uv 运行时失败：" + err.Error()
			return
		}
		if err := extractUVFromWheel(uvWheelPath, uvBin); err != nil {
			finalStatus.Error = err.Error()
			finalStatus.Message = "解压 uv 运行时失败：" + err.Error()
			return
		}
	}

	if !isFile(filepath.Join(engineDir, "pyproject.toml")) || !isDir(filepath.Join(engineDir, "indextts")) {
		engineZipPath := filepath.Join(downloadsDir, "index-tts-engine.zip")
		if err := m.downloadAndVerify(ctx, downloadClient, engineSpec, engineZipPath, func(done, total int64) {
			m.setIndexTTSInstallStatus(job, func(s *IndexTTSInstallStatus) {
				s.CurrentFile = "index-tts-engine.zip"
				s.CompletedBytes = done
				s.TotalBytes = total
				if total > 0 {
					s.Percent = 6 + int(done*6/total)
				}
			})
		}); err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			finalStatus.Error = err.Error()
			finalStatus.Message = "下载 IndexTTS 2.5 引擎源码失败：" + err.Error()
			return
		}
		if err := extractZipStripRoot(engineZipPath, engineDir); err != nil {
			finalStatus.Error = err.Error()
			finalStatus.Message = "解压 IndexTTS 2.5 引擎源码失败：" + err.Error()
			return
		}
	}

	// Step 2: Create isolated Python venv & install dependencies via uv
	m.setIndexTTSInstallStatus(job, func(s *IndexTTSInstallStatus) {
		s.Status = "installing_deps"
		s.Phase = "installing_deps"
		s.CurrentFile = "Python 3.10 + IndexTTS 2.5 依赖"
		s.Message = "正在准备独立 Python 环境并安装 IndexTTS 2.5 依赖（含 PyTorch，已启用国内镜像加速）…"
		s.Percent = 14
	})

	uvEnvBase := appendDetectedProxyEnv(append(os.Environ(),
		"UV_PYTHON_PREFERENCE=only-managed",
		"UV_PYTHON_INSTALL_DIR="+filepath.Join(installRoot, "python"),
		"UV_CACHE_DIR="+filepath.Join(installRoot, "uv-cache"),
		"UV_LINK_MODE=copy",
		"UV_HTTP_TIMEOUT=300",
	))
	uvEnvMirror := append(append([]string{}, uvEnvBase...),
		"UV_DEFAULT_INDEX=https://mirrors.aliyun.com/pypi/simple/",
		"UV_INDEX=pytorch-cuda=https://mirrors.aliyun.com/pytorch-wheels/cu128/",
	)

	syncArgs := []string{"sync", "--no-dev", "--python", "3.10"}
	if err := runCommandLogged(ctx, uvBin, syncArgs, engineDir, uvEnvMirror, m.logFilePath(ServiceIndexTTS)); err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		// Fallback to official PyPI / PyTorch indexes if China mirror fails.
		m.setIndexTTSInstallStatus(job, func(s *IndexTTSInstallStatus) {
			s.Message = "国内镜像拉取未成功，正在自动切换官方源安装 IndexTTS 2.5 依赖…"
		})
		if fallbackErr := runCommandLogged(ctx, uvBin, syncArgs, engineDir, uvEnvBase, m.logFilePath(ServiceIndexTTS)); fallbackErr != nil {
			if errors.Is(fallbackErr, context.Canceled) {
				return
			}
			finalStatus.Error = fallbackErr.Error()
			finalStatus.Message = "安装 IndexTTS 2.5 Python 依赖失败，请查看日志：" + fallbackErr.Error()
			return
		}
	}

	if !isFile(venvPython) {
		venvPython = detectVenvPython(engineDir)
	}
	if !isFile(venvPython) {
		msg := "依赖安装完成但未找到虚拟环境 Python 可执行文件"
		finalStatus.Error = msg
		finalStatus.Message = msg
		return
	}

	m.setIndexTTSInstallStatus(job, func(s *IndexTTSInstallStatus) {
		s.CurrentFile = "fastapi / uvicorn"
		s.Message = "正在安装本地语音服务接口依赖（fastapi / uvicorn）…"
		s.Percent = 24
	})

	pipArgs := []string{"pip", "install", "--python", venvPython, "fastapi", "uvicorn", "python-multipart"}
	if err := runCommandLogged(ctx, uvBin, pipArgs, engineDir, uvEnvMirror, m.logFilePath(ServiceIndexTTS)); err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		if fallbackErr := runCommandLogged(ctx, uvBin, pipArgs, engineDir, uvEnvBase, m.logFilePath(ServiceIndexTTS)); fallbackErr != nil {
			if errors.Is(fallbackErr, context.Canceled) {
				return
			}
			finalStatus.Error = fallbackErr.Error()
			finalStatus.Message = "安装 FastAPI / Uvicorn 依赖失败：" + fallbackErr.Error()
			return
		}
	}

	// Step 3: Download & verify model weights (~7 GB)
	var totalWeightBytes int64
	for _, w := range weights {
		totalWeightBytes += w.Size
	}
	var completedWeightBytes int64
	totalFiles := len(weights)

	m.setIndexTTSInstallStatus(job, func(s *IndexTTSInstallStatus) {
		s.Status = "downloading_weights"
		s.Phase = "downloading_weights"
		s.TotalFiles = totalFiles
		s.CompletedFiles = 0
		s.TotalBytes = totalWeightBytes
		s.CompletedBytes = 0
		s.Message = fmt.Sprintf("正在下载 IndexTTS 2.5 模型权重（共 %d 个文件，约 %.1f GB）…", totalFiles, float64(totalWeightBytes)/(1024*1024*1024))
		s.Percent = 25
	})

	for idx, w := range weights {
		if ctx.Err() != nil {
			return
		}
		dst, err := safeJoinUnder(checkpointsDir, w.Path)
		if err != nil {
			finalStatus.Error = err.Error()
			finalStatus.Message = "模型文件路径非法：" + err.Error()
			return
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			finalStatus.Error = err.Error()
			finalStatus.Message = "创建权重子目录失败"
			return
		}

		baseCompleted := completedWeightBytes
		if err := m.downloadAndVerify(ctx, downloadClient, w, dst, func(fileDone, _ int64) {
			curTotalDone := baseCompleted + fileDone
			if curTotalDone > totalWeightBytes && totalWeightBytes > 0 {
				curTotalDone = totalWeightBytes
			}
			pct := 25
			if totalWeightBytes > 0 {
				pct = 25 + int(curTotalDone*70/totalWeightBytes)
			}
			m.setIndexTTSInstallStatus(job, func(s *IndexTTSInstallStatus) {
				s.CurrentFile = w.Path
				s.CompletedFiles = idx
				s.TotalFiles = totalFiles
				s.CompletedBytes = curTotalDone
				s.TotalBytes = totalWeightBytes
				s.Percent = pct
				s.Message = fmt.Sprintf("正在下载模型权重 (%d/%d)：%s", idx+1, totalFiles, w.Path)
			})
		}); err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			finalStatus.Error = err.Error()
			finalStatus.Message = fmt.Sprintf("下载权重 %s 失败：%s", w.Path, err.Error())
			return
		}
		completedWeightBytes += w.Size
		m.setIndexTTSInstallStatus(job, func(s *IndexTTSInstallStatus) {
			s.CompletedFiles = idx + 1
			s.CompletedBytes = completedWeightBytes
			if totalWeightBytes > 0 {
				s.Percent = 25 + int(completedWeightBytes*70/totalWeightBytes)
			}
		})
	}

	// Step 4: Save managed paths to config & start IndexTTS 2.5
	m.setIndexTTSInstallStatus(job, func(s *IndexTTSInstallStatus) {
		s.Status = "starting"
		s.Phase = "starting"
		s.CurrentFile = ""
		s.Message = "正在保存配置并启动 IndexTTS 2.5 本地服务…"
		s.Percent = 96
	})

	if ctx.Err() != nil {
		return
	}
	if _, err := m.UpdateConfig(ConfigPatch{
		IndexTTS: &ServiceConfigPatch{
			ServiceDir: &engineDir,
			PythonPath: &venvPython,
			ModelDir:   &checkpointsDir,
		},
	}); err != nil {
		finalStatus.Error = err.Error()
		finalStatus.Message = "保存 IndexTTS 2.5 路径配置失败：" + err.Error()
		return
	}

	if ctx.Err() != nil {
		return
	}
	if err := m.Start(ctx, ServiceIndexTTS); err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		finalStatus.Error = err.Error()
		finalStatus.Message = "IndexTTS 2.5 已下载完成，但启动失败：" + err.Error()
		return
	}

	finalStatus = IndexTTSInstallStatus{
		Status:         "succeeded",
		Phase:          "succeeded",
		Message:        "IndexTTS 2.5 已下载并启动就绪",
		CompletedFiles: totalFiles,
		TotalFiles:     totalFiles,
		CompletedBytes: totalWeightBytes,
		TotalBytes:     totalWeightBytes,
		Percent:        100,
	}
}

func (m *Manager) downloadAndVerify(ctx context.Context, client *http.Client, spec indexttsArtifact, dst string, onProgress func(done, total int64)) error {
	if isFile(dst) {
		if ok, _ := verifyFileSHA256(dst, spec.SHA256, spec.Size); ok {
			if onProgress != nil {
				onProgress(spec.Size, spec.Size)
			}
			return nil
		}
		_ = os.Remove(dst)
	}

	urls := make([]string, 0, 2)
	if strings.TrimSpace(spec.Mirror) != "" {
		urls = append(urls, strings.TrimSpace(spec.Mirror))
	}
	if strings.TrimSpace(spec.URL) != "" {
		urls = append(urls, strings.TrimSpace(spec.URL))
	}
	if len(urls) == 0 {
		return errors.New("缺少下载地址")
	}

	partPath := dst + ".part"
	var lastErr error
	for _, rawURL := range urls {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := downloadFileResumable(ctx, client, rawURL, partPath, spec.Size, onProgress); err != nil {
			lastErr = err
			continue
		}
		ok, actualHash := verifyFileSHA256(partPath, spec.SHA256, spec.Size)
		if !ok {
			_ = os.Remove(partPath)
			lastErr = fmt.Errorf("校验失败（期望 %s，实际 %s）", spec.SHA256[:12], actualHash[:minInt(12, len(actualHash))])
			continue
		}
		if err := os.Rename(partPath, dst); err != nil {
			return err
		}
		return nil
	}
	return lastErr
}

func downloadFileResumable(ctx context.Context, client *http.Client, rawURL, partPath string, expectedSize int64, onProgress func(done, total int64)) error {
	var offset int64
	if info, err := os.Stat(partPath); err == nil && info.Mode().IsRegular() {
		if expectedSize > 0 && info.Size() == expectedSize {
			if onProgress != nil {
				onProgress(expectedSize, expectedSize)
			}
			return nil
		}
		if expectedSize > 0 && info.Size() > expectedSize {
			_ = os.Remove(partPath)
		} else {
			offset = info.Size()
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "CineLoom-IndexTTS-Installer/1.1")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	flags := os.O_CREATE | os.O_WRONLY
	switch resp.StatusCode {
	case http.StatusPartialContent:
		flags |= os.O_APPEND
	case http.StatusOK:
		offset = 0
		flags |= os.O_TRUNC
	case http.StatusRequestedRangeNotSatisfiable:
		_ = os.Remove(partPath)
		return fmt.Errorf("断点续传偏移无效，请重试")
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	f, err := os.OpenFile(partPath, flags, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()

	total := expectedSize
	if total <= 0 && resp.ContentLength > 0 {
		total = offset + resp.ContentLength
	}

	buf := make([]byte, 128*1024)
	written := offset
	lastReport := time.Now()
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				return wErr
			}
			written += int64(n)
			if onProgress != nil && time.Since(lastReport) >= 250*time.Millisecond {
				onProgress(written, total)
				lastReport = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if onProgress != nil {
		onProgress(written, total)
	}
	return f.Sync()
}

func verifyFileSHA256(path, expectedSHA string, expectedSize int64) (bool, string) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false, ""
	}
	if expectedSize > 0 && info.Size() != expectedSize {
		return false, fmt.Sprintf("size=%d", info.Size())
	}
	if strings.TrimSpace(expectedSHA) == "" {
		return true, ""
	}
	f, err := os.Open(path)
	if err != nil {
		return false, ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, ""
	}
	actual := hex.EncodeToString(h.Sum(nil))
	return strings.EqualFold(actual, strings.TrimSpace(expectedSHA)), actual
}

func extractUVFromWheel(wheelPath, dstBin string) error {
	zr, err := zip.OpenReader(wheelPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	wantName := "uv"
	if runtime.GOOS == "windows" {
		wantName = "uv.exe"
	}
	for _, f := range zr.File {
		if filepath.Base(f.Name) == wantName && strings.Contains(filepath.ToSlash(f.Name), "/scripts/") {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			defer rc.Close()
			tmp := dstBin + ".tmp"
			out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, rc); err != nil {
				out.Close()
				_ = os.Remove(tmp)
				return err
			}
			if err := out.Close(); err != nil {
				_ = os.Remove(tmp)
				return err
			}
			return os.Rename(tmp, dstBin)
		}
	}
	return fmt.Errorf("未在 uv 安装包中找到 %s 可执行文件", wantName)
}

func extractZipStripRoot(zipPath, dstDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	for _, f := range zr.File {
		slash := filepath.ToSlash(f.Name)
		parts := strings.SplitN(strings.TrimPrefix(slash, "/"), "/", 2)
		if len(parts) < 2 || parts[1] == "" {
			continue
		}
		target, err := safeJoinUnder(dstDir, parts[1])
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode().Perm()|0o600)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func safeJoinUnder(baseDir, rel string) (string, error) {
	cleaned := filepath.Clean(rel)
	if cleaned == "." || cleaned == "" || filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, "..") {
		return "", fmt.Errorf("非法相对路径: %s", rel)
	}
	joined := filepath.Join(baseDir, cleaned)
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	absJoined, err := filepath.Abs(joined)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(absJoined, absBase+string(filepath.Separator)) && absJoined != absBase {
		return "", fmt.Errorf("路径越界: %s", rel)
	}
	return joined, nil
}

func runCommandLogged(ctx context.Context, bin string, args []string, dir string, env []string, logFile string) error {
	_ = os.MkdirAll(filepath.Dir(logFile), 0o700)
	f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err == nil {
		defer f.Close()
		_, _ = fmt.Fprintf(f, "\n[cineloom-installer] $ %s %s\n", bin, strings.Join(args, " "))
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = env
	if f != nil {
		cmd.Stdout = f
		cmd.Stderr = f
	}
	return cmd.Run()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
