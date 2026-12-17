package desktopupdate

import (
	"context"
	"errors"
	"fmt"
	"infinite-canvas/backend/internal/runtimeinfo"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const workspaceFile = "open_ai_canvas.db"
const MigrationFlag = "--cineloom-migrate-candidate"

var errRecoveryRequired = errors.New("无法自动恢复数据库，已保留新旧程序及升级快照，请勿重复安装")

// The old app has exited. Only the new executable knows the target migrations.
// Run those against an isolated copy before committing any change to live data.
func protectedRelaunch(req HelperRequest) error {
	if req.DataDir == "" || !req.ProtectWorkspace {
		return relaunchInstall(req)
	}
	live := filepath.Join(req.DataDir, workspaceFile)
	if info, err := os.Lstat(live); err != nil || !info.Mode().IsRegular() {
		return errors.New("未找到可备份的工作区数据库")
	}
	lock, err := runtimeinfo.LockWorkspace(req.DataDir)
	if err != nil {
		return errors.Join(errRecoveryRequired, err)
	}
	defer lock.Close()
	return migrateAndLaunch(live, func(dir string) error {
		exe := req.TargetPath
		if strings.HasPrefix(req.Platform, "darwin") {
			exe = filepath.Join(exe, "Contents", "MacOS", "CineLoom")
		}
		if req.Platform == "linux-amd64" {
			exe = filepath.Join(exe, "BeefTV")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, MigrationFlag, dir, req.TargetVersion)
		cmd.Dir = filepath.Dir(exe)
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("新版数据库迁移预检失败: %w", err)
		}
		return nil
	}, func() error {
		if err := lock.Close(); err != nil {
			return err
		}
		return relaunchInstall(req)
	}, func() error {
		l, err := runtimeinfo.LockWorkspace(req.DataDir)
		if err == nil {
			lock = l
		}
		return err
	}, func() { _ = lock.Close() })
}

func migrateAndLaunch(live string, migrate func(string) error, launch, relock func() error, unlock func()) error {
	root := filepath.Join(filepath.Dir(live), "backups")
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(root, "upgrade-"+time.Now().UTC().Format("20060102T150405Z")+"-")
	if err != nil {
		return err
	}
	snapshot := filepath.Join(dir, workspaceFile)
	if err = copySQLite(live, snapshot); err != nil {
		return fmt.Errorf("升级快照创建失败: %w", err)
	}
	work, err := os.MkdirTemp(dir, "candidate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	candidate := filepath.Join(work, workspaceFile)
	if err = copyFile(snapshot, candidate); err != nil {
		return err
	}
	if err = migrate(work); err != nil {
		return err
	}
	// SQLite's backup API commits on completion; failed copies roll back.
	if err = copySQLite(candidate, live); err != nil {
		return fmt.Errorf("迁移结果写入失败: %w", err)
	}
	if err = launch(); err == nil {
		return nil
	}
	if lockErr := relock(); lockErr != nil {
		return errors.Join(errRecoveryRequired, lockErr)
	}
	defer unlock()
	if restoreErr := copySQLite(snapshot, live); restoreErr != nil {
		return errors.Join(errRecoveryRequired, restoreErr)
	}
	return err
}
