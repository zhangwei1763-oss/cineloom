// Package codexwin finds the Codex CLI, not the similarly named desktop GUI.
package codexwin

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Result struct {
	CLI     string
	Desktop bool
}

var store struct {
	sync.Mutex
	until time.Time
	root  string
}

func packageRoot() string {
	store.Lock()
	defer store.Unlock()
	stale := false
	if store.root != "" {
		if _, err := os.Stat(store.root); err != nil {
			stale = true
		}
	}
	if stale || time.Now().After(store.until) {
		store.root = queryStore()
		store.until = time.Now().Add(15 * time.Second)
	}
	return store.root
}

func regular(p string) bool {
	if !filepath.IsAbs(p) {
		return false
	}
	s, e := os.Stat(p)
	return e == nil && s.Mode().IsRegular() && s.Size() > 0
}

func Find(home string) Result {
	path, _ := exec.LookPath("codex")
	return find(home, os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA"), path, packageRoot)
}

func find(home, roaming, local, path string, storeRoot func() string) Result {
	// The desktop updater installs versioned CLI builds outside PATH.
	if filepath.IsAbs(local) {
		root := filepath.Join(local, "OpenAI", "Codex", "bin")
		entries, _ := os.ReadDir(root)
		var latest string
		var modified time.Time
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			p := filepath.Join(root, entry.Name(), "codex.exe")
			if info, err := os.Lstat(p); err == nil && info.Mode().IsRegular() && info.Size() > 0 && info.ModTime().After(modified) {
				latest, modified = p, info.ModTime()
			}
		}
		if latest != "" {
			return Result{CLI: latest, Desktop: true}
		}
		if p := filepath.Join(root, "codex.exe"); regular(p) {
			return Result{CLI: p, Desktop: true}
		}
	}
	var dirs []string
	if roaming != "" {
		dirs = append(dirs, filepath.Join(roaming, "npm"))
	}
	dirs = append(dirs, filepath.Join(home, ".local", "bin"), filepath.Join(home, "scoop", "shims"), filepath.Join(home, ".bun", "bin"), filepath.Join(home, ".npm-global", "bin"))
	// WindowsApps may expose a GUI execution alias named codex.exe.
	if regular(path) && !strings.EqualFold(filepath.Base(filepath.Dir(path)), "WindowsApps") && !regular(filepath.Join(filepath.Dir(path), "resources", "app.asar")) {
		return Result{CLI: path}
	}
	for _, dir := range dirs {
		for _, name := range []string{"codex.exe", "codex.cmd", "codex.bat"} {
			if p := filepath.Join(dir, name); regular(p) {
				return Result{CLI: p}
			}
		}
	}
	var result Result
	check := func(dir string) bool {
		if !filepath.IsAbs(dir) {
			return false
		}
		if regular(filepath.Join(dir, "Codex.exe")) {
			result.Desktop = true
		}
		for _, rel := range []string{"resources/codex.exe", "resources/bin/codex.exe"} {
			if p := filepath.Join(dir, rel); regular(p) {
				result = Result{CLI: p, Desktop: true}
				return true
			}
		}
		return false
	}
	if local != "" && check(filepath.Join(local, "Programs", "Codex")) {
		return result
	}
	if root := storeRoot(); filepath.IsAbs(root) {
		result.Desktop = true
		if !check(filepath.Join(root, "app")) {
			check(root)
		}
	}
	return result
}
