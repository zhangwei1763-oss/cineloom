// Package localservices manages embedded companion local AI services (Muse2API and IndexTTS2).
package localservices

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed muse_entry.py
var museEntryScript []byte

//go:embed indextts_entry.py
var indexTTSEntryScript []byte

const (
	ServiceMuse     = "muse2api"
	ServiceIndexTTS = "indextts2"

	DefaultMusePort     = 18620
	DefaultMuseCDPPort  = 19220
	DefaultIndexTTSPort = 18631

	configFileName = "local-services.json"
)

type ServiceConfig struct {
	AutoStart   bool   `json:"autoStart"`
	Port        int    `json:"port"`
	CDPPort     int    `json:"cdpPort,omitempty"`
	ServiceDir  string `json:"serviceDir"`
	PythonPath  string `json:"pythonPath"`
	ModelDir    string `json:"modelDir,omitempty"`
	ProfileRoot string `json:"profileRoot,omitempty"`
}

type Config struct {
	Version  int           `json:"version"`
	Muse     ServiceConfig `json:"muse2api"`
	IndexTTS ServiceConfig `json:"indextts2"`
}

type ConfigPatch struct {
	Muse     *ServiceConfigPatch `json:"muse2api,omitempty"`
	IndexTTS *ServiceConfigPatch `json:"indextts2,omitempty"`
}

type ServiceConfigPatch struct {
	PortableDir *string `json:"portableDir,omitempty"`
	AutoStart   *bool   `json:"autoStart,omitempty"`
	Port        *int    `json:"port,omitempty"`
	CDPPort     *int    `json:"cdpPort,omitempty"`
	ServiceDir  *string `json:"serviceDir,omitempty"`
	PythonPath  *string `json:"pythonPath,omitempty"`
	ModelDir    *string `json:"modelDir,omitempty"`
	ProfileRoot *string `json:"profileRoot,omitempty"`
}

func defaultConfig(dataDir string) Config {
	museDir := detectMuseServiceDir()
	musePy := detectVenvPython(museDir)
	if (musePy == "" || !isFile(musePy)) && dataDir != "" {
		_, _, managedMusePy := managedMuseVenvPaths(dataDir)
		if isFile(managedMusePy) {
			musePy = managedMusePy
		}
	}
	profileRoot := ""
	if dataDir != "" {
		profileRoot = filepath.Join(dataDir, "local-services", "muse-browser")
	}
	// If the existing workspace standalone-browser profile already exists next to dataDir, reuse it so logins persist.
	if dataDir != "" {
		sibling := filepath.Join(filepath.Dir(dataDir), "runtime", "standalone-browser")
		if info, err := os.Stat(sibling); err == nil && info.IsDir() {
			profileRoot = sibling
		}
	}

	ttsDir := detectIndexTTSServiceDir()
	ttsPy := ""
	ttsModelDir := ""
	if ttsDir == "" && dataDir != "" {
		_, _, _, managedEngine, managedPy, managedCheckpoints := managedIndexTTSPaths(dataDir)
		if indexManagedComplete(managedEngine, managedPy, managedCheckpoints) {
			ttsDir = managedEngine
			ttsPy = managedPy
			ttsModelDir = managedCheckpoints
		}
	} else if ttsDir != "" {
		ttsPy = detectVenvPython(ttsDir)
		ttsModelDir = filepath.Join(ttsDir, "checkpoints")
	}

	return Config{
		Version: 1,
		Muse: ServiceConfig{
			AutoStart:   true,
			Port:        DefaultMusePort,
			CDPPort:     DefaultMuseCDPPort,
			ServiceDir:  museDir,
			PythonPath:  musePy,
			ProfileRoot: profileRoot,
		},
		IndexTTS: ServiceConfig{
			AutoStart:  true,
			Port:       DefaultIndexTTSPort,
			ServiceDir: ttsDir,
			PythonPath: ttsPy,
			ModelDir:   ttsModelDir,
		},
	}
}

func detectMuseServiceDir() string {
	if env := strings.TrimSpace(os.Getenv("CINELOOM_MUSE2API_DIR")); env != "" && isFile(filepath.Join(env, "app.py")) {
		return env
	}
	candidates := bundledServiceCandidates("muse2api")
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, "Documents", "Codex", "2026-11-15", "https-github-com-czg86389-hub-muse2api", "outputs", "muse2api"),
		)
	}
	for _, dir := range candidates {
		if isFile(filepath.Join(dir, "app.py")) {
			return dir
		}
	}
	return ""
}

func detectIndexTTSServiceDir() string {
	if env := strings.TrimSpace(os.Getenv("CINELOOM_INDEXTTS_DIR")); env != "" && isDir(env) {
		return env
	}
	candidates := bundledServiceCandidates("indextts2")
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".gemini", "antigravity", "scratch", "local-ai-video-studio", "services", "indextts2"),
		)
	}
	for _, dir := range candidates {
		if isDir(filepath.Join(dir, "indextts")) || isFile(filepath.Join(dir, "api_server.py")) {
			return dir
		}
	}
	return ""
}

