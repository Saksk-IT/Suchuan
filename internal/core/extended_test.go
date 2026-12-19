package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"suchuan/internal/clip"
	"suchuan/internal/lan"
)

func TestExtendedListAndRichClipboard(t *testing.T) {
	a, b, ma, mb := paired(t)
	if !a.Node.List(false)[0].Extended || !b.Node.List(false)[0].Extended {
		t.Fatal("missing capability")
	}
	markup := []byte("<table><tr><td><b>合计</b></td><td>12</td></tr></table>")
	plain := []byte("合计\t12")
	b.Copied(clip.Item{Kind: clip.Text, Bytes: plain, HTML: markup}, 0, nil)
	wait(t, func() bool { x, _ := ma.get(); return x.Kind == clip.Text })
	it, _ := ma.get()
	if !bytes.Equal(it.HTML, markup) || !bytes.Equal(it.Bytes, plain) || it.Label() != "表格" {
		t.Fatal("editable table lost")
	}
	file := filepath.Join(t.TempDir(), "last.txt")
	if err := os.WriteFile(file, []byte("last"), 0600); err != nil {
		t.Fatal(err)
	}
	d, e := clip.Collect([]string{file})
	if e != nil {
		t.Fatal(e)
	}
	last := d.Files[0]
	d.Files = make([]clip.Entry, clip.MaxFiles)
	d.Local = make([]string, clip.MaxFiles)
	for i := 0; i < clip.MaxFiles-1; i++ {
		d.Files[i] = clip.Entry{Path: fmt.Sprintf("目录%05d-abcdefghijklmnopqrstuvwxyz", i), Dir: true}
	}
	d.Files[clip.MaxFiles-1] = last
	d.Local[clip.MaxFiles-1] = file
	frame, body, large, e := makeOffer(manifest{Kind: clip.Files, Files: d.Files, Session: token(), Order: 1}, d, token())
	if e != nil || !large || len(body) <= lan.MaxHeader || frame.Op != "offer-list" || len(frame.Data) > 512 {
		t.Fatalf("wrong encoding for %d bytes: %v", len(body), e)
	}
	a.Copied(d, 0, nil)
	wait(t, func() bool { got, _ := mb.get(); return len(got.Files) == clip.MaxFiles })
	got, _ := mb.get()
	if b.Clean(false) != 0 {
		t.Fatal("copied file bodies eagerly")
	}
	path, e := got.Pull(clip.MaxFiles - 1)
	if e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(path)
	if e != nil || string(data) != "last" {
		t.Fatal(e)
	}
	if clip.Check(append(d.Files, clip.Entry{Path: "another"})) == nil {
		t.Fatal("unbounded list")
	}
	if _, e = readList(bytes.NewReader(body), int64(len(body)), 2); e == nil {
		t.Fatal("count mismatch")
	}
	if _, e = readList(bytes.NewReader(body), clip.MaxList+1, clip.MaxFiles); e == nil {
		t.Fatal("unbounded list body")
	}
	bad, _ := json.Marshal([]clip.Entry{{Path: "..\\secret"}})
	if _, e = readList(bytes.NewReader(bad), int64(len(bad)), 1); e == nil {
		t.Fatal("traversal in extended list")
	}
}

