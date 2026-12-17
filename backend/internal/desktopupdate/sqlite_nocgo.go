//go:build !cgo

package desktopupdate

import "errors"

func copySQLite(src, dst string) error {
	return errors.New("此构建不支持 SQLite 一致性快照，已中止升级")
}
