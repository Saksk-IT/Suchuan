package clip

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	"suchuan/internal/cocoa"
)

// Never touch generalPasteboard in tests, even if the pasteboard server is
// unavailable. Run in a logged-in macOS session.
func TestIsolatedMacPasteboard(t *testing.T) {
	if _, err := cocoa.Framework("Cocoa"); err != nil {
		t.Fatal(err)
	}
	defer cocoa.Pool()()
	pb := cocoa.Class("NSPasteboard").Send(cocoa.Sel("pasteboardWithUniqueName"))
	if pb == 0 {
		t.Skip("requires a logged-in macOS session")
	}
	defer pb.Send(cocoa.Sel("releaseGlobally"))
	captured := make(chan Item, 8)
	b, e := newBoard(pb, func() Flags { return Flags{true, true, true} }, func() {}, func(d Item, _ uint32, err error) {
		if err != nil {
			t.Error(err)
		}
		captured <- d
	})
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	put := func(tpe, value string) {
		pb.Send(cocoa.Sel("clearContents"))
		if !setString(pb, tpe, value) {
			t.Fatal("could not seed private board")
		}
	}
	read := func(tpe string) string { return cocoa.String(pb.Send(cocoa.Sel("stringForType:"), cocoa.Str(tpe))) }
	allowed := func() bool { return true }
	old := Seq()
	put(strType, "Mac → Windows")
	if b.install(Item{Kind: Text, Bytes: []byte("stale"), Allowed: allowed}, old, nil) == nil {
		t.Fatal("stale write")
	}
	b.Poll()
	select {
	case got := <-captured:
		if got.Kind != Text || string(got.Bytes) != "Mac → Windows" {
			t.Fatal(got.Kind)
		}
	case <-time.After(time.Second):
		t.Fatal("missed local copy")
	}
	put(strType, "private")
	if !setString(pb, "org.nspasteboard.ConcealedType", "1") {
		t.Fatal("privacy marker")
	}
	b.Poll()
	if e = b.install(Item{Kind: Text, Bytes: []byte("Windows → Mac"), Allowed: allowed}, Seq(), nil); e != nil || read(strType) != "Windows → Mac" {
		t.Fatal("text", e)
	}
	b.Poll()
	var buf bytes.Buffer
	if e = png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 3, 2))); e != nil {
		t.Fatal(e)
	}
	if e = b.install(Item{Kind: Picture, Bytes: buf.Bytes(), Allowed: allowed}, Seq(), nil); e != nil {
		t.Fatal(e)
	}
	data := pb.Send(cocoa.Sel("dataForType:"), cocoa.Str("public.png"))
	if !bytes.Equal(cocoa.Bytes(data, MaxImage), buf.Bytes()) {
		t.Fatal("PNG changed")
	}
	dir := t.TempDir()
	d := Item{Kind: Files, CacheDir: dir, Allowed: allowed, Files: []Entry{{Path: "中文 #1.txt", Size: 2}}}
	d.Pull = func(_ int) (string, error) {
		tmp := filepath.Join(dir, "sc-test.cache")
		return tmp, os.WriteFile(tmp, []byte("ok"), 0600)
	}
	if e = b.install(d, Seq(), nil); e != nil {
		t.Fatal(e)
	}
	b.Prepare()
	for i := 0; i < 200 && b.offer.Load() != nil; i++ {
		time.Sleep(10 * time.Millisecond)
		b.Poll()
	}
	path, e := filePath(read(fileType))
	if e != nil || filepath.Base(path) != "中文 #1.txt" {
		t.Fatal("file URL", e)
	}
	content, e := os.ReadFile(path)
	if e != nil || string(content) != "ok" {
		t.Fatal("contents", e)
	}
	select {
	case <-captured:
		t.Fatal("concealed or received item was echoed")
	default:
	}
	// Simulate a new Finder copy via NSURL rather than writing raw strings.
	second := filepath.Join(dir, "另一个文件.txt")
	if err := os.WriteFile(second, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	urls := cocoa.Class("NSMutableArray").Send(cocoa.Sel("array"))
	for _, name := range []string{path, second} {
		urls.Send(cocoa.Sel("addObject:"), cocoa.Class("NSURL").Send(cocoa.Sel("fileURLWithPath:"), cocoa.Str(name)))
	}
	pb.Send(cocoa.Sel("clearContents"))
	if !objc.Send[bool](pb, cocoa.Sel("writeObjects:"), urls) {
		t.Fatal("seed file URLs")
	}
	b.Poll()
	select {
	case got := <-captured:
		if got.Kind != Files || len(got.Files) != 2 || got.Files[0].Path != "中文 #1.txt" || got.Files[1].Path != "另一个文件.txt" {
			t.Fatal("Finder capture", got.Files)
		}
	case <-time.After(time.Second):
		t.Fatal("no Finder copy")
	}
	if e = b.install(d, Seq(), nil); e != nil {
		t.Fatal(e)
	}
	// Explicitly request a URL without invoking the manual button.
	requested, e := filePath(read(fileType))
	if e != nil || filepath.Base(requested) != "中文 #1.txt" {
		t.Fatal("on-demand paste", requested, e)
	}
	if e = b.install(d, Seq(), nil); e != nil {
		t.Fatal(e)
	}
	put(strType, "newer local copy")
	b.Poll()
	if b.CanPrepare() || read(strType) != "newer local copy" {
		t.Fatal("stale offer")
	}
}
