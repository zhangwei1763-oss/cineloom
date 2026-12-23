package localservices

import (
	"embed"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

//go:embed all:museassets
var bundledMuseFS embed.FS

type museVersionMeta struct {
	Version string `json:"version"`
}

func bundledMuseVersion() string {
	raw, err := bundledMuseFS.ReadFile("museassets/version.json")
	if err != nil {
		return ""
	}
	var meta museVersionMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return ""
	}
	return strings.TrimSpace(meta.Version)
}

func readInstalledMuseVersion(serviceDir string) string {
	raw, err := os.ReadFile(filepath.Join(serviceDir, "version.json"))
	if err != nil {
		return ""
	}
	var meta museVersionMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return ""
	}
	return strings.TrimSpace(meta.Version)
}

func compareDotVersion(a, b string) int {
	pa := strings.Split(strings.TrimPrefix(strings.TrimSpace(a), "v"), ".")
	pb := strings.Split(strings.TrimPrefix(strings.TrimSpace(b), "v"), ".")
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var va, vb int
		if i < len(pa) {
			va, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			vb, _ = strconv.Atoi(pb[i])
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	return 0
}

func installedMuseNeedsSync(serviceDir, bundledVer string) (bool, string) {
	if strings.TrimSpace(serviceDir) == "" || bundledVer == "" {
		return false, ""
	}
	installedVer := readInstalledMuseVersion(serviceDir)
	if installedVer == "" || compareDotVersion(installedVer, bundledVer) < 0 {
		return true, installedVer
	}
	// Self-heal if upstream one-click upgrade overwrote CineLoom's role-aware endpoint.
	if appBytes, err := os.ReadFile(filepath.Join(serviceDir, "app.py")); err == nil {
		if !strings.Contains(string(appBytes), "/v1/videos/role-aware") {
			return true, installedVer
		}
	}
	// Self-heal if cdp.py lacks loopback proxy bypass (trust_env = False).
	if cdpBytes, err := os.ReadFile(filepath.Join(serviceDir, "cdp.py")); err == nil {
		if !strings.Contains(string(cdpBytes), "trust_env = False") {
			return true, installedVer
		}
	}
	// Self-heal if engine.py lacks 7-day video quota exhaustion recognition.
	if engBytes, err := os.ReadFile(filepath.Join(serviceDir, "engine.py")); err == nil {
		s := string(engBytes)
		if !strings.Contains(s, "_QUOTA_EXHAUSTED_WEEKLY_RE") && !strings.Contains(s, "已?达到?上限") {
			return true, installedVer
		}
	}
	return false, installedVer
}

// syncBundledMuseSource safely upgrades Muse2API code files inside serviceDir
// whenever the embedded CineLoom-compatible Muse2API is newer or missing the
// role-aware endpoint. It strictly never touches data/, .venv/, or .git/.
func syncBundledMuseSource(serviceDir string) (bool, string, string, error) {
	bundledVer := bundledMuseVersion()
	need, oldVer := installedMuseNeedsSync(serviceDir, bundledVer)
	if !need {
		return false, oldVer, bundledVer, nil
	}
	err := fs.WalkDir(bundledMuseFS, "museassets", func(relPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		trimmed := strings.TrimPrefix(relPath, "museassets")
		trimmed = strings.TrimPrefix(trimmed, "/")
		if trimmed == "" {
			return nil
		}
		// Never touch user data or virtual environments even if somehow present.
		firstSeg := strings.SplitN(trimmed, "/", 2)[0]
		if firstSeg == "data" || firstSeg == ".venv" || firstSeg == ".git" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		dest := filepath.Join(serviceDir, filepath.FromSlash(trimmed))
		if d.IsDir() {
			return os.MkdirAll(dest, 0o755)
		}
		data, err := bundledMuseFS.ReadFile(relPath)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		return writeAtomicBridgeFile(dest, data)
	})
	if err != nil {
		return false, oldVer, bundledVer, err
	}
	return true, oldVer, bundledVer, nil
}
