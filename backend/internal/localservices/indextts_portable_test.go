package localservices

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIndexPortablePaths(t *testing.T) {
	old := indexttsWeightsManifestRaw
	indexttsWeightsManifestRaw = []byte(`[{"path":"config.yaml","size":2},{"path":"hf_cache/nested","size":2}]`)
	defer func() { indexttsWeightsManifestRaw = old }()
	parent := filepath.Join(t.TempDir(), "下载 文件")
	root := filepath.Join(parent, "IndexTTS2")
	cfg := ServiceConfig{ServiceDir: "old", PythonPath: "invalid", ModelDir: "stale", Port: 18631}
	original := cfg
	draft := "\"" + parent + "\""
	write := func(rel string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("ok"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, part := range []string{"engine/indextts/infer_v2_5.py", "runtime/python.exe", "checkpoints/config.yaml", "checkpoints/hf_cache/nested"} {
		if applyPatch(&cfg, ServiceConfigPatch{PortableDir: &draft}, false) == nil || cfg != original {
			t.Fatal("partial installation accepted or config changed")
		}
		write(part)
	}
	if err := applyPatch(&cfg, ServiceConfigPatch{PortableDir: &draft}, false); err != nil {
		t.Fatal(err)
	}
	if cfg.ServiceDir != filepath.Join(root, "engine") || cfg.PythonPath != filepath.Join(root, "runtime", "python.exe") || cfg.ModelDir != filepath.Join(root, "checkpoints") || cfg.Port != 18631 {
		t.Fatal(cfg)
	}
	if !indexManagedComplete(cfg.ServiceDir, cfg.PythonPath, cfg.ModelDir) {
		t.Fatal("complete not recognized")
	}
	if err := os.Truncate(filepath.Join(cfg.ModelDir, "config.yaml"), 1); err != nil {
		t.Fatal(err)
	}
	if indexManagedComplete(cfg.ServiceDir, cfg.PythonPath, cfg.ModelDir) {
		t.Fatal("interrupted install treated as ready")
	}
}
func TestIndexShareURL(t *testing.T) {
	if indexShareURL() != "https://pan.baidu.com/s/1ze-qalwjQsorGo_CEKovzQ?pwd=kq2v" || validatedIndexShare(defaultIndexShareURL) == "" {
		t.Fatal("missing bundled IndexTTS 2.5 share URL")
	}
	for _, u := range []string{"", "https://pan.baidu.com.example/s/x", "file:///test", "https://example@pan.baidu.com/s/123", "http://pan.baidu.com/s/123"} {
		if validatedIndexShare(u) != "" {
			t.Fatal(u)
		}
	}
	const want = "https://pan.baidu.com/s/example?pwd=test"
	if validatedIndexShare("\ufeff"+want+"\r\n") != want {
		t.Fatal("valid link rejected")
	}
}
