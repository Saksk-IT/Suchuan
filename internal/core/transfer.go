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

func (a *Engine) attachFiles(d *clip.Item, r Record, remoteToken string, extended bool) *dest {
	// A locally generated directory per offer keeps cleanup independent of the
	// sender and of every previously pasted batch.
	d.CacheDir = filepath.Join(a.Cache, "sc-batch-"+token())
	ds := &dest{item: d, cached: map[int]string{}, dir: d.CacheDir, active: d.Allowed, reuse: extended && len(d.Files) > 1}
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
		ds.prepared = filepath.Dir(root)
		a.mu.Unlock()
	}
	d.Drop = func() ([]string, error) { return a.drop(ds) }
	d.Pull = func(i int) (string, error) {
		if i < 0 || i >= len(d.Files) || d.Files[i].Dir || !d.Allowed() {
			return "", lan.ErrState
		}
		path, err := a.download(ds, r, remoteToken, i, d.Files)
		return path, report(err)
	}
	return ds
}

func (a *Engine) PreparedDir() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.offer == nil {
		return ""
	}
	return a.offer.prepared
}

func (a *Engine) Preparing() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.offer != nil && a.offer.run != nil && a.offer.prepared == ""
}
func (a *Engine) CanPrepare() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.canPrepareLocked()
}
func (a *Engine) canPrepareLocked() bool {
	return a.offer != nil && a.offer.run == nil && a.offer.prepared == ""
}

// Notice returns the latest paste hint once, for a system notification.
func (a *Engine) Notice() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.notice
	a.notice = ""
	return s
}
func (a *Engine) noticeLocked(msg string) {
	a.notice = msg
	a.noteLocked(msg)
}

// A browser reads the clipboard on its UI thread. Windows marks a window as
// not responding after five seconds, so a longer transfer must not block it.
const pasteWait = 4 * time.Second

// One staging run serves 准备文件 and every program that asks for real paths.
// When publish is set, the verified paths replace the offer on the clipboard.
// late means that a paste gave up waiting, so the next one must not block.
type staging struct {
	done          chan struct{}
	paths         []string
	err           error
	publish, late bool
	seq           uint32
}

// PrepareFiles downloads the batch ahead of a paste. Explorer can use the lazy
// OLE stream, and smaller batches can go straight into a browser or a chat.
func (a *Engine) PrepareFiles() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.canPrepareLocked() {
		return false
	}
	a.publishLocked(a.stageLocked(a.offer))
	return true
}

func (a *Engine) publishLocked(s *staging) {
	if !s.publish {
		s.publish, s.seq = true, a.seq()
	}
}

func (a *Engine) stageLocked(ds *dest) *staging {
	if ds.run != nil {
		return ds.run
	}
	s := &staging{done: make(chan struct{})}
	ds.run = s
	a.work.Add(1)
	go func() {
		defer a.work.Add(-1)
		paths, err := clip.StageFiles(*ds.item)
		a.mu.Lock()
		s.paths, s.err = paths, err
		if err != nil {
			// Leave the offer in place so that the next paste can retry.
			ds.run = nil
			const failed = "准备失败，请确认连接和磁盘空间后重试"
			if a.offer == ds && s.late {
				a.noticeLocked(failed)
			} else if a.offer == ds && !errors.Is(err, clip.ErrSpace) {
				a.noteLocked(failed)
			}
		}
		publish := s.publish
		close(s.done)
		a.mu.Unlock()
		if err != nil {
			return
		}
		if publish {
			a.publish(ds, s)
		}
		ds.item.Prepared(paths[0])
	}()
	return s
}

func (a *Engine) publish(ds *dest, s *staging) {
	ready := *ds.item
	ready.Local = s.paths
	err := a.Board.Write(ready, s.seq)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.offer != ds {
		return
	}
	if err == nil {
		a.noticeLocked("文件已准备好，可直接粘贴，或打开文件夹拖入上传区")
	} else {
		a.noticeLocked("文件已准备好，可在传输记录中打开文件夹拖入目标应用")
	}
}

// drop answers a program that asked for real paths while pasting. A batch that
// takes longer keeps downloading and is published for the next paste.
func (a *Engine) drop(ds *dest) ([]string, error) {
	if !ds.item.Allowed() {
		return nil, lan.ErrState
	}
	a.mu.Lock()
	s := a.stageLocked(ds)
	wait := a.pasteWait
	if s.late {
		wait = 0
	}
	a.mu.Unlock()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-s.done:
	case <-timer.C:
		if a.giveUp(s) {
			return nil, lan.ErrState
		}
	}
	if s.err != nil {
		return nil, s.err
	}
	if !ds.item.Allowed() {
		return nil, lan.ErrState
	}
	return s.paths, nil
}

// giveUp hands an unfinished run over to the background, unless it finished
// at the last moment.
func (a *Engine) giveUp(s *staging) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	select {
	case <-s.done:
		return false
	default:
	}
	if !s.late {
		s.late = true
		a.publishLocked(s)
		a.noticeLocked("文件还在传输，准备好后会提示，请届时再粘贴一次")
	}
	return true
}
