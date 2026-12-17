//go:build cgo

package desktopupdate

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/mattn/go-sqlite3"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

func sqliteURI(file, mode string) string {
	p := filepath.ToSlash(file)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p, RawQuery: "mode=" + mode + "&_busy_timeout=5000"}).String()
}

func copySQLite(src, dst string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	source, err := sql.Open("sqlite3", sqliteURI(src, "ro"))
	if err != nil {
		return err
	}
	defer source.Close()
	from, err := source.Conn(ctx)
	if err != nil {
		return err
	}
	defer from.Close()
	var result string
	if err = from.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("SQLite 完整性校验失败")
	}
	target, err := sql.Open("sqlite3", sqliteURI(dst, "rwc"))
	if err != nil {
		return err
	}
	defer target.Close()
	to, err := target.Conn(ctx)
	if err != nil {
		return err
	}
	defer to.Close()
	return from.Raw(func(s any) error {
		return to.Raw(func(d any) error {
			b, err := d.(*sqlite3.SQLiteConn).Backup("main", s.(*sqlite3.SQLiteConn), "main")
			if err != nil {
				return err
			}
			for {
				done, err := b.Step(512)
				if err != nil {
					_ = b.Finish()
					return err
				}
				if done {
					return b.Finish()
				}
				if ctx.Err() != nil {
					_ = b.Finish()
					return ctx.Err()
				}
				time.Sleep(time.Millisecond)
			}
		})
	})
}
