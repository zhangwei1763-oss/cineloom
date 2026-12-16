package codexwin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopPaths(t *testing.T) {
	home := t.TempDir()
	write := func(rel string) string {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	root := filepath.Join(home, "商店 App")
	storeFn := func() string { return root }
	alias := write("WindowsApps/codex.exe")
	write("商店 App/app/Codex.exe")
	check := func(path string, want Result) {
		t.Helper()
		if got := find(home, home, home, path, storeFn); got != want {
			t.Fatalf("got %+v want %+v", got, want)
		}
	}
	check(alias, Result{Desktop: true})
	cli := write("商店 App/app/resources/codex.exe")
	check(alias, Result{CLI: cli, Desktop: true})
	check("", Result{CLI: cli, Desktop: true})
	local := write("Programs/Codex/resources/codex.exe")
	check("", Result{CLI: local, Desktop: true})
	npm := write("npm/codex.cmd")
	check("", Result{CLI: npm})
	path := write("bin/codex.exe")
	check(path, Result{CLI: path})
	versioned := write("OpenAI/Codex/bin/1.2.3/codex.exe")
	check(path, Result{CLI: versioned, Desktop: true})
}
