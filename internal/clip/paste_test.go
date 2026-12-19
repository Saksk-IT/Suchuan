package clip

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/tiff"
)

func TestWirePaths(t *testing.T) {
	for _, p := range []string{"C:\\file", "\\share", "../bad", "..\\bad", "root\\..\\x", "root\\.\\x", "root\\\\x", "root\\COM1.txt", "root\\NUL", "root\\con .txt", "a/b", "a:1", "\\", "missing\\x", "root\\file. ", "root\\a\x00b"} {
		if Check([]Entry{{Path: "root", Dir: true}, {Path: p}}) == nil {
			t.Fatalf("accepted %q", p)
		}
	}
	if Check([]Entry{{Path: "a"}, {Path: "A"}}) == nil || Check([]Entry{{Path: "a"}, {Path: "a\\b"}}) == nil {
		t.Fatal("collision or file as parent")
	}
	base := t.TempDir()
	sub := filepath.Join(base, "我的 资料", "相册")
	if err := os.MkdirAll(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "图#1.png"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	d, e := Collect([]string{filepath.Dir(sub)})
	if e != nil || len(d.Files) != 3 || d.Files[2].Path != "我的 资料\\相册\\图#1.png" {
		t.Fatal(d, e)
	}
}

func TestFinderFileURLs(t *testing.T) {
	for _, bad := range []string{"/", "//host/dir", "/dir//file", "/dir/../file", "/dir/./x", "a/b", "/dir/x\x00b", "/dir/a\\b"} {
		if _, err := finderPath(bad); err == nil {
			t.Errorf("accepted unsafe Finder path %q", bad)
		}
	}
	if p, e := filePath("file://LOCALHOST/Users/me/%E5%9B%BE%20%23%E4%B8%80.txt"); e != nil || p != "/Users/me/图 #一.txt" {
		t.Fatal(p, e)
	}
	for _, bad := range []string{"file:///", "file:///a/../x", "file://remote/a", "file:relative", "file:///a%00", "https://example.org/file", "file:////server/x", "file:///a%5Cb"} {
		if _, e := filePath(bad); e == nil {
			t.Fatal(bad)
		}
	}
	p, e := filePath("file:///Users/t/%E8%AF%95%20%231/")
	if e != nil || p != "/Users/t/试 #1" {
		t.Fatal(p, e)
	}
}

func TestPrepareCompleteTrees(t *testing.T) {
	dir := t.TempDir()
	d := Item{Kind: Files, CacheDir: dir, Files: []Entry{{Path: "中文", Dir: true}, {Path: "中文\\空目录", Dir: true}, {Path: "中文\\x", Size: 4}, {Path: "z", Size: 4}}}
	allow := true
	d.Allowed = func() bool { return allow }
	calls := 0
	d.Pull = func(i int) (string, error) {
		calls++
		tmp := filepath.Join(dir, "test.cache")
		return tmp, os.WriteFile(tmp, []byte("data"), 0600)
	}
	paths, err := StageFiles(d)
	if err != nil || len(paths) != 2 || calls != 2 {
		t.Fatal(paths, calls, err)
	}
	if st, e := os.Stat(filepath.Join(paths[0], "空目录")); e != nil || !st.IsDir() {
		t.Fatal(e)
	}
	for _, p := range []string{filepath.Join(paths[0], "x"), paths[1]} {
		if got, e := os.ReadFile(p); e != nil || string(got) != "data" {
			t.Fatal(p, e)
		}
	}
	d.Pull = func(i int) (string, error) { allow = false; return filepath.Join(dir, "test.cache"), nil }
	if _, err = StageFiles(d); err == nil {
		t.Fatal("revoked")
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 1 || !strings.HasPrefix(files[0].Name(), "sc-paste-") {
		t.Fatal("partial tree leaked")
	}
}

func TestTIFFPaste(t *testing.T) {
	m := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	m.SetNRGBA(1, 0, color.NRGBA{R: 4, G: 21, B: 199, A: 168})
	var buf bytes.Buffer
	if e := tiff.Encode(&buf, m, nil); e != nil {
		t.Fatal(e)
	}
	p, e := asPNG("public.tiff", buf.Bytes())
	if e != nil || !ValidPNG(p) {
		t.Fatal(e)
	}
	img, e := png.Decode(bytes.NewReader(p))
	if e != nil || img.At(1, 0) != m.At(1, 0) {
		t.Fatal("changed pixel", e)
	}
	if _, e = asPNG("public.tiff", buf.Bytes()[:10]); e == nil {
		t.Fatal("truncated image")
	}
}
