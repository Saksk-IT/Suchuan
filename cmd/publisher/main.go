//go:build windows && amd64

// Command publisher is run only on the publishing machine, never distributed.
package main

import (
	"bytes"
	"crypto/ed25519"
	"debug/pe"
	"encoding/hex"
	"flag"
	"fmt"
	"golang.org/x/sys/windows"
	"log"
	"os"
	"path/filepath"
	"suchuan/internal/update"
)

func main() {
	initKey := flag.Bool("init", false, "create missing release key")
	file := flag.String("exe", "", "x64 executable")
	mac := flag.String("mac", "", "Apple Silicon distribution ZIP")
	out := flag.String("out", "", "output .scup path")
	ver := flag.String("version", "", "three-component release version")
	notes := flag.String("notes", "", "release notes")
	verify := flag.String("verify", "", "verify .scup against the given public key and executable")
	key := flag.String("public", "", "publisher public key in hex")
	winPkg := flag.String("win-package", "", "signed Windows package")
	macPkg := flag.String("mac-package", "", "signed macOS package")
	bundle := flag.Bool("universal", false, "sign or verify a universal package")
	publish := flag.Bool("publish", false, "stage a verified universal package on this development PC")
	flag.Parse()
	if *publish && (!*bundle || *verify == "" || os.Getenv("LOCALAPPDATA") == "") {
		log.Fatal("publish requires a verified universal package and local user profile")
	}
	if *bundle {
		p, e := hex.DecodeString(*key)
		if e != nil || len(p) != ed25519.PublicKeySize || update.Order(*ver) < 0 {
			log.Fatal("invalid publisher identity or version")
		}
		if *verify != "" {
			dir := ""
			if *publish {
				k, err := update.PublisherKey(false)
				if err != nil || !bytes.Equal(k.Public().(ed25519.PublicKey), p) {
					log.Fatal("not the local publisher")
				}
				dir = update.DefaultDir()
			}
			if err := update.Publish(*verify, *ver, dir, p); err != nil {
				log.Fatal(err)
			}
			fmt.Printf("Verified universal v%s (staged on developer PC: %t)\n", *ver, *publish)
			return
		}
		k, e := update.PublisherKey(false)
		if e != nil || !bytes.Equal(k.Public().(ed25519.PublicKey), p) {
			log.Fatal("wrong publisher key")
		}
		if e = update.SignUniversal(*winPkg, *macPkg, *out, *ver, *notes, k); e != nil {
			log.Fatal(e)
		}
		return
	}
	if *file != "" && *mac != "" {
		log.Fatal("select one package target")
	}
	if *verify != "" {
		p, e := hex.DecodeString(*key)
		if e != nil || len(p) != ed25519.PublicKeySize {
			log.Fatal("invalid public key")
		}
		if *mac != "" {
			r, data, e := update.VerifyMacPackage(*verify, ed25519.PublicKey(p))
			if e != nil {
				log.Fatal(e)
			}
			want, e := os.ReadFile(*mac)
			if e != nil || !bytes.Equal(data, want) || *ver != r.Manifest.Version {
				log.Fatal("Mac release mismatch")
			}
			fmt.Printf("Verified macOS arm64 v%s, SHA-256 %s\n", r.Manifest.Version, r.Manifest.SHA256)
			return
		}
		r, data, e := update.Parse(*verify, ed25519.PublicKey(p))
		if e != nil {
			log.Fatal(e)
		}
		if *ver != "" && r.Manifest.Version != *ver {
			log.Fatal("unexpected release version")
		}
		ex, e := pe.NewFile(bytes.NewReader(data))
		if e != nil {
			log.Fatal(e)
		}
		defer ex.Close()
		h, ok := ex.OptionalHeader.(*pe.OptionalHeader64)
		if !ok || ex.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || h.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI || ex.Section(".rsrc") == nil || !bytes.Contains(data, []byte(*key)) {
			log.Fatal("invalid x64 application or missing update key")
		}
		if *file != "" {
			b, err := os.ReadFile(*file)
			if err != nil || !bytes.Equal(b, data) {
				log.Fatal("executable differs from signed payload")
			}
			path, err := filepath.Abs(*file)
			if err != nil {
				log.Fatal(err)
			}
			lib, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_AS_DATAFILE|windows.LOAD_LIBRARY_AS_IMAGE_RESOURCE)
			if err != nil {
				log.Fatal(err)
			}
			defer windows.FreeLibrary(lib)
			if _, err = windows.FindResource(lib, windows.CREATEPROCESS_MANIFEST_RESOURCE_ID, windows.RT_MANIFEST); err != nil {
				log.Fatal("missing Win32 manifest: ", err)
			}
			if _, err = windows.FindResource(lib, windows.ResourceID(2), windows.RT_GROUP_ICON); err != nil {
				log.Fatal("missing icon resource: ", err)
			}
		}
		fmt.Printf("Verified Windows x64 GUI v%s, SHA-256 %s\n", r.Manifest.Version, r.Manifest.SHA256)
		return
	}
	if *ver != "" && update.Order(*ver) < 0 {
		log.Fatal("invalid release version")
	}

	k, e := update.PublisherKey(*initKey)
	if e != nil {
		log.Fatal(e)
	}
	if *file != "" {
		if e = update.Sign(*file, *out, *ver, *notes, k); e != nil {
			log.Fatal(e)
		}
	}
	if *mac != "" {
		if e = update.SignMac(*mac, *out, *ver, *notes, k); e != nil {
			log.Fatal(e)
		}
	}
	fmt.Println(hex.EncodeToString(k.Public().(ed25519.PublicKey)))
}
