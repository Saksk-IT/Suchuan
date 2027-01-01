//go:build windows && amd64

package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"suchuan/internal/secure"
)

func TestSigningKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "release-key.dpapi")
	if _, err := signingKey(path, nil); err == nil {
		t.Fatal("accepted a missing key")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("created a new signing identity")
	}
	want, err := secure.Key(path, true)
	if err != nil {
		t.Fatal(err)
	}
	key, err := signingKey(path, want.Public().(ed25519.PublicKey))
	if err != nil || !key.Equal(want) {
		t.Fatal("signing identity not preserved", err)
	}
	other, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if k, e := signingKey(path, other); e == nil || k != nil {
		t.Fatal("accepted an unrelated key")
	}
}

func TestPortableZip(t *testing.T) {
	exe := []byte("windows")
	makeZip := func(extra string) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for _, name := range []string{"速传.exe", "快速上手.txt", "LICENSE", "ThirdPartyNotices.txt", extra} {
			if name == "" {
				continue
			}
			f, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.Write(exe); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	if err := checkWindowsZip(makeZip(""), exe); err != nil {
		t.Fatal(err)
	}
	if checkWindowsZip(makeZip(""), []byte("different")) == nil {
		t.Fatal("ZIP mismatch")
	}
	for _, entry := range []string{"速传.exe", "unknown", "../extra"} {
		if checkWindowsZip(makeZip(entry), exe) == nil {
			t.Fatal("unexpected zip member", entry)
		}
	}
}
