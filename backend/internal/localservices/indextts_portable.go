package localservices

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const defaultIndexShareURL = "https://pan.baidu.com/s/1ze-qalwjQsorGo_CEKovzQ?pwd=kq2v"

// Distribution maintainers may place one Baidu share URL beside CineLoom.exe.
// Do not accept arbitrary hosts, local files, userinfo, or competing schemes.
func indexShareURL() string {
	exe, err := os.Executable()
	if err != nil {
		return defaultIndexShareURL
	}
	path := filepath.Join(filepath.Dir(exe), "IndexTTS2-download.txt")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return defaultIndexShareURL
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return validatedIndexShare(string(data))
}
func validatedIndexShare(raw string) string {
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "pan.baidu.com" || u.User != nil || (!strings.HasPrefix(u.Path, "/s/") && u.Path != "/share/init") {
		return ""
	}
	return raw
}

func configurePortableIndex(dst *ServiceConfig, raw string) error {
	root := filepath.Clean(strings.Trim(strings.TrimSpace(raw), "\""))
	if !filepath.IsAbs(root) || !isDir(root) {
		return errors.New("请填入已解压的 IndexTTS2 文件夹绝对路径，不要选择 ZIP 文件")
	}
	if !isDir(filepath.Join(root, "engine")) && isDir(filepath.Join(root, "IndexTTS2", "engine")) {
		root = filepath.Join(root, "IndexTTS2")
	}
	engine := filepath.Join(root, "engine")
	python := filepath.Join(root, "runtime", "python.exe")
	weights := filepath.Join(root, "checkpoints")
	for _, path := range []string{filepath.Join(engine, "indextts", "infer_v2_5.py"), python} {
		if !isFile(path) {
			return fmt.Errorf("整合包缺少 %s，请检查解压目录", path)
		}
	}
	_, files, err := loadIndexTTSManifests()
	if err != nil {
		return err
	}
	for _, file := range files {
		if strings.HasPrefix(file.Path, "qwen0.6bemo4-merge/") {
			continue
		}
		st, e := os.Stat(filepath.Join(weights, file.Path))
		if e != nil || !st.Mode().IsRegular() || st.Size() != file.Size {
			return fmt.Errorf("权重文件缺失或大小不符：checkpoints/%s，请重新核对整合包", file.Path)
		}
	}
	dst.ServiceDir, dst.PythonPath, dst.ModelDir = engine, python, weights
	return nil
}

func indexManagedComplete(engine, python, weights string) bool {
	if !isFile(filepath.Join(engine, "indextts", "infer_v2_5.py")) || !isFile(python) {
		return false
	}
	_, files, err := loadIndexTTSManifests()
	if err != nil {
		return false
	}
	for _, f := range files {
		if strings.HasPrefix(f.Path, "qwen0.6bemo4-merge/") {
			continue
		}
		info, e := os.Stat(filepath.Join(weights, f.Path))
		if e != nil || !info.Mode().IsRegular() || info.Size() != f.Size {
			return false
		}
	}
	return true
}