// Use one source inode and distinct destination names to exercise 10,001
// complete transfers without creating redundant source data on the disk.
func TestManyFileTransfers(t *testing.T) {
	if os.Getenv("SUCHUAN_MANY_TEST") != "1" {
		t.Skip("10,001 temporary files")
	}
	a, b, _, mb := paired(t)
	src := filepath.Join(t.TempDir(), "payload")
	if err := os.WriteFile(src, []byte("多文件测试"), 0600); err != nil {
		t.Fatal(err)
	}
	orig, e := clip.Collect([]string{src})
	if e != nil {
		t.Fatal(e)
	}
	d := clip.Item{Kind: clip.Files, Files: []clip.Entry{{Path: "批次", Dir: true}}, Local: []string{filepath.Dir(src)}}
	for i := range 10001 {
		f := orig.Files[0]
		f.Path = fmt.Sprintf("批次\\%05d.txt", i)
		d.Files = append(d.Files, f)
		d.Local = append(d.Local, src)
	}
	a.Copied(d, 0, nil)
	wait(t, b.CanPrepare)
	offered, _ := mb.get()
	paths, err := clip.StageFiles(offered)
	if err != nil {
		t.Fatal(err)
	}
	entries, e := os.ReadDir(paths[0])
	if e != nil || len(entries) != 10001 {
		t.Fatal("missing entries", len(entries), e)
	}
	got, e := os.ReadFile(filepath.Join(paths[0], "10000.txt"))
	if e != nil || string(got) != "多文件测试" {
		t.Fatal(e)
	}
	rows, _ := b.Snapshot()
	if rows[0].Done != d.Total() || rows[0].Status != "已传完" {
		t.Fatal(rows)
	}
	b.Changed()
	if b.Clean(true) != 0 {
		t.Fatal("temporary files were not removed")
	}
	t.Log("10,001 individually verified bodies and staged files, cache released")
}

