package core

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"suchuan/internal/clip"
	"suchuan/internal/lan"
	"sync"
	"testing"
	"time"
)

type memoryBoard struct {
	mu   sync.Mutex
	data clip.Item
	n    int
}

func (b *memoryBoard) Write(x clip.Item, _ uint32) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = x
	b.n++
	return nil
}
func (b *memoryBoard) get() (clip.Item, int) { b.mu.Lock(); defer b.mu.Unlock(); return b.data, b.n }
func (b *memoryBoard) Busy() bool            { return false }
func (b *memoryBoard) Close()                {}
func wait(t *testing.T, until func() bool) {
	t.Helper()
	for range 500 {
		if until() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}
func paired(t *testing.T) (*Engine, *Engine, *memoryBoard, *memoryBoard) {
	a, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	b, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	ma, mb := &memoryBoard{}, &memoryBoard{}
	a.Board = ma
	b.Board = mb
	for _, x := range []*Engine{a, b} {
		x.seq = func() uint32 { return 0 }
		if e = x.Node.Listen("127.0.0.1:0"); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(x.Stop)
	}
	ch := make(chan error, 1)
	go func() { ch <- a.Node.Pair(b.Node.Address, b.Node.ID) }()
	wait(t, func() bool { return a.Node.Question() != nil && b.Node.Question() != nil })
	code := a.Node.Question().Code
	a.Node.Confirm(code, true)
	b.Node.Confirm(code, true)
	if e = <-ch; e != nil {
		t.Fatal(e)
	}
	wait(t, func() bool { return len(b.Node.List(false)) == 1 })
	return a, b, ma, mb
}
func TestTransfer(t *testing.T) {
	a, b, ma, mb := paired(t)
	for i := 0; i < 30; i++ {
		from, to := a, mb
		if i%2 != 0 {
			from, to = b, ma
		}
		source := []byte(strings.Repeat("往返测试", i+1))
		_, count := to.get()
		from.Copied(clip.Item{Kind: clip.Text, Bytes: source}, 0, nil)
		wait(t, func() bool { d, n := to.get(); return n == count+1 && bytes.Equal(d.Bytes, source) })
	}
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 200, 100)))
	a.Copied(clip.Item{Kind: clip.Picture, Bytes: buf.Bytes()}, 0, nil)
	wait(t, func() bool { x, _ := mb.get(); return x.Kind == clip.Picture })
	x, n := mb.get()
	read, err := os.ReadFile(x.PNGPath)
	if err != nil || !bytes.Equal(read, buf.Bytes()) {
		t.Fatal("PNG not available", err)
	}
	p := b.Settings()
	p.Paused = true
	b.Set(p)
	a.Copied(clip.Item{Kind: clip.Text, Bytes: []byte("不发送")}, 0, nil)
	wait(t, func() bool { return a.work.Load() == 0 })
	if _, k := mb.get(); k != n {
		t.Fatal("paused")
	}
	p.Paused = false
	b.Set(p)
	root := t.TempDir()
	payload := bytes.Repeat([]byte("content"), 1<<20)
	src := filepath.Join(root, "文件.bin")
	os.WriteFile(src, payload, 0600)
	second := filepath.Join(root, "子目录")
	os.Mkdir(second, 0700)
	os.WriteFile(filepath.Join(second, "b"), []byte("two"), 0600)
	d, e := clip.Collect([]string{root})
	if e != nil {
		t.Fatal(e)
	}
	a.Copied(d, 0, nil)
	wait(t, func() bool { x, _ := mb.get(); return x.Kind == clip.Files })
	y, _ := mb.get()
	if y.Pull == nil || len(y.Files) != 4 {
		t.Fatal("manifest")
	}
	if n := b.Clean(false); n > int64(buf.Len()) {
		t.Fatal("body transferred before paste")
	}
	wait(t, func() bool { return a.work.Load() == 0 && b.work.Load() == 0 })
	if a.LockForUpdate() || b.LockForUpdate() {
		t.Fatal("pending paste must block update")
	}
	var first int
	parts := 0
	for i, entry := range y.Files {
		if entry.Dir {
			continue
		}
		path, e := y.Pull(i)
		if e != nil {
			t.Fatal(e)
		}
		parts++
		if parts == 1 && (!a.Busy() || !b.Busy()) {
			t.Fatal("partial folder must block update")
		}
		content, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if entry.Size > 3 {
			first = i
			if !bytes.Equal(content, payload) {
				t.Fatal("contents")
			}
		}
	}
	// Pull can return before the sender processes the final acknowledgement
	// and closes the source file. Windows refuses to delete the open file.
	wait(t, func() bool { rows, _ := a.Snapshot(); return rows[0].Status == "已传完" })
	wait(t, func() bool { return !a.Busy() && !b.Busy() })
	if err := os.Remove(src); err != nil {
		t.Fatal("remove transfer source", err)
	}
	if _, err = y.Pull(first); err != nil {
		t.Fatal("cache missed")
	}
	if !a.LockForUpdate() || !b.LockForUpdate() {
		t.Fatal("completed transfer blocking upgrade")
	}
	a.Unlock()
	b.Unlock()
	a.Copied(d, 0, nil)
	wait(t, func() bool { _, k := mb.get(); return k > n+1 })
	y, _ = mb.get()
	if _, e = y.Pull(first); e == nil {
		t.Fatal("missing source")
	}
	rows, logs := b.Snapshot()
	for _, v := range logs {
		if strings.Contains(v.Message, "往返测试") || strings.Contains(v.Message, root) {
			t.Fatal("sensitive log")
		}
	}
	if len(rows) < 15 {
		t.Fatal("missing activity")
	}
}

