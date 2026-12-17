//go:build cgo

package desktopupdate

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceUpgradeWAL(t *testing.T) {
	for _, mode := range []string{"success", "migration", "launch", "locked"} {
		t.Run(mode, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "中文 工作区")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			live := filepath.Join(dir, workspaceFile)
			d, err := sql.Open("sqlite3", live)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			if _, err = d.Exec("PRAGMA journal_mode=WAL; CREATE TABLE user_config(value TEXT); INSERT INTO user_config VALUES('unchanged')"); err != nil {
				t.Fatal(err)
			}
			fail := errors.New("simulated")
			err = migrateAndLaunch(live, func(dir string) error {
				c, err := sql.Open("sqlite3", filepath.Join(dir, workspaceFile))
				if err != nil {
					return err
				}
				defer c.Close()
				if _, err = c.Exec("ALTER TABLE user_config ADD COLUMN extra TEXT"); err != nil {
					return err
				}
				if mode == "migration" {
					return fail
				}
				return nil
			}, func() error {
				if mode != "success" {
					return fail
				}
				return nil
			}, func() error {
				if mode == "locked" {
					return fail
				}
				return nil
			}, func() {})
			if (mode == "success") != (err == nil) {
				t.Fatalf("unexpected: %v", err)
			}
			if mode == "locked" && !errors.Is(err, errRecoveryRequired) {
				t.Fatal(err)
			}
			var value string
			var count int
			if err = d.QueryRow("SELECT value FROM user_config").Scan(&value); err != nil || value != "unchanged" {
				t.Fatal(err, value)
			}
			if err = d.QueryRow("SELECT count(*) FROM pragma_table_info('user_config')").Scan(&count); err != nil {
				t.Fatal(err)
			}
			if (count == 2) != (mode == "success" || mode == "locked") {
				t.Fatal(count)
			}
			paths, _ := filepath.Glob(filepath.Join(dir, "backups", "upgrade-*", workspaceFile))
			if len(paths) != 1 {
				t.Fatal(paths)
			}
		})
	}
}
