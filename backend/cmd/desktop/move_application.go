package main

import (
	"context"
	"errors"
	"infinite-canvas/backend/internal/buildinfo"
	"infinite-canvas/backend/internal/desktopupdate"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// Never delete the original, launch a second workspace, or overwrite an existing installation.
func (a *DesktopApp) MoveToApplications() (string, error) {
	if runtime.GOOS != "darwin" {
		return "", errors.New("仅支持 macOS")
	}
	if _, err := a.dialogContext(); err != nil {
		return "", errors.New("应用尚未就绪")
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	t, err := desktopupdate.LocateTarget(exe)
	if err != nil || !desktopupdate.IsTranslocated(t) {
		return "", errors.New("当前应用不在 macOS 只读隔离目录")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	root := filepath.Join(home, "Applications")
	if desktopupdate.IsBeta(buildinfo.Current().Version) {
		root = filepath.Join(root, "CineLoom Beta")
	}
	if err = os.MkdirAll(root, 0755); err != nil {
		return "", errors.New("无法创建个人应用程序目录")
	}
	dest := filepath.Join(root, "CineLoom.app")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	note := "已复制应用，原件保留。"
	if fi, statErr := os.Lstat(dest); os.IsNotExist(statErr) {
		tmp, err := os.MkdirTemp(root, ".cineloom-copy-")
		if err != nil {
			return "", errors.New("个人应用程序目录不可写")
		}
		defer os.RemoveAll(tmp)
		bundle := filepath.Join(tmp, "CineLoom.app")
		if exec.CommandContext(ctx, "/usr/bin/ditto", t.Path, bundle).Run() != nil {
			return "", errors.New("复制失败，请检查磁盘空间和文件权限")
		}
		if exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", bundle).Run() != nil {
			return "", errors.New("副本签名校验失败，未安装")
		}
		if err = os.Rename(bundle, dest); err != nil {
			return "", errors.New("无法放入应用程序目录，请检查已有同名应用")
		}
	} else if statErr != nil || !fi.IsDir() {
		return "", errors.New("目标位置存在同名文件或无法访问，请手动检查")
	} else {
		note = "个人应用程序目录已有同名应用，未覆盖。请先核对版本。"
	}
	if exec.CommandContext(ctx, "/usr/bin/open", "-R", dest).Run() != nil {
		return note + "请保存项目并完全退出，再打开 " + dest, nil
	}
	return note + "请保存项目，按 ⌘Q 完全退出，然后双击 Finder 刚选中的应用。", nil
}
