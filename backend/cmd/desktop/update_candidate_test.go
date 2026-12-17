package main

import (
	"infinite-canvas/backend/internal/database"
	"os"
	"path/filepath"
	"testing"
)

func TestCineLoomUpgradeCandidate(t *testing.T) {
	root := t.TempDir()
	if betaWorkspace(betaWorkspace(root)) != filepath.Join(root, "cineloom-beta") {
		t.Fatal("beta data path changed")
	}
	dir := filepath.Join(root, "upgrade-test", "candidate-test")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(database.Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err = database.MigrateLocalSchema(db); err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("CREATE TABLE user_upgrade_fixture(k TEXT PRIMARY KEY, v TEXT); INSERT INTO user_upgrade_fixture VALUES ('voice','中文音色'),('model','local'),('project','canvas-123'); DELETE FROM local_schema_migrations WHERE version > 31").Error; err != nil {
		t.Fatal(err)
	}
	if err = database.SnapshotBeforeUpgrade(db); err != nil {
		t.Fatal(err)
	}
	backups, _ := filepath.Glob(filepath.Join(dir, "backups", "*", "before.db"))
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	conn, _ := db.DB()
	conn.Close()
	for i := 0; i < 2; i++ {
		if err = migrateCandidate(dir); err != nil {
			t.Fatal(err)
		}
	}
	db, err = database.Open(database.Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ = db.DB()
	defer conn.Close()
	var n int64
	if err = db.Table("user_upgrade_fixture").Where("v IN ?", []string{"中文音色", "local", "canvas-123"}).Count(&n).Error; err != nil || n != 3 {
		t.Fatal(n, err)
	}
	status, err := database.ReadSchemaStatus(db)
	if err != nil || !status.Ready {
		t.Fatal(status, err)
	}
}
