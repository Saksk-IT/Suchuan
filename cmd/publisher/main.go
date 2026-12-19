//go:build windows && amd64

// Command publisher signs the public release index on the designated Windows
// machine. Anyone with a checkout can verify it without the publishing key.
package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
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

func main() {
	sign := flag.Bool("sign", false, "sign the release index using the current Windows publisher")
	notes := flag.String("notes", "", "plain text shown in the app")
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
	path := filepath.Join(*dir, "updates.json")
	verify := func(index update.Index) {
		if !index.Valid(pub) || index.Windows.Manifest.Version != update.Version {
			log.Fatal("invalid index or version")
		}
		check(update.VerifyAsset(index.Windows, win, pub, update.Product))
		check(update.VerifyAsset(index.Mac, mac, pub, update.MacProduct))
	}
	if *sign {
		if strings.TrimSpace(*notes) == "" {
			log.Fatal("missing release notes")
		}
		key, err := update.PublisherKey(false)
		check(err)
		defer clear(key)
		if !pub.Equal(key.Public()) {
			log.Fatal("publisher key mismatch")
		}
		w, err := update.SignAsset(win, update.Product, update.Version, *notes, key)
		check(err)
		m, err := update.SignAsset(mac, update.MacProduct, update.Version, *notes, key)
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
	fmt.Printf("Verified v%s Windows x64 and macOS arm64 assets.\n", update.Version)
}
