package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"errors"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	firstCloseHideMarkerName   = ".close-to-tray-notified"
	trayCheckUpdateEventName   = "desktop:tray-check-update"
	trayInstallUpdateEventName = "desktop:tray-install-update"
)

func (a *DesktopApp) markExplicitQuit() {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.explicitQuit = true
	a.mu.Unlock()
}

func (a *DesktopApp) isExplicitQuit() bool {
	if a == nil {
		return false
	}
	a.mu.RLock()
	explicit := a.explicitQuit
	a.mu.RUnlock()
	return explicit
}

func (a *DesktopApp) requestExplicitQuit() {
	if a == nil {
		return
	}
	a.markExplicitQuit()
	a.mu.RLock()
	ctx := a.wailsCtx
	quitFn := a.quitWindowFn
	a.mu.RUnlock()
	if quitFn != nil {
		quitFn(ctx)
		return
	}
	if ctx != nil && ctx.Value("frontend") != nil {
		wailsruntime.Quit(ctx)
	}
}

func (a *DesktopApp) BackgroundOnClose() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.dataDir == "" {
		return false
	}
	info, err := os.Lstat(filepath.Join(a.dataDir, ".cineloom-quit-on-close"))
	return !(err == nil && info.Mode().IsRegular())
}
func (a *DesktopApp) SetBackgroundOnClose(on bool) error {
	if !a.migrationMu.TryLock() {
		return errors.New("工作区正在迁移")
	}
	defer a.migrationMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.dataDir == "" || a.closing {
		return errors.New("工作区未就绪")
	}
	quitPath := filepath.Join(a.dataDir, ".cineloom-quit-on-close")
	legacyPath := filepath.Join(a.dataDir, ".cineloom-background-close")
	_ = os.Remove(legacyPath)
	if on {
		err := os.Remove(quitPath)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	f, err := os.OpenFile(quitPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		if st, e := os.Lstat(quitPath); e == nil && st.Mode().IsRegular() {
			return nil
		}
	}
	if err != nil {
		return err
	}
	return f.Close()
}
func (a *DesktopApp) shouldMinimizeOnClose() bool {
	return a != nil && !a.isExplicitQuit() && a.BackgroundOnClose()
}

func (a *DesktopApp) claimFirstCloseHideNotice() bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	if a.firstHideNotified {
		a.mu.Unlock()
		return false
	}
	dataDir := strings.TrimSpace(a.dataDir)
	a.firstHideNotified = true
	a.mu.Unlock()

	if dataDir == "" {
		return true
	}
	markerPath := filepath.Join(filepath.Clean(dataDir), firstCloseHideMarkerName)
	file, err := os.OpenFile(markerPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		// Already notified in an earlier run (or non-writable dir).
		return false
	}
	_, _ = file.WriteString("1\n")
	_ = file.Close()
	return true
}

func (a *DesktopApp) beforeClose(ctx context.Context) bool {
	if !a.shouldMinimizeOnClose() {
		return false
	}
	a.mu.RLock()
	hideFn := a.hideWindowFn
	a.mu.RUnlock()
	if hideFn != nil {
		firstTime := a.claimFirstCloseHideNotice()
		hideFn(ctx, firstTime)
		return true
	}
	firstTime := false
	if platformShowsFirstCloseNotice() {
		firstTime = a.claimFirstCloseHideNotice()
	}
	a.hideMainWindowToBackground(ctx, firstTime)
	return true
}
