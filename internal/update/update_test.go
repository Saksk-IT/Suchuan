//go:build windows && amd64

package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"suchuan/internal/lan"
)

func TestPackage(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	exe, _ := os.Executable()
	dir := t.TempDir()
	file := filepath.Join(dir, "release.scup")
	if err := Sign(exe, file, "0.2.1", "签名测试", key); err != nil {
		t.Fatal(err)
	}
	r, b, err := Parse(file, pub)
	if err != nil || r.Manifest.Version != "0.2.1" {
		t.Fatal(err)
	}
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, _, err = Parse(file, other); err == nil {
		t.Fatal("wrong publisher")
	}
	for _, version := range []string{"1", "-1.2.3", "01.9.2", "1.0.0.old"} {
		if Order(version) != -1 {
			t.Fatal(version)
		}
	}
	old := r
	old.Manifest.Expires = 0
	raw, _ := json.Marshal(old.Manifest)
	old.Signature = hex.EncodeToString(ed25519.Sign(key, raw))
	if old.valid(pub) {
		t.Fatal("expired")
	}
	b[len(b)-1] ^= 1
	savePackage(file, r, b)
	if _, _, err = Parse(file, pub); err == nil {
		t.Fatal("corrupted payload")
	}
	b[len(b)-1] ^= 1
	target := filepath.Join(dir, "app.exe")
	prev := []byte("first-version")
	os.WriteFile(target, prev, 0600)
	restart := false
	err = switchVersion(target, dir, prev, b, r, nil, func() bool { return false }, func() { restart = true })
	got, _ := os.ReadFile(target)
	if err == nil || !restart || !bytes.Equal(got, prev) {
		t.Fatal("rollback failed", err)
	}
	err = switchVersion(target, dir, prev, b, r, nil, func() bool { return true }, func() { t.Fatal("unexpected restart") })
	got, _ = os.ReadFile(target)
	if err != nil || sha256.Sum256(got) != sha256.Sum256(b) {
		t.Fatal("install failed", err)
	}
}
func TestLANUpdate(t *testing.T) {
	pub, k, _ := ed25519.GenerateKey(rand.Reader)
	newNode := func() *lan.Node {
		n, e := lan.New(t.TempDir(), "测试设备")
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(n.Close)
		return n
	}
	wait := func(ok func() bool) {
		t.Helper()
		for end := time.Now().Add(6 * time.Second); time.Now().Before(end); {
			if ok() {
				return
			}
			time.Sleep(time.Millisecond * 10)
		}
		t.Fatal("timeout")
	}
	pair := func(a, b *lan.Node) {
		t.Helper()
		result := make(chan error, 1)
		go func() { result <- a.Pair(b.Address, b.ID) }()
		wait(func() bool { return a.Question() != nil && b.Question() != nil })
		code := a.Question().Code
		a.Confirm(code, true)
		b.Confirm(code, true)
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		wait(func() bool { _, ok := b.Peer(a.ID); return ok })
	}
	version := "0.3.7"
	exe, _ := os.Executable()
	path := filepath.Join(t.TempDir(), "new.scup")
	if err := Sign(exe, path, version, "更新", k); err != nil {
		t.Fatal(err)
	}
	r, _, e := Parse(path, pub)
	if e != nil {
		t.Fatal(e)
	}
	a, b, c := newNode(), newNode(), newNode()
	dirA, dirB, dirC := t.TempDir(), t.TempDir(), t.TempDir()
	auto := func() (bool, bool, int) { return true, true, 1 }
	notify := func() (bool, bool, int) { return true, true, 0 }
	log := func(string) {}
	first := newManager(dirA, a, pub, auto, log)
	first.Import(path)
	wait(func() bool { return first.State().Stage == "ready" })
	if first.State().Shared {
		t.Fatal("uninstalled package shared")
	}
	// Stand in for the new version after the startup check, with the same
	// executable bytes that were actually signed above.
	source := managerForVersion(dirA, a, pub, auto, log, version)
	if err := source.Promote(); err != nil {
		t.Fatal(err)
	}
	a.Handle = source.Serve
	relay := managerForVersion(dirB, b, pub, auto, log, version)
	b.Handle = relay.Serve
	middle := newManager(dirB, b, pub, auto, log)
	last := newManager(dirC, c, pub, notify, log)
	for _, n := range []*lan.Node{a, b, c} {
		if e = n.Listen("127.0.0.1:0"); e != nil {
			t.Fatal(e)
		}
	}
	pair(b, a)
	middle.Check()
	wait(func() bool { return middle.State().Stage == "ready" })
	check := func(m *Manager) {
		t.Helper()
		x, _, e := Parse(m.pending(), pub)
		if e != nil || x != r {
			t.Fatal("invalid staged file")
		}
	}
	check(middle)
	a.Close()
	// Bring the middle device online with the new version. The third only
	// sees this relay, and the original source is no longer listening.
	if err := relay.Promote(); err != nil {
		t.Fatal(err)
	}
	pair(c, b)
	last.Check()
	wait(func() bool { return last.State().Stage == "available" })
	if _, err := os.Stat(last.pending()); !os.IsNotExist(err) {
		t.Fatal("auto-downloaded in notification mode")
	}
	last.Download()
	wait(func() bool { return last.State().Stage == "ready" })
	check(last)
	if last.allowed(Release{Manifest: Manifest{Version: "0.0.1"}}) {
		t.Fatal("rollback")
	}
	if newManager(dirB, b, pub, auto, log).allowed(r) {
		t.Fatal("accepted previously installed version")
	}
}
