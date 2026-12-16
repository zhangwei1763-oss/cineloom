package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type CacheReview struct {
	Count  int    `json:"count"`
	Bytes  int64  `json:"bytes"`
	Digest string `json:"digest"`
}

func (a *DesktopApp) ReviewCache(kind, confirmedDigest string) (CacheReview, error) {
	if !a.migrationMu.TryLock() {
		return CacheReview{}, errors.New("正在迁移或清理，请稍后再试")
	}
	defer a.migrationMu.Unlock()
	a.mu.RLock()
	dir, closing := a.dataDir, a.closing
	a.mu.RUnlock()
	rt := a.runtime()
	if closing || rt == nil || dir == "" {
		return CacheReview{}, errors.New("工作区尚未就绪")
	}
	return reviewCache(dir, kind, confirmedDigest, time.Now(), rt.CheckCacheIdle)
}
func reviewCache(dir, kind, confirmed string, now time.Time, idle func() error) (CacheReview, error) {
	var report CacheReview
	sub := map[string]string{"preview": "previews", "temporary": "tmp"}[kind]
	if sub == "" {
		return report, errors.New("未知清理分类")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return report, err
	}
	defer root.Close()
	for _, name := range []string{"cache", filepath.Join("cache", sub)} {
		st, e := root.Lstat(name)
		if os.IsNotExist(e) {
			return report, nil
		}
		if e != nil || !st.IsDir() {
			return report, errors.New("缓存目录异常，已跳过")
		}
	}
	cache, err := root.OpenRoot(filepath.Join("cache", sub))
	if err != nil {
		return report, err
	}
	defer cache.Close()
	type entry struct {
		name string
		info fs.FileInfo
	}
	var items []entry
	hash := sha256.New()
	err = fs.WalkDir(cache.FS(), ".", func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if !d.Type().IsRegular() {
			return nil
		}
		name := d.Name()
		match := strings.HasPrefix(name, "reference-generation-")
		if kind == "preview" {
			match = strings.HasPrefix(name, "preview-") || strings.HasPrefix(name, "poster-") || strings.HasPrefix(name, ".preview-")
		}
		if !match {
			return nil
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() || now.Sub(info.ModTime()) < 24*time.Hour {
			return nil
		}
		fmt.Fprintf(hash, "%q:%d:%d\n", path, info.Size(), info.ModTime().UnixNano())
		report.Count++
		report.Bytes += info.Size()
		items = append(items, entry{filepath.FromSlash(path), info})
		return nil
	})
	if err != nil {
		return CacheReview{}, err
	}
	report.Digest = hex.EncodeToString(hash.Sum(nil))
	if confirmed == "" {
		return report, nil
	}
	if confirmed != report.Digest {
		return CacheReview{}, errors.New("缓存已变化，请重新扫描")
	}
	if err = idle(); err != nil {
		return CacheReview{}, err
	}
	for i, item := range items {
		if i > 0 && i%50 == 0 {
			if err = idle(); err != nil {
				return CacheReview{}, err
			}
		}
		st, e := cache.Lstat(item.name)
		if e != nil || !os.SameFile(st, item.info) || !st.ModTime().Equal(item.info.ModTime()) || st.Size() != item.info.Size() {
			return CacheReview{}, errors.New("缓存已变化，已停止，请重新扫描")
		}
		if err = cache.Remove(item.name); err != nil {
			return CacheReview{}, errors.New("部分文件正在使用，请重新扫描")
		}
	}
	return report, nil
}
