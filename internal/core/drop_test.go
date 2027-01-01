package core

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"suchuan/internal/clip"
)

func offerFile(t *testing.T, a, b *Engine, mb *memoryBoard, size int) (string, []byte, clip.Item) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "附件 #1.pdf")
	data := bytes.Repeat([]byte("p"), size)
	if err := os.WriteFile(src, data, 0600); err != nil {
		t.Fatal(err)
	}
	d, err := clip.Collect([]string{src})
	if err != nil {
		t.Fatal(err)
	}
	a.Copied(d, 0, nil)
	wait(t, b.CanPrepare)
	got, _ := mb.get()
	return src, data, got
}

func checkPaths(t *testing.T, b *Engine, paths []string, data []byte) {
	t.Helper()
	if len(paths) != 1 || filepath.Base(paths[0]) != "附件 #1.pdf" || !strings.HasPrefix(paths[0], b.Cache) {
		t.Fatal("unexpected paths", paths)
	}
	if got, err := os.ReadFile(paths[0]); err != nil || !bytes.Equal(got, data) {
		t.Fatal("content", err)
	}
}

func TestPasteRealPaths(t *testing.T) {
	a, b, _, mb := paired(t)
	_, data, it := offerFile(t, a, b, mb, 3<<20)
	if b.Clean(false) != 0 {
		t.Fatal("downloaded before paste")
	}
	_, writes := mb.get()
	// A program may ask several times during one paste.
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := it.Drop(); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	paths, err := it.Drop()
	if err != nil {
		t.Fatal(err)
	}
	checkPaths(t, b, paths, data)
	wait(t, func() bool { return b.PreparedDir() == filepath.Dir(paths[0]) })
	if b.PrepareFiles() || b.Notice() != "" {
		t.Fatal("offered to prepare a finished batch")
	}
	if _, n := mb.get(); n != writes {
		t.Fatal("rewrote the clipboard after a successful paste")
	}
	// Explorer may still stream the same batch, without a second copy.
	if _, err = it.Pull(0); err != nil {
		t.Fatal(err)
	}
	if n := b.Clean(true); n != int64(len(data)) {
		t.Fatal("batch removed or downloaded twice", n)
	}
	b.Changed()
	if _, err = it.Drop(); err == nil {
		t.Fatal("replaced offer was still available")
	}
	if b.PreparedDir() != "" || b.Preparing() {
		t.Fatal("stale preparation state")
	}
}

func TestSlowPasteContinuesInBackground(t *testing.T) {
	a, b, _, mb := paired(t)
	_, data, it := offerFile(t, a, b, mb, 1<<20)
	release := make(chan struct{})
	b.space = func(dir string) (uint64, error) { <-release; return freeSpace(dir) }
	b.pasteWait = 50 * time.Millisecond
	if _, err := it.Drop(); err == nil {
		t.Fatal("returned paths before the download finished")
	}
	if !b.Preparing() || b.CanPrepare() || b.Notice() == "" || b.Notice() != "" {
		t.Fatal("missing background preparation or hint")
	}
	// Further requests during this transfer must not stall the program again.
	b.pasteWait = time.Minute
	start := time.Now()
	if _, err := it.Drop(); err == nil || time.Since(start) > 5*time.Second {
		t.Fatal("blocked twice", err)
	}
	if b.Notice() != "" {
		t.Fatal("repeated hint")
	}
	close(release)
	wait(t, func() bool { return b.PreparedDir() != "" })
	ready, _ := mb.get()
	checkPaths(t, b, ready.Local, data)
	if b.Notice() == "" {
		t.Fatal("no hint to paste again")
	}
	paths, err := it.Drop()
	if err != nil {
		t.Fatal(err)
	}
	checkPaths(t, b, paths, data)
}

func TestSlowPasteKeepsNewerCopy(t *testing.T) {
	a, b, _, mb := paired(t)
	_, _, it := offerFile(t, a, b, mb, 1<<10)
	release := make(chan struct{})
	b.space = func(dir string) (uint64, error) { <-release; return freeSpace(dir) }
	b.pasteWait = time.Millisecond
	if _, err := it.Drop(); err == nil {
		t.Fatal("returned paths before the download finished")
	}
	b.Notice()
	_, writes := mb.get()
	b.Changed()
	close(release)
	wait(t, func() bool { return b.work.Load() == 0 })
	if _, n := mb.get(); n != writes || b.Notice() != "" || b.PreparedDir() != "" {
		t.Fatal("an abandoned batch came back")
	}
}

func TestSlowPasteReportsFailure(t *testing.T) {
	a, b, _, mb := paired(t)
	src, _, it := offerFile(t, a, b, mb, 1<<10)
	release := make(chan struct{})
	b.space = func(dir string) (uint64, error) { <-release; return freeSpace(dir) }
	b.pasteWait = time.Millisecond
	if _, err := it.Drop(); err == nil || b.Notice() == "" {
		t.Fatal("no hint about the background transfer")
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	close(release)
	wait(t, b.CanPrepare)
	if !strings.Contains(b.Notice(), "准备失败") {
		t.Fatal("background failure was silent")
	}
}

func TestFailedPasteCanRetry(t *testing.T) {
	a, b, _, mb := paired(t)
	src, data, it := offerFile(t, a, b, mb, 1<<10)
	if err := os.Rename(src, src+".moved"); err != nil {
		t.Fatal(err)
	}
	if _, err := it.Drop(); err == nil {
		t.Fatal("missing source accepted")
	}
	if !b.CanPrepare() || b.PreparedDir() != "" {
		t.Fatal("failed batch cannot be retried")
	}
	if err := os.Rename(src+".moved", src); err != nil {
		t.Fatal(err)
	}
	paths, err := it.Drop()
	if err != nil {
		t.Fatal(err)
	}
	checkPaths(t, b, paths, data)
}
