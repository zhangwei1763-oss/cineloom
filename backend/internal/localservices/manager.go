package localservices

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/mediatools"
	"infinite-canvas/backend/internal/workspace"
)

const (
	StateStopped      = "stopped"
	StateStarting     = "starting"
	StateRunning      = "running"
	StateExternal     = "external"
	StateError        = "error"
	StateUnconfigured = "unconfigured"
	StatePortConflict = "port_conflict"
)

type ServiceStatus struct {
	PortableMode    bool   `json:"portableMode,omitempty"`
	PortableURL     string `json:"portableUrl,omitempty"`
	PortableDir     string `json:"portableDir,omitempty"`
	ID              string `json:"id"`
	Label           string `json:"label"`
	State           string `json:"state"`
	Owned           bool   `json:"owned"`
	AutoStart       bool   `json:"autoStart"`
	Port            int    `json:"port"`
	CDPPort         int    `json:"cdpPort,omitempty"`
	BaseURL         string `json:"baseUrl"`
	AdminURL        string `json:"adminUrl,omitempty"`
	ServiceDir      string `json:"serviceDir"`
	PythonPath      string `json:"pythonPath"`
	ModelDir        string `json:"modelDir,omitempty"`
	ProfileRoot     string `json:"profileRoot,omitempty"`
	WeightsReady    *bool  `json:"weightsReady,omitempty"`
	ModelLoaded     *bool  `json:"modelLoaded,omitempty"`
	ModelLoading    *bool  `json:"modelLoading,omitempty"`
	Hardware        string `json:"hardware,omitempty"`
	Device          string `json:"device,omitempty"`
	VoicesDirSynced *bool  `json:"voicesDirSynced,omitempty"`
	PID             int    `json:"pid,omitempty"`
	LastError       string `json:"lastError,omitempty"`
	Warning         string `json:"warning,omitempty"`
}

type StatusSnapshot struct {
	Services []ServiceStatus `json:"services"`
	Config   Config          `json:"config"`
}

type managedChild struct {
	cmd      *exec.Cmd
	done     chan struct{}
	nonce    string
	stopping bool
	exited   bool
	waitErr  error
	logFile  *os.File
}

type serviceSlot struct {
	state     string
	owned     bool
	child     *managedChild
	lastError string
	warning   string
	starting  bool
}

type Options struct {
	DataDir        string
	VoicesDir      string
	ProviderConfig *workspace.ProviderConfig
}

type Manager struct {
	modelBridgeMu   sync.Mutex
	mu              sync.Mutex
	dataDir         string
	voicesDir       string
	providerConfig  *workspace.ProviderConfig
	cfg             Config
	slots           map[string]*serviceSlot
	httpClient      *http.Client
	startCtx        context.Context
	startCancel     context.CancelFunc
	startWg         sync.WaitGroup
	closed          bool
	museLogin       *museLogin
	indexttsInstall *indexttsInstallJob
	museInstall     *museInstallJob
}

func New(opts Options) *Manager {
	dataDir := strings.TrimSpace(opts.DataDir)
	cfg := loadConfig(dataDir)
	return &Manager{
		dataDir:        dataDir,
		voicesDir:      strings.TrimSpace(opts.VoicesDir),
		providerConfig: opts.ProviderConfig,
		cfg:            cfg,
		slots: map[string]*serviceSlot{
			ServiceMuse:     {state: StateStopped},
			ServiceIndexTTS: {state: StateStopped},
		},
		httpClient: &http.Client{
			Timeout: 2500 * time.Millisecond,
			Transport: &http.Transport{
				Proxy: nil,
			},
		},
	}
}

// StartAutoAsync launches auto-start enabled services asynchronously without blocking app startup.
func (m *Manager) StartAutoAsync(ctx context.Context) {
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	cfg := m.cfg
	if m.startCancel != nil {
		m.startCancel()
	}
	runCtx, cancel := context.WithCancel(ctx)
	m.startCtx = runCtx
	m.startCancel = cancel
	launchMuse := cfg.Muse.AutoStart
	launchTTS := cfg.IndexTTS.AutoStart
	if launchMuse {
		m.startWg.Add(1)
	}
	if launchTTS {
		m.startWg.Add(1)
	}
	m.mu.Unlock()

	if launchMuse {
		go func() {
			defer m.startWg.Done()
			if err := m.Start(runCtx, ServiceMuse); err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("localservices: muse2api auto-start skipped/failed: %v", err)
			}
		}()
	}
	if launchTTS {
		go func() {
			defer m.startWg.Done()
			if err := m.Start(runCtx, ServiceIndexTTS); err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("localservices: indextts2 auto-start skipped/failed: %v", err)
			}
		}()
	}
}

