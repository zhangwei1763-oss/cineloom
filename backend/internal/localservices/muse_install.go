package localservices

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// MuseInstallStatus mirrors IndexTTSInstallStatus for Muse2API one-click
// managed Python (.venv) & dependency installation.
type MuseInstallStatus struct {
	Status         string `json:"status"` // idle | downloading_runtime | installing_deps | starting | succeeded | failed | cancelled
	Phase          string `json:"phase"`
	Message        string `json:"message"`
	CurrentFile    string `json:"currentFile,omitempty"`
	CompletedBytes int64  `json:"completedBytes"`
	TotalBytes     int64  `json:"totalBytes"`
	Percent        int    `json:"percent"`
	Error          string `json:"error,omitempty"`
}

type museInstallJob struct {
	mu     sync.Mutex
	status MuseInstallStatus
	cancel context.CancelFunc
	done   chan struct{}
}

func managedMuseVenvPaths(dataDir string) (installRoot, venvDir, venvPython string) {
	installRoot = filepath.Join(dataDir, "local-services", "muse2api")
	venvDir = filepath.Join(installRoot, ".venv")
	if runtime.GOOS == "windows" {
		venvPython = filepath.Join(venvDir, "Scripts", "python.exe")
	} else {
		venvPython = filepath.Join(venvDir, "bin", "python")
	}
	return
}

func (m *Manager) MuseInstallStatus() MuseInstallStatus {
	if m == nil {
		return MuseInstallStatus{Status: "idle"}
	}
	m.mu.Lock()
	job := m.museInstall
	m.mu.Unlock()
	if job == nil {
		return MuseInstallStatus{Status: "idle"}
	}
	job.mu.Lock()
	defer job.mu.Unlock()
	return job.status
}

func (m *Manager) CancelMuseInstall() MuseInstallStatus {
	if m == nil {
		return MuseInstallStatus{Status: "idle"}
	}
	m.mu.Lock()
	job := m.museInstall
	m.mu.Unlock()
	if job == nil {
		return MuseInstallStatus{Status: "idle"}
	}
	job.mu.Lock()
	cancel := job.cancel
	active := isMuseInstallActive(job.status.Status)
	if active {
		job.status.Status = "cancelled"
		job.status.Phase = "cancelled"
		job.status.Message = "已取消 Muse2API 环境安装"
		job.status.Error = ""
	}
	snap := job.status
	job.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return snap
}

func (m *Manager) closeMuseInstall(ctx context.Context) {
	if m == nil {
		return
	}
	m.mu.Lock()
	job := m.museInstall
	m.mu.Unlock()
	if job == nil {
		return
	}
	job.mu.Lock()
	cancel := job.cancel
	done := job.done
	job.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
		}
	}
}

func isMuseInstallActive(status string) bool {
	switch status {
	case "downloading_runtime", "installing_deps", "starting":
		return true
	default:
		return false
	}
}

func (m *Manager) setMuseInstallStatus(job *museInstallJob, update func(*MuseInstallStatus)) {
	job.mu.Lock()
	defer job.mu.Unlock()
	if job.status.Status == "cancelled" {
		return
	}
	update(&job.status)
}

func (m *Manager) StartMuseInstall(ctx context.Context) (MuseInstallStatus, error) {
	if m == nil {
		return MuseInstallStatus{}, errors.New("本地服务管理器未初始化")
	}
	if strings.TrimSpace(m.dataDir) == "" {
		return MuseInstallStatus{}, errors.New("未配置本地数据目录")
	}

	m.mu.Lock()
	if m.museInstall != nil {
		m.museInstall.mu.Lock()
		active := isMuseInstallActive(m.museInstall.status.Status)
		snap := m.museInstall.status
		m.museInstall.mu.Unlock()
		if active {
			m.mu.Unlock()
			return snap, nil
		}
	}
	jobCtx, cancel := context.WithCancel(context.Background())
	job := &museInstallJob{
		status: MuseInstallStatus{
			Status:  "downloading_runtime",
			Phase:   "downloading_runtime",
			Message: "正在准备 Muse2API 运行环境…",
			Percent: 1,
		},
		cancel: cancel,
		done:   make(chan struct{}),
	}
	m.museInstall = job
	m.mu.Unlock()

	go m.runMuseInstall(jobCtx, job)
	return job.status, nil
}

