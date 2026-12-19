package update

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"suchuan/internal/lan"
)

// This path exercises only signed production artifacts in isolated update
// directories. A publish is not allowed to point these tests at the real app.
func TestUniversalRelease(t *testing.T) {
	path := os.Getenv("SUCHUAN_UNIVERSAL_PACKAGE")
	if path == "" {
		t.Skip("requires signed release artifacts")
	}
	key, e := hex.DecodeString(os.Getenv("SUCHUAN_PUBLIC"))
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	u, e := parseUniversal(raw, key)
	if e != nil {
		t.Fatal(e)
	}
	v := u.win.Manifest.Version
	if v != u.mac.Manifest.Version {
		t.Fatal("mixed versions")
	}
	if _, _, e = Parse(path, key); e == nil {
		t.Fatal("universal passed as Windows payload")
	}
	if _, _, e = VerifyMacPackage(path, key); e == nil {
		t.Fatal("universal passed as Mac payload")
	}
	_, data, e := parsePackage(raw, key, universalProduct)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = split(data, key, "0.0.0"); e == nil {
		t.Fatal("incorrect outer version")
	}
	for _, offset := range []int{0, 4, 4 + len(u.winRaw) - 1, len(data) - 1} {
		data[offset] ^= 1
		if _, e = split(data, key, v); e == nil {
			t.Fatal("corrupt inner content", offset)
		}
		if _, e = parseUniversal(raw, key); e == nil {
			t.Fatal("outer validation missed damage", offset)
		}
		data[offset] ^= 1
	}
	wait := func(f func() bool) {
		t.Helper()
		for end := time.Now().Add(15 * time.Second); time.Now().Before(end); {
			if f() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("timeout")
	}
	node := func() *lan.Node {
		n, e := lan.New(t.TempDir(), "测试")
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(n.Close)
		if e = n.Listen("127.0.0.1:0"); e != nil {
			t.Fatal(e)
		}
		return n
	}
	prefs := func() (bool, bool, int) { return true, true, 1 }
	log := func(string) {}
	old := "0.1.2"
	root := t.TempDir()
	hostNode := node()
	host := managerForProduct(root, hostNode, key, prefs, log, old, Product)
	if err := os.WriteFile(filepath.Join(host.dir, "installed"), []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Publish(path, v, root, key); err != nil {
		t.Fatal(err)
	}
	if err := Publish(path, v, root, key); err != nil {
		t.Fatal("repeat import", err)
	}
	host.loadPublished()
	if s := host.State(); s.Stage != "ready" || s.Candidate != u.win || s.MacRelay != v || s.Shared {
		t.Fatal("bad stage", s)
	}
	verify := func(path string, expected []byte) {
		t.Helper()
		b, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(b, expected) {
			t.Fatal("wrong native package", path, e)
		}
	}
	verify(host.pending(), u.winRaw)
	verify(host.relayPath(), u.macRaw)
	// Simulate a successful health check without touching the executable.
	host = managerForProduct(root, hostNode, key, prefs, log, v, Product)
	if err := host.promoteVerified(); err != nil {
		t.Fatal(err)
	}
	if err := Publish(path, v, root, key); err != nil {
		t.Fatal("same-version relay", err)
	}
	if _, err := os.Stat(host.pending()); !os.IsNotExist(err) {
		t.Fatal("identical Windows update requeued")
	}
	hostNode.Handle = host.Serve
	for _, x := range []struct {
		product string
		r       Release
		payload []byte
	}{{Product, u.win, u.winRaw}, {MacProduct, u.mac, u.macRaw}} {
		client := node()
		m := managerForProduct(t.TempDir(), client, key, prefs, log, old, x.product)
		client.Handle = m.Serve
		ch := make(chan error, 1)
		go func() { ch <- client.Pair(hostNode.Address, hostNode.ID) }()
		wait(func() bool { return hostNode.Question() != nil && client.Question() != nil })
		code := client.Question().Code
		client.Confirm(code, true)
		hostNode.Confirm(code, true)
		if e := <-ch; e != nil {
			t.Fatal(e)
		}
		wait(func() bool { _, ok := hostNode.Peer(client.ID); return ok })
		m.Check()
		wait(func() bool { return m.State().Stage == "ready" || m.State().Stage == "error" })
		if s := m.State(); s.Stage != "ready" || s.Candidate != x.r || s.MacRelay != "" {
			t.Fatal(x.product, s)
		}
		verify(m.pending(), x.payload)
		manual := managerForProduct(t.TempDir(), nil, key, prefs, log, old, x.product)
		manual.Import(path)
		wait(func() bool { return manual.State().Stage != "verify" })
		verify(manual.pending(), x.payload)
		if x.product == Product {
			verify(manual.relayPath(), u.macRaw)
		} else if _, e := os.Stat(manual.relayPath()); !os.IsNotExist(e) {
			t.Fatal("Windows data persisted on Mac")
		}
	}
	rejected := t.TempDir()
	fail := managerForProduct(rejected, nil, key, prefs, log, old, Product)
	if e = os.WriteFile(filepath.Join(fail.dir, "installed"), []byte("9.9.9"), 0600); e != nil {
		t.Fatal(e)
	}
	if err := Publish(path, v, rejected, key); err == nil {
		t.Fatal("downgrade accepted")
	}
	if _, e := os.Stat(fail.relayPath()); !os.IsNotExist(e) {
		t.Fatal("partial import")
	}
}
