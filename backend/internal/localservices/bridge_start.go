package localservices

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"infinite-canvas/backend/internal/kernel"
)

//go:embed bridgeassets/codex/* bridgeassets/antigravity/*.py
var bundledBridges embed.FS

type bridgeDefinition struct {
	id, label, directory, serviceName string
	port, version                     int
	files                             []string
}

var codexBridge = bridgeDefinition{
	"codex", "local.beeftv.codex-bridge", "BeefTV-Codex-Bridge", "codex-bridge", 18624, 6, []string{"video_review.py", "server.py", "models.py", "response.json"},
}
var antigravityBridge = bridgeDefinition{
	"antigravity", "local.cineloom.antigravity-bridge", "CineLoom-Antigravity-Bridge", "cineloom-antigravity-bridge", 18625, 10, []string{"acp_pool.py", "visual_review.py", "original_video.py", "server.py"},
}

func (b bridgeDefinition) baseURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/v1", b.port)
}

func (b bridgeDefinition) stateDir(home string) string {
	if runtime.GOOS == "windows" {
		if local := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); local != "" {
			return filepath.Join(local, "CineLoom", b.directory)
		}
		return filepath.Join(home, "AppData", "Local", "CineLoom", b.directory)
	}
	return filepath.Join(home, "Library", "Application Support", b.directory)
}

func bridgeClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func bridgeKey(dir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "local.key"))
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(string(raw))
	if key == "" || len(key) > 1024 || strings.ContainsAny(key, "\r\n") {
		return "", fmt.Errorf("本机桥鉴权文件无效")
	}
	return key, nil
}

func (b bridgeDefinition) ready(ctx context.Context, dir string) bool {
	key, err := bridgeKey(dir)
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(b.baseURL(), "/v1")+"/health", nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := bridgeClient(750 * time.Millisecond).Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var status struct {
		OK            bool
		Service       string
		BridgeVersion int
	}
	return res.StatusCode == http.StatusOK && json.NewDecoder(http.MaxBytesReader(nil, res.Body, 4096)).Decode(&status) == nil &&
		status.OK && status.Service == b.serviceName && status.BridgeVersion >= b.version
}

func executable(paths ...string) string {
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			continue
		}
		if stat, err := os.Stat(path); err == nil && stat.Mode().IsRegular() && (runtime.GOOS == "windows" || stat.Mode().Perm()&0111 != 0) {
			return path
		}
	}
	return ""
}

func lookPathAny(names ...string) string {
	for _, name := range names {
		if p, err := exec.LookPath(name); err == nil && p != "" {
			if abs, err := filepath.Abs(p); err == nil {
				return abs
			}
			return p
		}
	}
	return ""
}

func codexExecutableWindows(home string) string {
	if override := executable(strings.TrimSpace(os.Getenv("BEEFTV_CODEX_BIN"))); override != "" {
		return override
	}
	// Desktop installs versioned binaries. An older npm shim on PATH may
	// not support modelProvider/list even when Desktop is up to date.
	if local := os.Getenv("LOCALAPPDATA"); filepath.IsAbs(local) {
		root := filepath.Join(local, "OpenAI", "Codex", "bin")
		entries, _ := os.ReadDir(root)
		var latest string
		var modified time.Time
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			path := filepath.Join(root, entry.Name(), "codex.exe")
			if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && info.ModTime().After(modified) {
				latest, modified = path, info.ModTime()
			}
		}
		if latest != "" {
			return latest
		}
	}
	candidates := []string{lookPathAny("codex")}
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		candidates = append(candidates, filepath.Join(appData, "npm", "codex.cmd"), filepath.Join(appData, "npm", "codex.exe"))
	}
	candidates = append(candidates,
		filepath.Join(home, ".local", "bin", "codex.exe"),
		filepath.Join(home, ".local", "bin", "codex.cmd"),
		filepath.Join(home, "scoop", "shims", "codex.cmd"),
		filepath.Join(home, "scoop", "shims", "codex.exe"),
	)
	if found := executable(candidates...); found != "" {
		return found
	}
	return lookPathAny("codex.exe", "codex.cmd", "codex")
}

func antigravityExecutableWindows(home string) string {
	candidates := []string{strings.TrimSpace(os.Getenv("CINELOOM_AGY_BIN")), lookPathAny("agy")}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		candidates = append(candidates,
			filepath.Join(localApp, "Programs", "antigravity", "bin", "agy.exe"),
			filepath.Join(localApp, "Programs", "antigravity", "bin", "agy.cmd"),
			filepath.Join(localApp, "Antigravity", "bin", "agy.exe"),
		)
	}
	candidates = append(candidates,
		filepath.Join(home, ".local", "bin", "agy.exe"),
		filepath.Join(home, ".local", "bin", "agy.cmd"),
	)
	if found := executable(candidates...); found != "" {
		return found
	}
	return lookPathAny("agy.exe", "agy.cmd", "agy")
}