func (m *Manager) runMuseInstall(ctx context.Context, job *museInstallJob) {
	defer close(job.done)
	finalStatus := MuseInstallStatus{
		Status:  "failed",
		Phase:   "failed",
		Message: "Muse2API 环境安装失败",
	}
	defer func() {
		job.mu.Lock()
		if job.status.Status != "cancelled" {
			job.status = finalStatus
		}
		job.cancel = nil
		job.mu.Unlock()
	}()

	// Locate Muse2API source directory
	m.mu.Lock()
	museDir := strings.TrimSpace(m.cfg.Muse.ServiceDir)
	m.mu.Unlock()
	if museDir == "" || !isDir(museDir) {
		museDir = detectMuseServiceDir()
	}
	if museDir == "" || !isDir(museDir) {
		msg := "未找到 Muse2API 服务目录（services/muse2api），请确认完整解压安装包或手动填写服务目录"
		finalStatus.Error = msg
		finalStatus.Message = msg
		return
	}
	reqPath := filepath.Join(museDir, "requirements.txt")
	if !isFile(reqPath) {
		msg := "Muse2API 目录缺少 requirements.txt：" + reqPath
		finalStatus.Error = msg
		finalStatus.Message = msg
		return
	}

	runtimeMap, _, err := loadIndexTTSManifests()
	if err != nil {
		finalStatus.Error = err.Error()
		finalStatus.Message = "加载独立 Python 工具清单失败：" + err.Error()
		return
	}
	platformKey := runtime.GOOS + "/" + runtime.GOARCH
	uvSpec, ok := runtimeMap[platformKey]
	if !ok {
		msg := fmt.Sprintf("当前系统架构（%s）暂不支持一键安装，请手动创建 Python 3.10 虚拟环境", platformKey)
		finalStatus.Error = msg
		finalStatus.Message = msg
		return
	}

	_, binDir, uvBin, _, _, _ := managedIndexTTSPaths(m.dataDir)
	installRoot, venvDir, venvPython := managedMuseVenvPaths(m.dataDir)
	downloadsDir := filepath.Join(installRoot, "downloads")
	for _, dir := range []string{installRoot, binDir, downloadsDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			finalStatus.Error = err.Error()
			finalStatus.Message = "创建 Muse2API 环境目录失败"
			return
		}
	}

	downloadClient := &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyFromEnvironment},
	}

	// Step 1: Ensure uv binary
	m.setMuseInstallStatus(job, func(s *MuseInstallStatus) {
		s.Status = "downloading_runtime"
		s.Phase = "downloading_runtime"
		s.Message = "正在准备独立 Python 管理工具（uv）…"
		s.Percent = 5
	})
	if !isFile(uvBin) {
		uvWheelPath := filepath.Join(downloadsDir, "uv.whl")
		if err := m.downloadAndVerify(ctx, downloadClient, uvSpec, uvWheelPath, func(done, total int64) {
			m.setMuseInstallStatus(job, func(s *MuseInstallStatus) {
				s.CurrentFile = "uv"
				s.CompletedBytes = done
				s.TotalBytes = total
				if total > 0 {
					s.Percent = 5 + int(done*15/total)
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

	logPath := m.logFilePath(ServiceMuse)
	uvEnvBase := appendDetectedProxyEnv(append(os.Environ(),
		"UV_CACHE_DIR="+filepath.Join(installRoot, "uv-cache"),
		"UV_PYTHON_INSTALL_DIR="+filepath.Join(m.dataDir, "local-services", "uv-python"),
		"UV_HTTP_TIMEOUT=180",
	))
	uvEnvMirror := append(append([]string{}, uvEnvBase...),
		"UV_DEFAULT_INDEX=https://mirrors.aliyun.com/pypi/simple/",
	)

	// Step 2: Create standalone Python 3.10 venv
	m.setMuseInstallStatus(job, func(s *MuseInstallStatus) {
		s.Status = "installing_deps"
		s.Phase = "installing_deps"
		s.CurrentFile = "Python 3.10 (.venv)"
		s.Message = "正在创建独立 Python 3.10 虚拟环境…"
		s.Percent = 25
	})
	if !isFile(venvPython) {
		if err := runCommandLogged(ctx, uvBin, []string{"venv", "--python", "3.10", venvDir}, installRoot, uvEnvBase, logPath); err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			finalStatus.Error = err.Error()
			finalStatus.Message = "创建 Python 3.10 虚拟环境失败：" + err.Error()
			return
		}
	}

	// Step 3: Install requirements.txt
	m.setMuseInstallStatus(job, func(s *MuseInstallStatus) {
		s.Status = "installing_deps"
		s.Phase = "installing_deps"
		s.CurrentFile = "requirements.txt"
		s.Message = "正在安装 Muse2API 依赖包（已启用国内镜像加速）…"
		s.Percent = 50
	})
	musePipArgs := []string{"pip", "install", "--python", venvPython, "-r", reqPath}
	if err := runCommandLogged(ctx, uvBin, musePipArgs, museDir, uvEnvMirror, logPath); err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		if fallbackErr := runCommandLogged(ctx, uvBin, musePipArgs, museDir, uvEnvBase, logPath); fallbackErr != nil {
			if errors.Is(fallbackErr, context.Canceled) {
				return
			}
			finalStatus.Error = fallbackErr.Error()
			finalStatus.Message = "安装 Muse2API 依赖失败：" + fallbackErr.Error()
			return
		}
	}

	// Step 4: Save config & start Muse2API
	m.setMuseInstallStatus(job, func(s *MuseInstallStatus) {
		s.Status = "starting"
		s.Phase = "starting"
		s.CurrentFile = ""
		s.Message = "正在保存配置并启动 Muse2API 本地服务…"
		s.Percent = 90
	})
	if _, err := m.UpdateConfig(ConfigPatch{
		Muse: &ServiceConfigPatch{
			ServiceDir: &museDir,
			PythonPath: &venvPython,
		},
	}); err != nil {
		finalStatus.Error = err.Error()
		finalStatus.Message = "保存 Muse2API 路径配置失败：" + err.Error()
		return
	}

	if err := m.Start(ctx, ServiceMuse); err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		finalStatus.Error = err.Error()
		finalStatus.Message = "Muse2API 环境已安装，但启动失败：" + err.Error()
		return
	}

	finalStatus = MuseInstallStatus{
		Status:  "succeeded",
		Phase:   "succeeded",
		Message: "Muse2API 已安装并启动就绪",
		Percent: 100,
	}
}
