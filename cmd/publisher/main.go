//go:build windows && amd64

// Command publisher validates both builds and signs their update manifests
// with the release key of the current Windows account.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"suchuan/internal/secure"
	"suchuan/internal/update"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func read(path string) []byte {
	data, err := os.ReadFile(path)
	check(err)
	return data
}

func checkResources(file string) {
	path, err := filepath.Abs(file)
	check(err)
	lib, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_AS_DATAFILE|windows.LOAD_LIBRARY_AS_IMAGE_RESOURCE)
	check(err)
	defer windows.FreeLibrary(lib)
	_, err = windows.FindResource(lib, windows.CREATEPROCESS_MANIFEST_RESOURCE_ID, windows.RT_MANIFEST)
	check(err)
	_, err = windows.FindResource(lib, windows.ResourceID(2), windows.RT_GROUP_ICON)
	check(err)
}

const winZip = "Suchuan-Windows-x64.zip"

// The key is encrypted for one Windows account with DPAPI. It lives outside
// AppData because packaged apps get a private copy of that folder, which is
// deleted together with the app.
func keyPath() string {
	home, err := os.UserHomeDir()
	check(err)
	return filepath.Join(home, ".suchuan", "release-key.dpapi")
}

func signingKey(path string, pub ed25519.PublicKey) (ed25519.PrivateKey, error) {
	key, err := secure.Key(path, false)
	if err != nil {
		return nil, fmt.Errorf("release signing key: %w", err)
	}
	if !pub.Equal(key.Public()) {
		clear(key)
		return nil, errors.New("publisher key mismatch")
	}
	return key, nil
}

func member(data []byte, name string) ([]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	file, err := z.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, update.MaxPayload+1))
	if err != nil || len(raw) > update.MaxPayload {
		return nil, update.Invalid
	}
	return raw, nil
}

func checkWindowsZip(data, win []byte) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	expected := map[string]bool{"速传.exe": true, "快速上手.txt": true, "ThirdPartyNotices.txt": true, "LICENSE": true}
	for _, f := range z.File {
		if !expected[f.Name] || !f.Mode().IsRegular() || f.UncompressedSize64 == 0 {
			return update.Invalid
		}
		delete(expected, f.Name)
		raw, err := member(data, f.Name)
		if err != nil || f.Name == "速传.exe" && !bytes.Equal(raw, win) {
			return update.Invalid
		}
	}
	if len(expected) != 0 {
		return update.Invalid
	}
	return nil
}

func main() {
	sign := flag.Bool("sign", false, "sign the update index with the local release key")
	dir := flag.String("dir", filepath.Join("dist", "v"+update.Version), "directory containing both release assets")
	flag.Parse()
	if flag.NArg() != 0 || update.Order(update.Version) < 0 {
		log.Fatal("invalid arguments or version")
	}
	pub := update.Public()
	if len(pub) != ed25519.PublicKeySize {
		log.Fatal("invalid release key")
	}
	exePath := filepath.Join(*dir, update.WindowsAsset)
	checkResources(exePath)
	win := read(exePath)
	mac := read(filepath.Join(*dir, update.MacAsset))
	if !bytes.Contains(win, []byte(hex.EncodeToString(pub))) || !bytes.Contains(win, []byte(update.Version+"\n")) {
		log.Fatal("unexpected Windows version or public key")
	}
	portable := read(filepath.Join(*dir, winZip))
	check(checkWindowsZip(portable, win))
	path := filepath.Join(*dir, "updates.json")
	verify := func(index update.Index) {
		if !index.Valid(pub) || index.Windows.Manifest.Version != update.Version {
			log.Fatal("invalid index or version")
		}
		check(update.VerifyAsset(index.Windows, win, pub, update.Product))
		check(update.VerifyAsset(index.Mac, mac, pub, update.MacProduct))
	}
	if *sign {
		check(update.VerifyMacArchive(mac, update.Version, pub))
		first, _, _ := strings.Cut(string(read(filepath.Join("docs", "releases", "v"+update.Version+".md"))), "\n")
		notes := strings.TrimSpace(first)
		if notes == "" || len(notes) > 1024 {
			log.Fatal("invalid release notes")
		}
		key, err := signingKey(keyPath(), pub)
		check(err)
		defer clear(key)
		w, err := update.SignAsset(win, update.Product, update.Version, notes, key)
		check(err)
		m, err := update.SignAsset(mac, update.MacProduct, update.Version, notes, key)
		check(err)
		index := update.Index{Windows: w, Mac: m}
		verify(index)
		data, err := json.MarshalIndent(index, "", "  ")
		check(err)
		check(secure.Atomic(path, append(data, '\n')))
	}
	var index update.Index
	check(json.Unmarshal(read(path), &index))
	verify(index)
	var sums strings.Builder
	for _, name := range []string{update.WindowsAsset, winZip, update.MacAsset, "updates.json"} {
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(read(filepath.Join(*dir, name))), name)
	}
	sumsPath := filepath.Join(*dir, "SHA256SUMS.txt")
	if *sign {
		check(secure.Atomic(sumsPath, []byte(sums.String())))
	}
	if strings.ReplaceAll(string(read(sumsPath)), "\r\n", "\n") != sums.String() {
		log.Fatal("release checksums differ")
	}
	fmt.Printf("Verified v%s Windows x64 and macOS arm64 assets.\n", update.Version)
}