func bridgePythonWindows(home string) string {
	if p := lookPathAny("python.exe", "python3.exe", "python"); p != "" && !strings.Contains(strings.ToLower(p), "windowsapps") {
		return p
	}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		for _, ver := range []string{"Python313", "Python312", "Python311", "Python310"} {
			candidate := filepath.Join(localApp, "Programs", "Python", ver, "python.exe")
			if isFile(candidate) {
				return candidate
			}
		}
	}
	// Fallback to any CineLoom-managed uv venv python if available
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		for _, rel := range []string{
			filepath.Join("data", "local-services", "muse2api", ".venv", "Scripts", "python.exe"),
			filepath.Join("data", "local-services", "indextts2", "engine", ".venv", "Scripts", "python.exe"),
			filepath.Join("services", "muse2api", ".venv", "Scripts", "python.exe"),
		} {
			if candidate := filepath.Join(exeDir, rel); isFile(candidate) {
				return candidate
			}
		}
	}
	_ = home
	return ""
}

// Prefer the independently updated CLI over an app-bundled snapshot. Keep the
// stable install path (not its symlink target) so later CLI updates are picked up.
func codexExecutable(home string) string {
	return executable(strings.TrimSpace(os.Getenv("BEEFTV_CODEX_BIN")),
		filepath.Join(home, ".local", "bin", "codex"), "/opt/homebrew/bin/codex", "/usr/local/bin/codex",
		"/Applications/Codex.app/Contents/Resources/codex",
		"/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex")
}

func writeAtomicBridgeFile(filename string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(filename), ".bridge-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filename)
}

func bridgePlist(label, python, dir string, env map[string]string) []byte {
	escape := func(v string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(v))
		return b.String()
	}
	envItems := ""
	for _, key := range []string{"PATH", "BEEFTV_CODEX_BIN", "CINELOOM_AGY_BIN"} {
		if v := env[key]; v != "" {
			envItems += "<key>" + key + "</key><string>" + escape(v) + "</string>"
		}
	}
	return []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>%s</string>