func TestPrepareAndReclaim(t *testing.T) {
	a, b, _, mb := paired(t)
	root := filepath.Join(t.TempDir(), "测试")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("%d.bin", i)), bytes.Repeat([]byte{byte(i)}, 64<<10), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d, err := clip.Collect([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	cfg := b.Settings()
	cfg.CacheMB = 1
	if err = b.Set(cfg); err != nil {
		t.Fatal(err)
	}
	a.Copied(d, 0, nil)
	wait(t, b.CanPrepare)
	if !b.PrepareFiles() {
		t.Fatal("no preparation")
	}
	wait(t, func() bool { return b.PreparedDir() != "" })
	ready, _ := mb.get()
	if len(ready.Local) != 1 || filepath.Dir(ready.Local[0]) != b.PreparedDir() {
		t.Fatal("missing prepared files")
	}
	for i := 0; i < 20; i++ {
		got, err := os.ReadFile(filepath.Join(ready.Local[0], fmt.Sprintf("%d.bin", i)))
		if err != nil || len(got) != 64<<10 || got[100] != byte(i) {
			t.Fatal("bad content", i, err)
		}
	}
	if n := b.Clean(true); n != d.Total() {
		t.Fatal("active batch removed or double counted", n)
	}
	wait(t, func() bool { return !a.Busy() && !b.Busy() })
	rows, _ := b.Snapshot()
	if rows[0].Status != "已传完" || rows[0].Done != d.Total() {
		t.Fatal(rows)
	}
	if err := os.WriteFile(filepath.Join(b.Cache, "unrelated.txt"), []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	a.Changed()
	a.Copied(d, 0, nil)
	wait(t, func() bool { return b.CanPrepare() && b.PreparedDir() == "" })
	next, _ := mb.get()
	if path, e := next.Pull(1); e != nil || path == "" {
		t.Fatal(e)
	}
	if n := b.Clean(true); n != 64<<10 {
		t.Fatalf("inactive batch protected by newer one: %d", n)
	}
	if _, e := os.Stat(ready.Local[0]); !os.IsNotExist(e) {
		t.Fatal("old batch retained")
	}
	if _, e := os.Stat(filepath.Join(b.Cache, "unrelated.txt")); e != nil {
		t.Fatal(e)
	}
	b.Changed()
	if n := b.Clean(true); n != 0 {
		t.Fatal(n)
	}
}

func TestSpaceGuardAndRecovery(t *testing.T) {
	a, b, _, mb := paired(t)
	src := filepath.Join(t.TempDir(), "test.bin")
	if e := os.WriteFile(src, []byte("data"), 0600); e != nil {
		t.Fatal(e)
	}
	d, e := clip.Collect([]string{src})
	if e != nil {
		t.Fatal(e)
	}
	a.Copied(d, 0, nil)
	wait(t, b.CanPrepare)
	it, _ := mb.get()
	b.space = func(string) (uint64, error) { return reserveBytes + 3, nil }
	if _, e := it.Pull(0); e != clip.ErrSpace {
		t.Fatal("insufficient space accepted", e)
	}
	if _, e := os.Stat(it.CacheDir); !os.IsNotExist(e) {
		t.Fatal("left a partial download")
	}
	rows, _ := b.Snapshot()
	if rows[0].Status != "空间不足" {
		t.Fatal(rows)
	}
	b.space = freeSpace
	if _, e := it.Pull(0); e != nil {
		t.Fatal(e)
	}
	b.Changed()
	if n := b.Clean(true); n != 0 {
		t.Fatal(n)
	}
	old := time.Now().Add(-time.Hour)
	oldName := filepath.Join(b.Cache, "sc-5512.cache")
	if err := os.WriteFile(oldName, []byte("cached"), 0600); err != nil {
		t.Fatal(err)
	}
	if e := os.Chtimes(oldName, old, old); e != nil {
		t.Fatal(e)
	}
	b.space = func(string) (uint64, error) {
		if _, e := os.Stat(oldName); e == nil {
			return reserveBytes, nil
		}
		return reserveBytes + 10, nil
	}
	if e := b.ensureSpace(5); e != nil {
		t.Fatal(e)
	}
	if !ownedFile("图片_20261219_101010_1234abcd.png") || ownedFile("sc-我的.cache") {
		t.Fatal("unsafe cache filename matching")
	}
}

func TestLongRelativePaths(t *testing.T) {
	d := clip.Item{Kind: clip.Files}
	parent := ""
	for i := 0; i < 25; i++ {
		if i != 0 {
			parent += "\\"
		}
		parent += strings.Repeat("文", 12)
		d.Files = append(d.Files, clip.Entry{Path: parent, Dir: true})
	}
	if !clip.LongPaths(d.Files) || clip.Check(d.Files) != nil {
		t.Fatal("deep directory rejected")
	}
	_, _, large, err := makeOffer(manifest{Kind: clip.Files, Files: d.Files}, d, token())
	if !large || err != nil {
		t.Fatal("sent a long path to legacy peers")
	}
	if clip.Check([]clip.Entry{{Path: strings.Repeat("a", 256)}}) == nil {
		t.Fatal("oversized name")
	}
}

// Explicit opt-in: this test uses a large temporary destination on disk.
func TestLargeFileRoundTrip(t *testing.T) {
	if os.Getenv("SUCHUAN_LARGE_TEST") != "1" {
		t.Skip("requires space for a multi-GB temporary transfer")
	}
	a, b, _, mb := paired(t)
	const n int64 = 1<<32 + 12345
	free, err := freeSpace(b.Cache)
	if err != nil || free < uint64(3*n)+reserveBytes {
		t.Fatal("not enough test space")
	}
	src := filepath.Join(t.TempDir(), "large.bin")
	file, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.WriteAt([]byte("tail"), n-4); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	d, err := clip.Collect([]string{src})
	if err != nil || d.Total() != n {
		t.Fatal("size", err)
	}
	a.Copied(d, 0, nil)
	wait(t, b.CanPrepare)
	it, _ := mb.get()
	if n := b.Clean(false); n != 0 {
		t.Fatal("eager copy", n)
	}
	path, err := it.Pull(0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	_, err = got.ReadAt(buf, n-4)
	got.Close()
	if err != nil || string(buf) != "tail" {
		t.Fatal("64-bit offset", err)
	}
	rows, _ := b.Snapshot()
	if rows[0].Status != "已传完" || rows[0].Done != n {
		t.Fatal(rows)
	}
	b.Changed()
	if b.Clean(true) != 0 {
		t.Fatal("large cache retained")
	}
	t.Logf("TLS transferred and verified %d bytes, cache released", n)
}
