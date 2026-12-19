package core

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"time"

	"suchuan/internal/clip"
	"suchuan/internal/lan"
)

// A peer may request the same index several times or out of order. Count
// each file just once, without re-scanning the whole batch on every pull.
type progress struct {
	done  map[int]bool
	count int
	bytes int64
}

func (a *Engine) part(r Record, files []clip.Entry, i int) bool {
	a.mu.Lock()
	if a.finished == nil {
		a.finished = map[string]*progress{}
	}
	s := a.finished[r.Key]
	if s == nil {
		s = &progress{done: make(map[int]bool)}
		for _, f := range files {
			if !f.Dir {
				s.count++
			}
		}
		a.finished[r.Key] = s
	}
	if !s.done[i] {
		s.done[i] = true
		s.bytes += files[i].Size
	}
	all, n := len(s.done) == s.count, s.bytes
	if !a.currentLocked(r.Key) {
		delete(a.finished, r.Key)
	}
	a.mu.Unlock()
	if all {
		a.status(r, "已传完", n)
	} else {
		a.status(r, "部分完成", n)
	}
	return all
}

func (a *Engine) provide(p lan.Peer, f lan.Frame, c net.Conn) {
	for {
		if !a.provideOne(p, f, c) || !f.Extended {
			return
		}
		c.SetDeadline(time.Now().Add(5 * time.Second))
		next, err := lan.Read(c, 512)
		if err != nil || next.Op != "pull" || next.Token != f.Token || !next.Extended {
			return
		}
		f = next
	}
}

func (a *Engine) pullConnection(d *dest, id string, f lan.Frame) (net.Conn, error) {
	if c := d.conn; c != nil {
		d.conn = nil
		if d.idle.Stop() && time.Since(d.last) < 2500*time.Millisecond {
			c.SetDeadline(time.Now().Add(15 * time.Second))
			if lan.Write(c, f) == nil {
				return c, nil
			}
		}
		c.Close()
	}
	return a.Node.Open(context.Background(), id, f)
}

func (a *Engine) attachFiles(d *clip.Item, r Record, remoteToken string, extended bool) {
	// A locally generated directory per offer keeps cleanup independent of the
	// sender and of every previously pasted batch.
	d.CacheDir = filepath.Join(a.Cache, "sc-batch-"+token())
	ds := &dest{cached: map[int]string{}, dir: d.CacheDir, active: d.Allowed, reuse: extended && len(d.Files) > 1}
	report := func(err error) error {
		if errors.Is(err, clip.ErrSpace) {
			a.Log(clip.ErrSpace.Error())
			a.status(r, "空间不足", 0)
		}
		return err
	}
	d.Hold = func() func() { return a.hold(d.CacheDir) }
	d.Prime = func() error {
		ds.mu.Lock()
		defer ds.mu.Unlock()
		if !d.Allowed() {
			return lan.ErrState
		}
		needed := r.Size
		for i, path := range ds.cached {
			if info, err := os.Stat(path); err == nil && info.Size() == d.Files[i].Size {
				needed -= d.Files[i].Size
			} else {
				delete(ds.cached, i)
			}
		}
		return report(a.allocate(ds, needed))
	}
	d.Staged = func(i int, path string) { ds.mu.Lock(); ds.cached[i] = path; ds.mu.Unlock() }
	d.Prepared = func(root string) {
		if !d.Allowed() {
			return
		}
		a.mu.Lock()
		if a.current == r.Key && a.activeBatch == d.CacheDir {
			a.prepared = filepath.Dir(root)
		}
		a.mu.Unlock()
	}
	d.Pull = func(i int) (string, error) {
		if i < 0 || i >= len(d.Files) || d.Files[i].Dir || !d.Allowed() {
			return "", lan.ErrState
		}
		path, err := a.download(ds, r, remoteToken, i, d.Files)
		return path, report(err)
	}
}

func (a *Engine) PreparedDir() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prepared
}

func (a *Engine) Preparing() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.preparing }
func (a *Engine) CanPrepare() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.offer != nil && a.prepared == "" && !a.preparing
}

// Windows Explorer can use the lazy OLE stream. Chat and browser clients
// often need CF_HDROP. Download only after the user requests preparation.
func (a *Engine) PrepareFiles() bool {
	a.mu.Lock()
	d := a.offer
	if d == nil || a.prepared != "" || a.preparing {
		a.mu.Unlock()
		return false
	}
	a.preparing = true
	seq := a.seq()
	a.work.Add(1)
	a.mu.Unlock()
	go func() {
		defer a.work.Add(-1)
		paths, err := clip.StageFiles(*d)
		if err == nil && d.Allowed() {
			ready := *d
			ready.Local = paths
			err = a.Board.Write(ready, seq)
			d.Prepared(paths[0])
			if err == nil {
				a.Log("文件已准备好，可直接粘贴，或打开文件夹拖入上传区")
			} else {
				a.Log("文件已准备好，可打开文件夹拖入目标应用")
				err = nil
			}
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.offer == d {
			a.preparing = false
			if err != nil && !errors.Is(err, clip.ErrSpace) {
				a.noteLocked("准备失败，请确认连接和磁盘空间后重试")
			}
		}
	}()
	return true
}