<key>ProgramArguments</key><array><string>%s</string><string>-u</string><string>%s</string></array>
<key>EnvironmentVariables</key><dict>%s</dict>
<key>RunAtLoad</key><true/><key>KeepAlive</key><true/><key>ThrottleInterval</key><integer>20</integer>
<key>StandardOutPath</key><string>%s</string><key>StandardErrorPath</key><string>%s</string>
</dict></plist>`, escape(label), escape(python), escape(filepath.Join(dir, "server.py")), envItems,
		escape(filepath.Join(dir, "service.log")), escape(filepath.Join(dir, "service.log"))))
}

func (b bridgeDefinition) ensure(ctx context.Context) error {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return kernel.BadAuthRequest("无法定位本机用户目录")
	}
	dir := b.stateDir(home)
	if b.ready(ctx, dir) {
		return nil
	}
	if runtime.GOOS == "windows" {
		return b.ensureWindows(ctx, home, dir)
	}
	if runtime.GOOS != "darwin" {
		return kernel.BadAuthRequest("此版本的本机模型桥一键启动仅支持 macOS 与 Windows 桌面版")
	}
	python := executable("/usr/local/bin/python3", "/opt/homebrew/bin/python3")
	if python == "" {
		return kernel.BadAuthRequest("未找到 Python 3，请安装 Python 3.10 或更新版本后重试")
	}
	env := map[string]string{"PATH": "/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin"}
	if b.id == "antigravity" {
		binary := executable(filepath.Join(home, ".local", "bin", "agy"), "/opt/homebrew/bin/agy", "/usr/local/bin/agy")
		if binary == "" {
			return kernel.BadAuthRequest("未找到官方 Antigravity CLI。请安装 agy 并登录 Google 账号后重试")
		}
		env["CINELOOM_AGY_BIN"] = binary
	} else {
		binary := codexExecutable(home)
		if binary == "" {
			return kernel.BadAuthRequest("未找到 Codex 客户端或 CLI，请安装并登录 Codex 后重试")
		}
		env["BEEFTV_CODEX_BIN"] = binary
	}
	domain := "gui/" + strconv.Itoa(os.Getuid())
	target := domain + "/" + b.label
	loaded := exec.CommandContext(ctx, "/bin/launchctl", "print", target).Run() == nil
	if !loaded {
		port, dialErr := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(b.port)), 400*time.Millisecond)
		if dialErr == nil {
			_ = port.Close()
			return kernel.BadAuthRequest("本机桥端口已被其他服务占用，未修改或结束该服务")
		}
	}
	agentDir := filepath.Join(home, "Library", "LaunchAgents")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return kernel.BadAuthRequest("无法创建本机桥目录")
	}
	if err := os.MkdirAll(agentDir, 0700); err != nil {
		return kernel.BadAuthRequest("无法创建用户启动服务目录")
	}
	plist := filepath.Join(agentDir, b.label+".plist")
	for _, filename := range b.files {
		payload, err := bundledBridges.ReadFile("bridgeassets/" + b.id + "/" + filename)
		if err != nil {
			return kernel.BadAuthRequest("CineLoom 应用内缺少本机桥组件")
		}
		path := filepath.Join(dir, filename)
		if old, err := os.ReadFile(path); err == nil && !bytes.Equal(old, payload) {
			if err := writeAtomicBridgeFile(path+".previous", old); err != nil {
				return kernel.BadAuthRequest("无法备份旧版本的本机桥")
			}
		}
		if err := writeAtomicBridgeFile(path, payload); err != nil {
			return kernel.BadAuthRequest("无法安装本机桥")
		}
	}
	if old, err := os.ReadFile(plist); err == nil {
		if err := writeAtomicBridgeFile(filepath.Join(dir, "launchagent.previous.plist"), old); err != nil {
			return kernel.BadAuthRequest("无法备份旧版本的启动配置")
		}
	}
	if err := writeAtomicBridgeFile(plist, bridgePlist(b.label, python, dir, env)); err != nil {
		return kernel.BadAuthRequest("无法更新本机启动配置")
	}
	if loaded && exec.CommandContext(ctx, "/bin/launchctl", "bootout", target).Run() != nil {
		return kernel.BadAuthRequest("无法停止旧版本的本机桥")
	}
	if err := exec.CommandContext(ctx, "/bin/launchctl", "bootstrap", domain, plist).Run(); err != nil {
		return kernel.BadAuthRequest("无法启动本机桥；请在 macOS 桌面登录状态下重试")
	}
	due := time.Now().Add(5 * time.Second)
	for time.Now().Before(due) && ctx.Err() == nil {
		if b.ready(ctx, dir) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return kernel.NewAppError(kernel.CodeUnavailable, "本机桥未在规定时间内就绪")
}

func (b bridgeDefinition) ensureWindows(ctx context.Context, home, dir string) error {
	python := bridgePythonWindows(home)
	if python == "" {
		return kernel.BadAuthRequest("未找到 Python 3。请先安装 Python 3.10+（或先在「本地服务与音色」一键安装 Muse2API/IndexTTS2 环境）后重试")
	}
	env := append([]string{}, os.Environ()...)
	env = append(env, "CINELOOM_BRIDGE_STATE_DIR="+dir, "PYTHONUTF8=1")
	if b.id == "antigravity" {
		binary := antigravityExecutableWindows(home)
		if binary == "" {
			return kernel.BadAuthRequest("未找到官方 Antigravity CLI（agy）。请先在 Windows 安装 agy 并登录 Google 账号后重试")
		}
		env = append(env, "CINELOOM_AGY_BIN="+binary)
	} else {
		binary := codexExecutableWindows(home)
		if binary == "" {
			return kernel.BadAuthRequest("未找到 Codex CLI（codex）。请先安装并登录 Codex 后重试")
		}
		env = append(env, "BEEFTV_CODEX_BIN="+binary)
	}

	if conn, dialErr := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(b.port)), 400*time.Millisecond); dialErr == nil {
		_ = conn.Close()
		if b.ready(ctx, dir) {
			return nil
		}
		legacy := b
		legacy.version = 0
		if legacy.ready(ctx, dir) {
			return kernel.BadAuthRequest("检测到旧版本 " + b.id + " 桥仍在运行，请重启 Windows 后重新接入以加载新模型目录")
		}
		return kernel.BadAuthRequest("本机桥端口已被其他服务占用，未修改或结束该服务")
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return kernel.BadAuthRequest("无法创建本机桥目录")
	}
	for _, filename := range b.files {
		payload, err := bundledBridges.ReadFile("bridgeassets/" + b.id + "/" + filename)
		if err != nil {
			return kernel.BadAuthRequest("CineLoom 应用内缺少本机桥组件")
		}
		path := filepath.Join(dir, filename)
		if err := writeAtomicBridgeFile(path, payload); err != nil {
			return kernel.BadAuthRequest("无法安装本机桥")
		}
	}

	logFile, err := os.OpenFile(filepath.Join(dir, "service.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return kernel.BadAuthRequest("无法打开本机桥日志文件")
	}
	cmd := exec.Command(python, "-u", filepath.Join(dir, "server.py"))
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	configureProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return kernel.BadAuthRequest("无法启动 Windows 本机桥进程：" + err.Error())
	}
	_ = logFile.Close()
	go func() { _ = cmd.Wait() }()

	due := time.Now().Add(8 * time.Second)
	for time.Now().Before(due) && ctx.Err() == nil {
		if b.ready(ctx, dir) {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return kernel.NewAppError(kernel.CodeUnavailable, "Windows 本机桥未在规定时间内就绪，请查看 "+filepath.Join(dir, "service.log"))
}