func bundledServiceCandidates(name string) []string {
	var out []string
	seen := make(map[string]struct{})
	add := func(p string) {
		clean := filepath.Clean(p)
		if _, ok := seen[clean]; ok {
			return
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	walkAncestors := func(start string) {
		cur := filepath.Clean(start)
		for i := 0; i < 6 && cur != "" && cur != string(filepath.Separator); i++ {
			add(filepath.Join(cur, "services", name))
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		dir := filepath.Dir(exe)
		add(filepath.Join(dir, "..", "Resources", "services", name))
		add(filepath.Join(dir, "services", name))
		walkAncestors(dir)
	}
	if cwd, err := os.Getwd(); err == nil && strings.TrimSpace(cwd) != "" {
		walkAncestors(cwd)
	}
	return out
}

func detectVenvPython(serviceDir string) string {
	if strings.TrimSpace(serviceDir) != "" {
		for _, rel := range []string{
			filepath.Join(".venv", "bin", "python"),
			filepath.Join(".venv", "bin", "python3"),
			filepath.Join(".venv", "Scripts", "python.exe"),
			filepath.Join("venv", "bin", "python"),
			filepath.Join("venv", "bin", "python3"),
			filepath.Join("venv", "Scripts", "python.exe"),
		} {
			candidate := filepath.Join(serviceDir, rel)
			if isFile(candidate) {
				return candidate
			}
		}
	}
	for _, bin := range []string{"python3", "python"} {
		if found, err := exec.LookPath(bin); err == nil && strings.TrimSpace(found) != "" {
			return found
		}
	}
	return ""
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func loadConfig(dataDir string) Config {
	cfg := defaultConfig(dataDir)
	if strings.TrimSpace(dataDir) == "" {
		return cfg
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, configFileName))
	if err != nil || len(raw) == 0 {
		return cfg
	}
	var stored Config
	if err := json.Unmarshal(raw, &stored); err != nil {
		return cfg
	}
	mergeServiceConfig(&cfg.Muse, stored.Muse, DefaultMusePort, DefaultMuseCDPPort)
	mergeServiceConfig(&cfg.IndexTTS, stored.IndexTTS, DefaultIndexTTSPort, 0)
	if dataDir != "" {
		_, _, _, engine, python, weights := managedIndexTTSPaths(dataDir)
		if cfg.IndexTTS.ServiceDir == engine && cfg.IndexTTS.ModelDir == weights && !indexManagedComplete(engine, python, weights) {
			cfg.IndexTTS.ServiceDir, cfg.IndexTTS.PythonPath, cfg.IndexTTS.ModelDir = "", "", ""
		}
	}
	return cfg
}

func mergeServiceConfig(dst *ServiceConfig, src ServiceConfig, defaultPort, defaultCDP int) {
	dst.AutoStart = src.AutoStart
	if src.Port > 0 && src.Port <= 65535 {
		dst.Port = src.Port
	} else if dst.Port <= 0 {
		dst.Port = defaultPort
	}
	if defaultCDP > 0 {
		if src.CDPPort > 0 && src.CDPPort <= 65535 {
			dst.CDPPort = src.CDPPort
		} else if dst.CDPPort <= 0 {
			dst.CDPPort = defaultCDP
		}
	}
	if strings.TrimSpace(src.ServiceDir) != "" {
		dst.ServiceDir = strings.TrimSpace(src.ServiceDir)
	}
	if strings.TrimSpace(src.PythonPath) != "" {
		dst.PythonPath = strings.TrimSpace(src.PythonPath)
	} else if dst.PythonPath == "" && dst.ServiceDir != "" {
		dst.PythonPath = detectVenvPython(dst.ServiceDir)
	}
	if strings.TrimSpace(src.ModelDir) != "" {
		dst.ModelDir = strings.TrimSpace(src.ModelDir)
	}
	if strings.TrimSpace(src.ProfileRoot) != "" {
		dst.ProfileRoot = strings.TrimSpace(src.ProfileRoot)
	}
}

func saveConfig(dataDir string, cfg Config) error {
	if strings.TrimSpace(dataDir) == "" {
		return errors.New("dataDir is required")
	}
	cfg.Version = 1
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dataDir, ".local-services-cfg-*")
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
	return os.Rename(tmpName, filepath.Join(dataDir, configFileName))
}

var envMuseKeyRe = regexp.MustCompile(`(?m)^MUSE2API_KEY=(.+)$`)

func resolveOrCreateMuseKey(dataDir, museServiceDir string) (string, error) {
	if key := readMuseKey(museServiceDir); key != "" {
		return key, nil
	}
	return ensureSecretFile(filepath.Join(dataDir, "local-services", "muse.key"))
}

func resolveOrCreateIndexTTSKey(dataDir string) (string, error) {
	// Reuse existing BeefTV-IndexTTS local.key if present so external scripts remain interoperable.
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		legacy := filepath.Join(home, "Library", "Application Support", "BeefTV-IndexTTS", "local.key")
		if raw, err := os.ReadFile(legacy); err == nil {
			if key := strings.TrimSpace(string(raw)); key != "" {
				return key, nil
			}
		}
	}
	return ensureSecretFile(filepath.Join(dataDir, "local-services", "indextts.key"))
}

func ensureSecretFile(path string) (string, error) {
	if raw, err := os.ReadFile(path); err == nil {
		if key := strings.TrimSpace(string(raw)); key != "" {
			return key, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("生成本地服务密钥失败: %w", err)
	}
	key := base64.RawURLEncoding.EncodeToString(buf[:])
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.WriteString(key); err != nil {
		return "", err
	}
	return key, nil
}

func generateNonce() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "nonce-fallback"
	}
	return base64.RawURLEncoding.EncodeToString(buf[:])
}
