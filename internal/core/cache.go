package core

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"suchuan/internal/clip"
)

const reserveBytes = 1 << 30
const uploadGrace = 2 * time.Minute

func (a *Engine) CacheUsed() int64 { return a.cacheBytes.Load() }

func (a *Engine) scheduleClean() {
	select {
	case a.cleanup <- struct{}{}:
	default:
	}
}

func (a *Engine) cleanLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for !a.stopped.Load() {
		a.Clean(false)
		select {
		case <-ticker.C:
		case <-a.cleanup:
			// Collapse bursts of clipboard events into one disk scan.
			time.Sleep(10 * time.Second)
		}
	}
}

func (a *Engine) checkSpace(need int64) error {
	available, err := a.space(a.Cache)
	if err != nil {
		return err
	}
	if need < 0 || available < reserveBytes || uint64(need) > available-reserveBytes {
		return clip.ErrSpace
	}
	return nil
}

func (a *Engine) ensureSpace(need int64) error {
	if err := a.checkSpace(need); !errors.Is(err, clip.ErrSpace) {
		return err
	}
	a.clean(false, true)
	return a.checkSpace(need)
}

func (a *Engine) allocate(d *dest, need int64) error {
	if err := a.ensureSpace(need); err != nil {
		return err
	}
	if !d.active() {
		return clip.Invalid
	}
	if d.checked {
		return nil
	}
	if err := os.Mkdir(d.dir, 0700); err != nil {
		return err
	}
	d.checked = true
	return nil
}

type cacheFile struct {
	path string
	size int64
	when time.Time
	tree bool
}

func pasteTree(name string) bool {
	if s, ok := strings.CutPrefix(name, "sc-batch-"); ok && len(s) == 32 {
		_, err := hex.DecodeString(s)
		return err == nil
	}
	suffix, ok := strings.CutPrefix(name, "sc-paste-")
	return ok && suffix != "" && strings.Trim(suffix, "0123456789") == ""
}

func ownedFile(name string) bool {
	if s, ok := strings.CutPrefix(name, "sc-"); ok {
		stem, ext, _ := strings.Cut(s, ".")
		return stem != "" && strings.Trim(stem, "0123456789") == "" && (ext == "partial" || ext == "cache")
	}
	if s, ok := strings.CutPrefix(name, "图片_"); ok && len(s) == 28 && strings.HasSuffix(s, ".png") {
		_, e := time.Parse("20060102_150405", s[:15])
		_, e2 := hex.DecodeString(s[16:24])
		return s[15] == '_' && e == nil && e2 == nil
	}
	return false
}

func (a *Engine) Clean(force bool) int64 { return a.clean(force, false) }

func (a *Engine) clean(force, pressure bool) int64 {
	a.cacheLock.Lock()
	defer a.cacheLock.Unlock()
	cfg := a.Settings()
	list, err := os.ReadDir(a.Cache)
	if err != nil {
		return a.CacheUsed()
	}
	a.mu.Lock()
	for path, t := range a.retired {
		if time.Since(t) >= uploadGrace {
			delete(a.retired, path)
		}
	}
	a.mu.Unlock()
	var files []cacheFile
	var total int64
	for _, entry := range list {
		if entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := entry.Name()
		if entry.IsDir() && !pasteTree(name) || !entry.IsDir() && !ownedFile(name) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		item := cacheFile{filepath.Join(a.Cache, name), info.Size(), info.ModTime(), entry.IsDir()}
		if item.tree {
			item.size = 0
			err = filepath.WalkDir(item.path, func(_ string, v os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if v.Type()&os.ModeSymlink != 0 {
					return clip.Invalid
				}
				if v.Type().IsRegular() {
					f, e := v.Info()
					if e != nil {
						return e
					}
					item.size += f.Size()
					if f.ModTime().After(item.when) {
						item.when = f.ModTime()
					}
				}
				return nil
			})
		}
		total += item.size
		if err == nil {
			files = append(files, item)
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].when.Before(files[j].when) })
	for _, f := range files {
		a.mu.Lock()
		protect := f.path == a.activeImage || f.path == a.activeBatch || a.current != "" && a.activeBatch == "" && f.tree || a.inUse[f.path] > 0
		retired := a.retired[f.path]

		a.mu.Unlock()
		if protect {
			continue
		}
		age := time.Since(f.when)
		if !force && (age < uploadGrace || time.Since(retired) < uploadGrace) {
			continue
		}
		stalePartial := strings.HasSuffix(f.path, ".partial")
		if force || pressure || stalePartial || total > int64(cfg.CacheMB)<<20 || age > time.Duration(cfg.Days)*24*time.Hour {
			remove := os.Remove
			if f.tree {
				remove = os.RemoveAll
			}
			if remove(f.path) == nil {
				total -= f.size
			}
		}
	}
	a.cacheBytes.Store(total)
	return total
}

func (a *Engine) hold(path string) func() {
	a.mu.Lock()
	a.inUse[path]++
	a.mu.Unlock()
	return func() {
		a.mu.Lock()
		a.inUse[path]--
		if a.inUse[path] == 0 {
			delete(a.inUse, path)
		}
		a.mu.Unlock()
	}
}

func (a *Engine) retireLocked() {
	if a.activeBatch != "" {
		a.retired[a.activeBatch] = time.Now()
	}
	if a.activeImage != "" {
		a.retired[a.activeImage] = time.Now()
	}
	if a.activeBatch != "" || a.activeImage != "" {
		a.scheduleClean()
	}
	a.activeBatch = ""
	a.offer = nil
	a.prepared = ""
	a.preparing = false
}
