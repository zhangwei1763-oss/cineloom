package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCineLoomSignedWindowsUpdate(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(privateKeyEnv, base64.StdEncoding.EncodeToString(priv))
	t.Setenv(publicKeyEnv, base64.StdEncoding.EncodeToString(pub))
	root := writeFakeWindowsBin(t, t.TempDir())
	for _, dir := range []string{"data", "local-plugins", "services", "test-data"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "user.txt"), []byte("must not ship"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	out := t.TempDir()
	notes := filepath.Join(out, "notes.md")
	if err := os.WriteFile(notes, []byte("更新测试"), 0644); err != nil {
		t.Fatal(err)
	}
	args := []string{"windows-amd64", root, out, "v1.2.0", strings.Repeat("a", 40), notes}
	if err := publishCineLoom(args); err != nil {
		t.Fatal(err)
	}
	for name := range zipNames(t, filepath.Join(out, "CineLoom-windows-amd64-v1.2.0-aaaaaaaaaaaa.zip")) {
		if strings.Contains(name, "user.txt") {
			t.Fatal(name)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "desktop-update.json")); err != nil {
		t.Fatal(err)
	}
	t.Setenv(publicKeyEnv, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err := publishCineLoom(args); err == nil {
		t.Fatal("accepted mismatched signing keys")
	}
}

func TestCineLoomBetaPackages(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(privateKeyEnv, base64.StdEncoding.EncodeToString(priv))
	t.Setenv(publicKeyEnv, base64.StdEncoding.EncodeToString(pub))
	dir := t.TempDir()
	key := filepath.Join(dir, "key.pub")
	notes := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(key, []byte(base64.StdEncoding.EncodeToString(pub)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(notes, []byte("beta"), 0600); err != nil {
		t.Fatal(err)
	}
	inputs := map[string]string{"windows-amd64": writeFakeWindowsBin(t, t.TempDir())}
	// Windows cannot represent a macOS executable bit. Test that archive on Unix runners.
	if runtime.GOOS != "windows" {
		inputs["darwin-arm64"] = writeFakeDarwinApp(t, filepath.Join(dir, "CineLoom.app"))
	}
	for platform, input := range inputs {
		out := t.TempDir()
		if err := publishCineLoom([]string{platform, input, out, "v1.3.0-beta.2", strings.Repeat("b", 40), notes}); err != nil {
			t.Fatal(platform, err)
		}
		archive := filepath.Join(out, "CineLoom-"+platform+"-v1.3.0-beta.2-bbbbbbbbbbbb.zip")
		args := []string{key, filepath.Join(out, "desktop-update.json"), platform, archive}
		if err := verifyCineLoom(args); err != nil {
			t.Fatal(platform, err)
		}
		if err := os.WriteFile(archive, []byte("changed"), 0600); err != nil {
			t.Fatal(err)
		}
		if verifyCineLoom(args) == nil {
			t.Fatal("accepted damaged update")
		}
	}
}
