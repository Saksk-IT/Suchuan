//go:build windows && amd64

package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

func TestSigningKey(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"", "not-hex", strings.Repeat("ab", 31), strings.Repeat("ab", 32), strings.Repeat("ab", 64)} {
		t.Setenv(seedEnv, value)
		if k, e := signingKey(pub); e == nil || k != nil {
			t.Fatal("accepted invalid or unrelated key")
		}
		if _, ok := os.LookupEnv(seedEnv); ok {
			t.Fatal("signing environment retained")
		}
	}
	t.Setenv(seedEnv, hex.EncodeToString(priv.Seed()))
	key, err := signingKey(pub)
	if err != nil || !key.Equal(priv) {
		t.Fatal("signing identity not preserved")
	}
	if _, ok := os.LookupEnv(seedEnv); ok {
		t.Fatal("signing environment retained")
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

func TestRejectUnknownBuild(t *testing.T) {
	if checkRevision([]byte("unknown"), strings.Repeat("0", 40)) == nil || checkRevision(nil, "") == nil {
		t.Fatal("bad build accepted")
	}
}
