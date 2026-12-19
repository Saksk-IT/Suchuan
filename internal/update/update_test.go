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
)

func TestPackage(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	exe, _ := os.Executable()
	dir := t.TempDir()
	file := filepath.Join(dir, pendingName)
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := SignAsset(data, Product, "0.2.1", "签名测试", key)
	if err != nil {
		t.Fatal(err)
	}
	if err = savePackage(file, signed, data); err != nil {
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
