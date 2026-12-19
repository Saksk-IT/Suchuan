package clip

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestRoundtrip(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	img.SetNRGBA(2, 0, color.NRGBA{123, 231, 5, 175})
	img.SetNRGBA(0, 1, color.NRGBA{9, 2, 57, 255})
	var buf bytes.Buffer
	png.Encode(&buf, img)
	d, err := PNGToDIB(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	b, e := DIBToPNG(d)
	if e != nil {
		t.Fatal(e)
	}
	out, e := png.Decode(bytes.NewReader(b))
	if e != nil {
		t.Fatal(e)
	}
	for i := range 3 {
		for j := range 2 {
			if img.At(i, j) != out.At(i, j) {
				t.Fatalf("color mismatch at %d %d", i, j)
			}
		}
	}
	if _, e = DIBToPNG(d[:48]); e == nil {
		t.Fatal("truncated")
	}
}
func TestFileFormats(t *testing.T) {
	for _, p := range []string{`..\a`, `C:\b`, `\\box\x`, `x\..\a`, "x:y", "CON", "a. ", "."} {
		if Check([]Entry{{Path: p}}) == nil {
			t.Fatal(p)
		}
	}
	files := []Entry{{Path: "测试", Dir: true}, {Path: `测试\你好.txt`, Size: 1<<33 + 99}}
	if Check(files) != nil {
		t.Fatal("valid paths")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "文档.txt"), []byte("a"), 0600)
	d, err := Collect([]string{dir})
	if err != nil || len(d.Files) != 2 {
		t.Fatal(err)
	}
}