func (m *Manager) Config() Config {
	if m == nil {
		return Config{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

func (m *Manager) UpdateConfig(patch ConfigPatch) (Config, error) {
	if m == nil {
		return Config{}, kernel.BadAuthRequest("本地服务管理器尚未初始化")
	}
	m.mu.Lock()
	next := m.cfg
	if patch.Muse != nil {
		if err := applyPatch(&next.Muse, *patch.Muse, true); err != nil {
			m.mu.Unlock()
			return Config{}, kernel.BadAuthRequest(err.Error())
		}
	}
	if patch.IndexTTS != nil {
		if err := applyPatch(&next.IndexTTS, *patch.IndexTTS, false); err != nil {
			m.mu.Unlock()
			return Config{}, kernel.BadAuthRequest(err.Error())
		}
	}
	if err := saveConfig(m.dataDir, next); err != nil {
		m.mu.Unlock()
		return Config{}, err
	}
	m.cfg = next
	m.mu.Unlock()
	return next, nil
}

func applyPatch(dst *ServiceConfig, p ServiceConfigPatch, allowCDP bool) error {
	if p.AutoStart != nil {
		dst.AutoStart = *p.AutoStart
	}
	if p.Port != nil {
		if *p.Port < 1024 || *p.Port > 65535 {
			return errors.New("服务端口需在 1024–65535 之间")
		}
		dst.Port = *p.Port
	}
	if allowCDP && p.CDPPort != nil {
		if *p.CDPPort < 1024 || *p.CDPPort > 65535 {
			return errors.New("CDP 端口需在 1024–65535 之间")
		}
		dst.CDPPort = *p.CDPPort
	}
	if !allowCDP && p.PortableDir != nil {
		return configurePortableIndex(dst, *p.PortableDir)
	}
	if p.ServiceDir != nil {
		dst.ServiceDir = strings.TrimSpace(*p.ServiceDir)
		if dst.PythonPath == "" && dst.ServiceDir != "" {
			dst.PythonPath = detectVenvPython(dst.ServiceDir)
		}
	}
	if p.PythonPath != nil {
		dst.PythonPath = strings.TrimSpace(*p.PythonPath)
	}
	if p.ModelDir != nil {
		dst.ModelDir = strings.TrimSpace(*p.ModelDir)
	}
	if p.ProfileRoot != nil {
		dst.ProfileRoot = strings.TrimSpace(*p.ProfileRoot)
	}
	return nil
}

// Start ensures the named service is running (either adopting a verified external instance or spawning an owned child).
func (m *Manager) Start(ctx context.Context, id string) error {
	if m == nil {
		return kernel.BadAuthRequest("本地服务管理器尚未初始化")
	}
	if id != ServiceMuse && id != ServiceIndexTTS {
		return kernel.BadAuthRequest("未知本地服务标识")
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return errors.New("应用正在关闭")
	}
	slot := m.slots[id]
	if slot.starting {
		m.mu.Unlock()
		return nil
	}
	if slot.child != nil && !slot.child.exited {
		m.mu.Unlock()
		return nil
	}
	cfg := m.cfg
	slot.starting = true
	slot.state = StateStarting
	slot.lastError = ""
	slot.warning = ""
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		slot.starting = false
		m.mu.Unlock()
	}()

	switch id {
	case ServiceMuse:
		return m.startMuse(ctx, cfg.Muse)
	case ServiceIndexTTS:
		return m.startIndexTTS(ctx, cfg.IndexTTS)
	default:
		return kernel.BadAuthRequest("未知本地服务标识")
	}
}

func (m *Manager) startMuse(ctx context.Context, cfg ServiceConfig) error {
	key, keyErr := resolveOrCreateMuseKey(m.dataDir, cfg.ServiceDir)
	if keyErr != nil {
		m.setSlotError(ServiceMuse, StateError, fmt.Sprintf("准备 Muse2API 密钥失败: %v", keyErr))
		return keyErr
	}

	// Probe existing listener before spawning.
	if tcpPortInUse(cfg.Port) {
		if m.probeMuseRunning(ctx, cfg.Port, key, "") {
			m.mu.Lock()
			slot := m.slots[ServiceMuse]
			slot.state = StateExternal
			slot.owned = false
			slot.lastError = ""
			slot.warning = "检测到外部 Muse2API 已在运行，当前自动复用（退出应用不会停止外部实例）"
			m.mu.Unlock()
			m.ensureMuseChannel(cfg.Port, key)
			return nil
		}
		err := fmt.Errorf("端口 %d 已被其他程序占用，无法启动 Muse2API", cfg.Port)
		m.setSlotError(ServiceMuse, StatePortConflict, err.Error())
		return err
	}

	if cfg.ServiceDir == "" || !isFile(filepath.Join(cfg.ServiceDir, "app.py")) {
		err := errors.New("未找到 Muse2API 目录，请在「工作区设置 → 本地服务」配置路径")
		m.setSlotError(ServiceMuse, StateUnconfigured, err.Error())
		return err
	}
	if updated, oldVer, newVer, syncErr := syncBundledMuseSource(cfg.ServiceDir); syncErr != nil {
		log.Printf("[localservices] muse2api 代码同步跳过（保留现有版本）: %v", syncErr)
	} else if updated {
		log.Printf("[localservices] 已自动将 Muse2API 代码从 %s 同步更新至 %s（已保留账号数据与虚拟环境）", oldVer, newVer)
	}
	pythonBin := cfg.PythonPath
	if pythonBin == "" {
		pythonBin = detectVenvPython(cfg.ServiceDir)
	}
	if pythonBin == "" || !isFile(pythonBin) {
		err := errors.New("未找到 Muse2API Python 虚拟环境，请检查 .venv/bin/python 路径")
		m.setSlotError(ServiceMuse, StateUnconfigured, err.Error())
		return err
	}
	if cfg.CDPPort > 0 && tcpPortInUse(cfg.CDPPort) {
		// First try to gracefully close an orphaned HeadlessChrome left behind by a
		// previous crash/upgrade so we reuse the original CDP port instead of leaking browsers.
		if tryCloseHeadlessCDP(ctx, cfg.CDPPort) {
			log.Printf("[localservices] 已清理占用端口 %d 的残留无头浏览器进程，继续复用该端口", cfg.CDPPort)
		} else {
			oldPort := cfg.CDPPort
			nextPort := pickFreeLoopbackPort(oldPort)
			if nextPort <= 0 {
				err := fmt.Errorf("浏览器调试端口 %d 已被占用，且未能找到可用替代端口", oldPort)
				m.setSlotError(ServiceMuse, StatePortConflict, err.Error())
				return err
			}
			cfg.CDPPort = nextPort
			m.mu.Lock()
			m.cfg.Muse.CDPPort = nextPort
			updatedCfg := m.cfg
			m.mu.Unlock()
			_ = saveConfig(m.dataDir, updatedCfg)
			log.Printf("[localservices] muse2api CDP 端口 %d 已被占用，已自动切换至空闲端口 %d", oldPort, nextPort)
		}
	}

	scriptPath, err := m.writeEntryScript("muse_entry.py", museEntryScript)
	if err != nil {
		m.setSlotError(ServiceMuse, StateError, err.Error())
		return err
	}
	profileRoot := cfg.ProfileRoot
	if profileRoot == "" {
		profileRoot = filepath.Join(m.dataDir, "local-services", "muse-browser")
	}
	// Isolate Chromium --user-data-dir per CDP port so an orphaned browser holding
	// a previous port's profile lock never causes the new Chromium instance to exit.
	effectiveProfileRoot := filepath.Join(profileRoot, fmt.Sprintf("cdp-%d", cfg.CDPPort))
	_ = os.MkdirAll(effectiveProfileRoot, 0o700)

	nonce := generateNonce()
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", cfg.Port)
	env := append(os.Environ(),
		"MUSE2API_HOME="+cfg.ServiceDir,
		"MUSE2API_HOST=127.0.0.1",
		"MUSE2API_PORT="+strconv.Itoa(cfg.Port),
		"MUSE2API_CDP_PORT="+strconv.Itoa(cfg.CDPPort),
		"MUSE2API_PUBLIC_BASE="+baseURL,
		"MUSE2API_PROFILE_ROOT="+effectiveProfileRoot,
		"MUSE2API_KEY="+key,
		"MUSE2API_BUSY_RETRIES=2",
		"MUSE2API_VIDEO_HEDGE=0",
		"PYTHONDONTWRITEBYTECODE=1",
		"CINELOOM_INSTANCE_NONCE="+nonce,
	)
	env = appendDetectedProxyEnv(env)

	child, err := m.spawnChild(ServiceMuse, pythonBin, []string{"-u", scriptPath}, cfg.ServiceDir, env, nonce)
	if err != nil {
		m.setSlotError(ServiceMuse, StateError, fmt.Sprintf("启动 Muse2API 失败: %v", err))
		return err
	}

	if err := m.waitReady(ctx, child, 20*time.Second, func(checkCtx context.Context) bool {
		return m.probeMuseIdentity(checkCtx, cfg.Port, nonce)
	}); err != nil {
		m.stopOwnedChild(ServiceMuse, child)
		m.setSlotError(ServiceMuse, StateError, fmt.Sprintf("Muse2API 启动未就绪: %v", err))
		return err
	}

	m.mu.Lock()
	slot := m.slots[ServiceMuse]
	if slot.child == child && !child.exited {
		slot.state = StateRunning
		slot.owned = true
		slot.lastError = ""
		slot.warning = ""
	}
	m.mu.Unlock()
	m.ensureMuseChannel(cfg.Port, key)
	return nil
}

func (m *Manager) startIndexTTS(ctx context.Context, cfg ServiceConfig) error {
	key, keyErr := resolveOrCreateIndexTTSKey(m.dataDir)
	if keyErr != nil {
		m.setSlotError(ServiceIndexTTS, StateError, fmt.Sprintf("准备 IndexTTS 2.5 密钥失败: %v", keyErr))
		return keyErr
	}

	// Probe existing listener before spawning.
	if tcpPortInUse(cfg.Port) {
		if health, ok := m.probeIndexTTSHealth(ctx, cfg.Port, key); ok {
			synced := sameDirPath(health.VoicesDir, m.voicesDir)
			warning := "检测到外部 IndexTTS 2.5 已在运行，当前自动复用（退出应用不会停止外部实例）"
			if !synced && m.voicesDir != "" {
				warning = "外部 IndexTTS 2.5 正在运行，但其音色目录与软件内置音色库不一致；建议关闭外部终端后在软件内重启 IndexTTS 2.5，以便新导入的音色立即用于合成。"
			}
			m.mu.Lock()
			slot := m.slots[ServiceIndexTTS]
			slot.state = StateExternal
			slot.owned = false
			slot.lastError = ""
			slot.warning = warning
			m.mu.Unlock()
			m.ensureIndexTTSChannel(cfg.Port, key)
			return nil
		}
		err := fmt.Errorf("端口 %d 已被其他程序占用，无法启动 IndexTTS 2.5", cfg.Port)
		m.setSlotError(ServiceIndexTTS, StatePortConflict, err.Error())
		return err
	}

	if cfg.ServiceDir == "" || (!isDir(filepath.Join(cfg.ServiceDir, "indextts")) && !isFile(filepath.Join(cfg.ServiceDir, "api_server.py"))) {
		err := errors.New("未找到 IndexTTS 2.5 目录，请在「工作区设置 → 本地服务」配置路径")
		m.setSlotError(ServiceIndexTTS, StateUnconfigured, err.Error())
		return err
	}
	pythonBin := cfg.PythonPath
	if pythonBin == "" {
		pythonBin = detectVenvPython(cfg.ServiceDir)
	}
	if pythonBin == "" || !isFile(pythonBin) {
		err := errors.New("未找到 IndexTTS 2.5 解释器，请检查整合包目录或手动指定 Python 路径")
		m.setSlotError(ServiceIndexTTS, StateUnconfigured, err.Error())
		return err
	}

	scriptPath, err := m.writeEntryScript("indextts_entry.py", indexTTSEntryScript)
	if err != nil {
		m.setSlotError(ServiceIndexTTS, StateError, err.Error())
		return err
	}
	modelDir := cfg.ModelDir
	if modelDir == "" {
		modelDir = filepath.Join(cfg.ServiceDir, "checkpoints")
	}
	voicesDir := m.voicesDir
	if voicesDir == "" {
		voicesDir = filepath.Join(m.dataDir, "indextts-voices")
	}
	_ = os.MkdirAll(voicesDir, 0o700)

	nonce := generateNonce()
	env := append(os.Environ(),
		"INDEXTTS_ROOT="+cfg.ServiceDir,
		"INDEXTTS_VOICES_DIR="+voicesDir,
		"INDEXTTS_MODEL_DIR="+modelDir,
		"INDEXTTS_PORT="+strconv.Itoa(cfg.Port),
		"INDEXTTS_API_KEY="+key,
		"INDEXTTS_INSTANCE_NONCE="+nonce,
		"PYTHONDONTWRITEBYTECODE=1",
	)
	if ffmpegBin, err := mediatools.ResolveFFmpeg(); err == nil && strings.TrimSpace(ffmpegBin) != "" {
		env = append(env, "CINELOOM_FFMPEG_PATH="+ffmpegBin)
	}

	if pythonBin == filepath.Join(filepath.Dir(cfg.ServiceDir), "runtime", "python.exe") {
		env = append(env, "PYTHONNOUSERSITE=1", "PYTHONHOME="+filepath.Dir(pythonBin), "PYTHONPATH="+cfg.ServiceDir)
	}
	child, err := m.spawnChild(ServiceIndexTTS, pythonBin, []string{"-u", scriptPath}, cfg.ServiceDir, env, nonce)
	if err != nil {
		m.setSlotError(ServiceIndexTTS, StateError, fmt.Sprintf("启动 IndexTTS 2.5 失败: %v", err))
		return err
	}

	if err := m.waitReady(ctx, child, 25*time.Second, func(checkCtx context.Context) bool {
		health, ok := m.probeIndexTTSHealth(checkCtx, cfg.Port, key)
		return ok && health.Nonce == nonce
	}); err != nil {
		m.stopOwnedChild(ServiceIndexTTS, child)
		m.setSlotError(ServiceIndexTTS, StateError, fmt.Sprintf("IndexTTS 2.5 启动未就绪: %v", err))
		return err
	}

	m.mu.Lock()
	slot := m.slots[ServiceIndexTTS]
	if slot.child == child && !child.exited {
		slot.state = StateRunning
		slot.owned = true
		slot.lastError = ""
		slot.warning = ""
	}
	m.mu.Unlock()
	m.ensureIndexTTSChannel(cfg.Port, key)
	return nil
}

// Stop terminates an owned service process group. External processes are never killed.
func (m *Manager) Stop(id string) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	slot, ok := m.slots[id]
	if !ok {
		m.mu.Unlock()
		return kernel.BadAuthRequest("未知本地服务标识")
	}
	if !slot.owned || slot.child == nil {
		if slot.state == StateExternal {
			m.mu.Unlock()
			return kernel.BadAuthRequest("该服务由外部终端启动，CineLoom 不会强行终止外部进程，请在其原终端窗口停止")
		}
		slot.state = StateStopped
		slot.lastError = ""
		m.mu.Unlock()
		return nil
	}
	child := slot.child
	child.stopping = true
	m.mu.Unlock()

	m.stopOwnedChild(id, child)
	return nil
}

// Restart stops an owned service (if running) and starts it fresh.
func (m *Manager) Restart(ctx context.Context, id string) error {
	if err := m.Stop(id); err != nil {
		return err
	}
	return m.Start(ctx, id)
}

// Close cancels any in-flight auto-starts and gracefully stops all CineLoom-owned local services.
func (m *Manager) Close(ctx context.Context) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	m.closed = true
	cancel := m.startCancel
	m.startCancel = nil
	m.mu.Unlock()
	m.closeMuseLogin(ctx)
	m.closeIndexTTSInstall(ctx)
	m.closeMuseInstall(ctx)

	if cancel != nil {
		cancel()
	}
	waitDone := make(chan struct{})
	go func() {
		m.startWg.Wait()
		close(waitDone)
	}()
	select {
	case <-waitDone:
	case <-ctx.Done():
	}

	m.mu.Lock()
	toStop := make(map[string]*managedChild)
	for id, slot := range m.slots {
		if slot.owned && slot.child != nil {
			slot.child.stopping = true
			toStop[id] = slot.child
		}
	}
	m.mu.Unlock()

	var wg sync.WaitGroup
	for id, child := range toStop {
		wg.Add(1)
		go func(id string, child *managedChild) {
			defer wg.Done()
			m.stopOwnedChild(id, child)
		}(id, child)
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Status probes live health of both services without mutating external instances.
func (m *Manager) Status(ctx context.Context) StatusSnapshot {
	if m == nil {
		return StatusSnapshot{Services: []ServiceStatus{}}
	}
	m.mu.Lock()
	cfg := m.cfg
	museSlot := *m.slots[ServiceMuse]
	ttsSlot := *m.slots[ServiceIndexTTS]
	m.mu.Unlock()

	museStatus := m.buildMuseStatus(ctx, cfg.Muse, museSlot)
	ttsStatus := m.buildIndexTTSStatus(ctx, cfg.IndexTTS, ttsSlot)

	return StatusSnapshot{
		Services: []ServiceStatus{museStatus, ttsStatus},
		Config:   cfg,
	}
}

// ReadLogs returns the tail of the managed service log with API keys redacted.
func (m *Manager) ReadLogs(id string) (string, error) {
	if m == nil {
		return "", nil
	}
	if id != ServiceMuse && id != ServiceIndexTTS {
		return "", kernel.BadAuthRequest("未知本地服务标识")
	}
	logPath := m.logFilePath(id)
	f, err := os.Open(logPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	defer f.Close()
	const maxBytes = 12 * 1024
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if info.Size() > maxBytes {
		if _, err := f.Seek(info.Size()-maxBytes, io.SeekStart); err != nil {
			return "", err
		}
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return "", err
	}
	text := string(data)
	// Redact managed keys if any leaked into third-party output.
	if k, err := resolveOrCreateMuseKey(m.dataDir, m.Config().Muse.ServiceDir); err == nil && len(k) >= 8 {
		text = strings.ReplaceAll(text, k, "[REDACTED]")
	}
	if k, err := resolveOrCreateIndexTTSKey(m.dataDir); err == nil && len(k) >= 8 {
		text = strings.ReplaceAll(text, k, "[REDACTED]")
	}
	return text, nil
}

func (m *Manager) spawnChild(id, bin string, args []string, workDir string, env []string, nonce string) (*managedChild, error) {
	logPath := m.logFilePath(id)
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return nil, err
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = workDir
	cmd.Env = env
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	configureProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return nil, err
	}
	child := &managedChild{
		cmd:     cmd,
		done:    make(chan struct{}),
		nonce:   nonce,
		logFile: logFile,
	}
	m.mu.Lock()
	m.slots[id].child = child
	m.slots[id].owned = true
	m.mu.Unlock()

	go func() {
		waitErr := cmd.Wait()
		_ = logFile.Close()
		close(child.done)
		m.mu.Lock()
		defer m.mu.Unlock()
		child.exited = true
		child.waitErr = waitErr
		slot := m.slots[id]
		if slot.child != child {
			return
		}
		slot.child = nil
		slot.owned = false
		if child.stopping {
			slot.state = StateStopped
			slot.lastError = ""
		} else {
			slot.state = StateError
			if waitErr != nil {
				slot.lastError = fmt.Sprintf("进程意外退出: %v", waitErr)
			} else {
				slot.lastError = "进程已退出"
			}
		}
	}()
	return child, nil
}

func (m *Manager) stopOwnedChild(id string, child *managedChild) {
	if child == nil {
		return
	}
	child.stopping = true
	stopProcessGroup(child.cmd, child.done, 5*time.Second)
	m.mu.Lock()
	slot := m.slots[id]
	if slot.child == child {
		slot.child = nil
		slot.owned = false
		slot.state = StateStopped
		slot.lastError = ""
	}
	m.mu.Unlock()
}

func (m *Manager) waitReady(ctx context.Context, child *managedChild, timeout time.Duration, check func(context.Context) bool) error {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		if check(ctx) {
			return nil
		}
		select {
		case <-child.done:
			if child.waitErr != nil {
				return fmt.Errorf("进程启动后立即退出: %w", child.waitErr)
			}
			return errors.New("进程启动后立即退出")
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("等待服务就绪超时，请查看服务日志")
		case <-ticker.C:
		}
	}
}

func (m *Manager) setSlotError(id, state, msg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if slot, ok := m.slots[id]; ok {
		slot.state = state
		slot.lastError = msg
	}
}

func (m *Manager) writeEntryScript(name string, content []byte) (string, error) {
	dir := filepath.Join(m.dataDir, "local-services", "scripts")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func (m *Manager) logFilePath(id string) string {
	return filepath.Join(m.dataDir, "logs", "local-services", id+".log")
}
