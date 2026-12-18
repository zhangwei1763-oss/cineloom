package desktopupdate

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const TranslocationNotice = "macOS 正在从只读隔离目录运行，请移至应用程序目录后重新打开。"

func IsTranslocated(t Target) bool {
	return strings.HasPrefix(t.Platform, "darwin-") && strings.Contains(filepath.ToSlash(t.Path), "/AppTranslocation/")
}

func (e *Engine) checkInstallDirectory() error {
	t, err := e.locate()
	if err != nil {
		return errors.New("无法定位当前安装目录，请从安装后的应用检查更新。")
	}
	if IsTranslocated(t) {
		return errors.New(TranslocationNotice)
	}
	dir, err := os.MkdirTemp(filepath.Dir(t.Path), ".cineloom-write-test-")
	if err != nil {
		return errors.New(publicInstallError(wrapPrepError(prepStepStage, err)))
	}
	if err = os.Remove(dir); err != nil {
		return errors.New("安装目录无法删除临时文件，请检查写入权限。")
	}
	return nil
}

func (e *Engine) acceptArchive(staged *stagedUpdate) {
	e.mu.Lock()
	e.staged = staged
	e.mu.Unlock()
	e.set(func(s *UpdateState) {
		s.Status = StatusReady
		s.LatestVersion = staged.version
		s.ReleaseNotes = staged.notes
		s.DownloadedBytes = staged.artifact.Size
		s.TotalBytes = staged.artifact.Size
		s.Reconnecting = false
		s.Error = ""
	})
}

var stagePattern = regexp.MustCompile("^(v[0-9]+[.][0-9]+[.][0-9]+(-beta[.][1-9][0-9]*)?)-[0-9]+$")

// Only direct, updater-owned stage folders; never traverse links, downloads or backups.
func (e *Engine) archiveDirs(match func(string) bool) []string {
	root, err := e.updatesRoot()
	if err != nil {
		return nil
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, entry := range entries {
		m := stagePattern.FindStringSubmatch(entry.Name())
		if entry.IsDir() && m != nil && match(m[1]) {
			dirs = append(dirs, filepath.Join(root, entry.Name()))
		}
	}
	return dirs
}

func cachedMatch(ctx context.Context, path string, a PlatformArtifact) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != a.Size {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(contextReader{ctx, f}, a.Size+1))
	return err == nil && n == a.Size && strings.EqualFold(fmt.Sprintf("%x", h.Sum(nil)), a.SHA256)
}

func (e *Engine) findCached(ctx context.Context, v *verifiedUpdate, delta DeltaArtifact, target Target, useDelta bool) *stagedUpdate {
	dirs := e.archiveDirs(func(version string) bool { return version == v.payload.Version })
	for _, isDelta := range []bool{false, true} {
		name, a := "update.zip", v.artifact
		if isDelta {
			if !useDelta {
				break
			}
			name, a = "update.delta.zip", delta.ToPlatformArtifact()
		}
		for _, dir := range dirs {
			if ctx.Err() != nil {
				return nil
			}
			path := filepath.Join(dir, name)
			if !cachedMatch(ctx, path, a) {
				continue
			}
			if isDelta && verifyDeltaAgainstTarget(ctx, path, target.Path, v.platform, e.currentVersion, v.payload.Version) != nil {
				continue
			}
			return &stagedUpdate{version: v.payload.Version, notes: v.payload.Notes, archive: path, platform: v.platform, artifact: a, isDelta: isDelta}
		}
	}
	return nil
}

// After successful hydration, only remove known files at or below the installed version.
func (e *Engine) cleanInstalledArchives() {
	if _, _, err := releaseVersion(e.currentVersion); err != nil {
		return
	}
	for _, dir := range e.archiveDirs(func(version string) bool {
		order, err := compareStable(version, e.currentVersion)
		return err == nil && order <= 0
	}) {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) == 0 {
			continue
		}
		safe := true
		for _, file := range entries {
			if !file.Type().IsRegular() || (file.Name() != "update.zip" && file.Name() != "update.delta.zip") {
				safe = false
				break
			}
		}
		if !safe {
			continue
		}
		for _, file := range entries {
			_ = os.Remove(filepath.Join(dir, file.Name()))
		}
		_ = os.Remove(dir)
	}
}
