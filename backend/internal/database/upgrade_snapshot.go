package database

import (
	"fmt"
	"gorm.io/gorm"
	"os"
	"path/filepath"
)

// Also cover manual installations and upgrades from the legacy helper.
func SnapshotBeforeUpgrade(db *gorm.DB) error {
	path, ok := sqliteMainDatabaseFile(db)
	if !ok {
		return nil
	}
	version, err := currentSchemaVersion(db)
	if err != nil {
		return err
	}
	if version >= CurrentSchemaVersion {
		return nil
	}
	var count int64
	if err = db.Raw("SELECT count(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'").Scan(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return nil
	}
	root := filepath.Join(filepath.Dir(path), "backups")
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(root, fmt.Sprintf("schema-%d-to-%d-", version, CurrentSchemaVersion))
	if err != nil {
		return err
	}
	return db.Exec("VACUUM INTO ?", filepath.Join(dir, "before.db")).Error
}