func TestStalePictureBehindNewText(t *testing.T) {
	a, b, _, mb := paired(t)
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 250, 250)))
	session := token()
	begin := func(kind string, order uint64, n int) lan.Frame {
		m, _ := json.Marshal(manifest{Kind: kind, Session: session, Order: order})
		return lan.Frame{Op: "offer", Data: m, Token: token(), Size: int64(n)}
	}
	slow, e := a.Node.Open(context.Background(), b.Node.ID, begin(clip.Picture, 1, buf.Len()))
	if e != nil {
		t.Fatal(e)
	}
	defer slow.Close()
	wait(t, func() bool { return b.epoch.Load() > 0 })
	text := []byte("应当保留的新内容")
	fast, e := a.Node.Open(context.Background(), b.Node.ID, begin(clip.Text, 2, len(text)))
	if e != nil {
		t.Fatal(e)
	}
	defer fast.Close()
	fast.Write(text)
	if r, e := lan.Read(fast, 256); e != nil || r.Op != "ack" {
		t.Fatal("new text", r, e)
	}
	slow.Write(buf.Bytes())
	if r, e := lan.Read(slow, 256); e == nil && r.Op == "ack" {
		t.Fatal("late image accepted")
	}
	wait(t, func() bool { return b.work.Load() == 0 })
	item, n := mb.get()
	if n != 1 || !bytes.Equal(item.Bytes, text) {
		t.Fatal("late image overwrote text")
	}
	if b.Clean(false) != 0 {
		t.Fatal("stale PNG in cache")
	}
}

func TestThreeNodesOnDemand(t *testing.T) {
	a, b, _, mb := paired(t)
	c, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	mc := &memoryBoard{}
	c.Board = mc
	c.seq = func() uint32 { return 0 }
	if e = c.Node.Listen("127.0.0.1:0"); e != nil {
		t.Fatal(e)
	}
	defer c.Stop()
	ch := make(chan error, 1)
	go func() { ch <- c.Node.Pair(a.Node.Address, a.Node.ID) }()
	wait(t, func() bool { return c.Node.Question() != nil && a.Node.Question() != nil })
	code := c.Node.Question().Code
	c.Node.Confirm(code, true)
	a.Node.Confirm(code, true)
	if e = <-ch; e != nil {
		t.Fatal(e)
	}
	wait(t, func() bool { return len(a.Node.List(false)) == 2 })
	path := filepath.Join(t.TempDir(), "带空格 文件.txt")
	data := bytes.Repeat([]byte("三台电脑"), 130000)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	d, e := clip.Collect([]string{path})
	if e != nil {
		t.Fatal(e)
	}
	a.Copied(d, 0, nil)
	wait(t, func() bool { _, n := mb.get(); _, q := mc.get(); return n == 1 && q == 1 && a.work.Load() == 0 })
	if b.Clean(false) != 0 || c.Clean(false) != 0 {
		t.Fatal("body shared before paste")
	}
	y, _ := mb.get()
	dest, err := y.Pull(0)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(data, stored) || c.Clean(false) != 0 {
		t.Fatal("selective transfer failed")
	}
	peer, _ := a.Node.Peer(c.Node.ID)
	peer.Send = false
	if err = a.Node.Set(peer); err != nil {
		t.Fatal(err)
	}
	a.PermissionsChanged(c.Node.ID)
	wait(t, func() bool { return !a.Busy() })
	z, _ := mc.get()
	if _, err = z.Pull(0); err == nil {
		t.Fatal("file available after send denied")
	}
	peer.Send = true
	if err = a.Node.Set(peer); err != nil {
		t.Fatal(err)
	}
	if _, err = z.Pull(0); err == nil {
		t.Fatal("revoked file offer revived")
	}
	peer.Send = false
	if err = a.Node.Set(peer); err != nil {
		t.Fatal(err)
	}
	a.Changed()
	a.Copied(clip.Item{Kind: clip.Text, Bytes: []byte("只给乙")}, 0, nil)
	wait(t, func() bool { _, n := mb.get(); return n == 2 && a.work.Load() == 0 })
	if _, n := mc.get(); n != 1 {
		t.Fatal("send denied")
	}
	if c.Clean(false) != 0 {
		t.Fatal("unexpected data at third device")
	}
	b.Changed()
	if b.Busy() {
		t.Fatal("replaced clipboard blocks restart")
	}
}
