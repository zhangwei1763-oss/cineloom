package main

import (
	"errors"
	"infinite-canvas/backend/internal/database"
	"os"
	"path/filepath"
	"strings"
)

func migrateCandidate(dir string) error {
	if !filepath.IsAbs(dir) || !strings.HasPrefix(filepath.Base(dir), "candidate-") || !strings.HasPrefix(filepath.Base(filepath.Dir(dir)), "upgrade-") {
		return errors.New("升级预检目录无效")
	}
	if fi, err := os.Lstat(filepath.Join(dir, "open_ai_canvas.db")); err != nil || !fi.Mode().IsRegular() {
		return errors.New("缺少升级预检数据库")
	}
	db, err := database.Open(database.Config{Driver: "sqlite", DataDir: dir})
	if err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	if err = database.ConfigurePool(db); err != nil {
		return err
	}
	if err = database.MigrateLocalSchema(db); err != nil {
		return err
	}
	return database.RequireLocalSchema(db)
}
