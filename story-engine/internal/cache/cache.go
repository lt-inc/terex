// Package cache keeps the on-disk caches (Commons pictures, narration) under a size limit. The work
// directory is an emptyDir with a size limit: an unbounded cache would get the pod evicted.
package cache

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Touch marks a cached file as just used, so pruning removes it last.
func Touch(path string) {
	now := time.Now()
	_ = os.Chtimes(path, now, now)
}

// Prune deletes the least recently used files of dirs (by modification time, which Touch refreshes)
// until their total size is at most maxBytes. It returns the bytes kept and freed.
func Prune(maxBytes int64, dirs ...string) (kept, freed int64, err error) {
	type file struct {
		path string
		size int64
		mod  time.Time
	}
	var files []file
	for _, dir := range dirs {
		werr := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if d.IsDir() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil // removed meanwhile
			}
			files = append(files, file{p, info.Size(), info.ModTime()})
			kept += info.Size()
			return nil
		})
		if werr != nil {
			return kept, freed, werr
		}
	}
	sort.Slice(files, func(a, b int) bool { return files[a].mod.Before(files[b].mod) })
	for _, f := range files {
		if kept <= maxBytes {
			break
		}
		if err := os.Remove(f.path); err != nil && !os.IsNotExist(err) {
			return kept, freed, err
		}
		kept -= f.size
		freed += f.size
	}
	return kept, freed, nil
}
