package update

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestSeparateProducts(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), pendingName)
	for _, id := range []string{Product, MacProduct} {
		data := []byte("test")
		r, e := SignAsset(data, id, "1.0.0", "test", key)
		if e != nil {
			t.Fatal(e)
		}
		if e = savePackage(file, r, data); e != nil {
			t.Fatal(e)
		}
		for _, want := range []string{Product, MacProduct} {
			_, _, err := parseFor(file, pub, want)
			if (err == nil) != (id == want) {
				t.Fatalf("unexpected platform acceptance %s -> %s", id, want)
			}
		}
		if VerifyAsset(r, data, pub, MacProduct) == nil {
			t.Fatal("non-app accepted as a Mac release")
		}
	}
	for _, bad := range []string{"../Contents/Info.plist", "速传.app/Contents/../Info.plist", "速传.app/Contents/MacOS/Suchuan"} {
		var out bytes.Buffer
		z := zip.NewWriter(&out)
		for range 6 {
			f, err := z.Create(bad)
			if err != nil {
				t.Fatal(err)
			}
			f.Write([]byte("x"))
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		if VerifyMacArchive(out.Bytes(), "1.0.0", pub) == nil {
			t.Fatal("unsafe or duplicate archive accepted")
		}
	}
}

func TestMacSwapAndRollback(t *testing.T) {
	for _, healthy := range []bool{false, true} {
		dir := t.TempDir()
		target := filepath.Join(dir, "速传.app")
		staged := filepath.Join(dir, "staged.app")
		for name, v := range map[string]string{target: "old", staged: "new"} {
			if err := os.Mkdir(name, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(name, "version"), []byte(v), 0600); err != nil {
				t.Fatal(err)
			}
		}
		// Stand in for macOS RENAME_SWAP in a private temporary directory.
		swap := func(a, b string) error {
			x := filepath.Join(dir, "temp")
			if err := os.Rename(a, x); err != nil {
				return err
			}
			if err := os.Rename(b, a); err != nil {
				return err
			}
			return os.Rename(x, b)
		}
		read := func(file string) string { v, _ := os.ReadFile(file); return string(v) }
		done, err := swapAndCheck(target, staged, dir, "0.1.3", swap, func() bool {
			if read(filepath.Join(target, "version")) != "new" || read(filepath.Join(staged, "version")) != "old" {
				t.Fatal("missing fallback")
			}
			return healthy
		})
		if done != healthy || (err == nil) != healthy || (read(filepath.Join(target, "version")) == "new") != healthy || (read(filepath.Join(dir, "failed")) == "0.1.3") == healthy {
			t.Fatal("wrong rollback result", healthy, done, err)
		}
	}
}
