package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"suchuan/internal/lan"
)

func TestSeparateProducts(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "package.scup")
	for _, id := range []string{Product, MacProduct} {
		if e := signData([]byte("test"), id, file, "1.0.0", "test", key); e != nil {
			t.Fatal(e)
		}
		for _, want := range []string{Product, MacProduct} {
			_, _, err := parseFor(file, pub, want)
			if (err == nil) != (id == want) {
				t.Fatalf("unexpected platform acceptance %s -> %s", id, want)
			}
		}
		if _, _, err := VerifyMacPackage(file, pub); err == nil {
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

// Set SUCHUAN_MAC_PACKAGE to run this test against a real signed distribution.
// Use disposable nodes and directories only. No test opens the installed app.
func TestSignedMacLANRelease(t *testing.T) {
	file := os.Getenv("SUCHUAN_MAC_PACKAGE")
	if file == "" {
		t.Skip("set SUCHUAN_MAC_PACKAGE to a signed Mac package")
	}
	key, err := hex.DecodeString(os.Getenv("SUCHUAN_PUBLIC"))
	if err != nil || len(key) != ed25519.PublicKeySize {
		t.Fatal("missing release public key")
	}
	r, zipData, err := VerifyMacPackage(file, key)
	if err != nil {
		t.Fatal(err)
	}
	v := r.Manifest.Version
	if _, _, err = Parse(file, key); err == nil {
		t.Fatal("Mac package accepted as a Windows EXE")
	}
	if VerifyMacArchive(zipData, "9.9.9", key) == nil {
		t.Fatal("wrong version in bundle")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-5] ^= 1
	if _, _, e := parsePackage(raw, key, MacProduct); e == nil {
		t.Fatal("damaged update accepted")
	}
	wait := func(f func() bool) {
		t.Helper()
		for end := time.Now().Add(12 * time.Second); time.Now().Before(end); {
			if f() {
				return
			}
			time.Sleep(12 * time.Millisecond)
		}
		t.Fatal("timeout")
	}
	newNode := func() *lan.Node {
		n, e := lan.New(t.TempDir(), "test")
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(n.Close)
		return n
	}
	a, b := newNode(), newNode()
	prefs := func() (bool, bool, int) { return true, true, 1 }
	log := func(s string) { t.Log(s) }
	hostDir, macDir := t.TempDir(), t.TempDir()
	host := managerForProduct(hostDir, a, key, prefs, log, v, Product)
	mac := managerForProduct(macDir, b, key, prefs, log, "0.1.1", MacProduct)
	host.Import(file)
	wait(func() bool { return host.State().Stage == "relay" || host.State().Stage == "error" })
	if host.State().MacRelay != v || host.State().Shared {
		t.Fatal("Mac relay missing or leaked into Windows update state")
	}
	if _, e := os.Stat(host.pending()); !os.IsNotExist(e) {
		t.Fatal("Mac package in Windows install queue")
	}
	// Persistence of a separate platform cache after restarting Windows.
	host = managerForProduct(hostDir, a, key, prefs, log, v, Product)
	a.Handle = host.Serve
	b.Handle = mac.Serve
	for _, node := range []*lan.Node{a, b} {
		if e := node.Listen("127.0.0.1:0"); e != nil {
			t.Fatal(e)
		}
	}
	result := make(chan error, 1)
	go func() { result <- b.Pair(a.Address, a.ID) }()
	wait(func() bool { return a.Question() != nil && b.Question() != nil })
	code := a.Question().Code
	a.Confirm(code, true)
	b.Confirm(code, true)
	if err = <-result; err != nil {
		t.Fatal(err)
	}
	wait(func() bool { _, ok := a.Peer(b.ID); return ok })
	c, err := b.Open(context.Background(), a.ID, lan.Frame{Op: "update-info"})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := lan.Read(c, 1024)
	c.Close()
	if err != nil || reply.Op != "none" {
		t.Fatal("old Windows peer served the wrong target", reply, err)
	}
	mac.Start()
	wait(func() bool { return mac.State().Stage == "ready" || mac.State().Stage == "error" })
	if mac.State().Stage != "ready" || mac.State().Candidate != r || mac.State().Percent != 100 {
		t.Fatal(mac.State())
	}
	received, data, e := VerifyMacPackage(mac.pending(), key)
	if e != nil || received != r || !bytes.Equal(data, zipData) {
		t.Fatal("signed automatic download differs")
	}
	if mac.DeferInstall() != nil || !mac.NextStart() {
		t.Fatal("deferred installation not saved")
	}
	parts, e := readBundle(data, v, key)
	if e != nil {
		t.Fatal(e)
	}
	dest := filepath.Join(t.TempDir(), "速传.app")
	if e = stageBundle(dest, parts); e != nil {
		t.Fatal(e)
	}
	if err := os.WriteFile(filepath.Join(dest, "Contents", "Info.plist"), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if checkBundle(dest, parts) == nil {
		t.Fatal("staged file modification not detected")
	}
	newMac := managerForProduct(macDir, b, key, prefs, log, v, MacProduct)
	if newMac.State().Stage == "ready" || newMac.allowed(r) {
		t.Fatal("downgrade or same version offered")
	}
	if err = newMac.promoteVerified(); err != nil || !newMac.State().Shared {
		t.Fatal("failed to retain verified update", err)
	}
}
