// Command macbundle builds the Apple Silicon app and creates a Finder-ready
// archive with Unix executable permissions even on a Windows build machine.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"debug/macho"
	_ "embed"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"suchuan/internal/ui"
	"suchuan/internal/update"
)

//go:embed Info.plist
var plist string

const macVersion = "0.1.3"

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func read(path string) []byte {
	b, e := os.ReadFile(path)
	check(e)
	return b
}
func run(cmd *exec.Cmd) {
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	check(cmd.Run())
}

func icon() []byte {
	chunk := func(name string, data []byte) []byte {
		header := binary.BigEndian.AppendUint32([]byte(name), uint32(8+len(data)))
		return append(header, data...)
	}
	var out []byte
	for _, v := range []struct {
		tag  string
		size int
	}{
		{"icp4", 16}, {"icp5", 32}, {"icp6", 64}, {"ic07", 128}, {"ic08", 256},
		{"ic09", 512}, {"ic10", 1024}, {"ic11", 32}, {"ic12", 64}, {"ic13", 256}, {"ic14", 512},
	} {
		out = append(out, chunk(v.tag, ui.Artwork("mac", v.size))...)
	}
	return chunk("icns", out)
}

func notices() []byte {
	mod, e := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/ebitengine/purego").Output()
	check(e)
	body := read("internal/ui/ThirdPartyNotices.txt")
	body = append(body, []byte("\n\n---------------------------------------------\ngithub.com/ebitengine/purego v0.11.3\nCopyright 2022 The Ebitengine Authors\n\n")...)
	return append(body, read(filepath.Join(strings.TrimSpace(string(mod)), "LICENSE"))...)
}

func bundle(dir, version, signer string) string {
	app := filepath.Join(dir, "速传.app")
	contents := filepath.Join(app, "Contents")
	resources := filepath.Join(contents, "Resources")
	exe := filepath.Join(contents, "MacOS", "Suchuan")
	check(os.MkdirAll(filepath.Dir(exe), 0755))
	check(os.MkdirAll(resources, 0755))
	pin := strings.TrimSpace(string(read("release-public.txt")))
	update.PublicHex = pin
	if len(update.Public()) != 32 {
		log.Fatal("invalid release key")
	}
	ld := "-s -w -B gobuildid -X suchuan/internal/update.Version=" + version + " -X suchuan/internal/update.PublicHex=" + pin
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", ld, "-o", exe, "./cmd/suchuan")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=darwin", "GOARCH=arm64", "GOARM64=v8.0", "GOWORK=off")
	run(cmd)
	check(os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(strings.ReplaceAll(plist, "{{version}}", version)), 0644))
	check(os.WriteFile(filepath.Join(resources, "AppIcon.icns"), icon(), 0644))
	check(os.WriteFile(filepath.Join(resources, "ThirdPartyNotices.txt"), notices(), 0644))
	if runtime.GOOS == "darwin" {
		run(exec.Command("/usr/bin/codesign", "--force", "--sign", "-", "--timestamp=none", app))
		run(exec.Command("/usr/bin/codesign", "--verify", "--strict", app))
	} else {
		run(exec.Command(signer, "sign", app))
		// rcodesign verify expects a CMS certificate, which an ad-hoc build
		// intentionally lacks. Check the embedded CodeDirectory hashes here.
		check(checkAdHoc(read(exe), read(filepath.Join(contents, "Info.plist")), read(filepath.Join(contents, "_CodeSignature", "CodeResources"))))
	}
	f, e := macho.Open(exe)
	check(e)
	defer f.Close()
	if f.Cpu != macho.CpuArm64 || f.Type != macho.TypeExec {
		log.Fatal("expected arm64 Mach-O executable")
	}
	load := map[uint32]bool{}
	for _, l := range f.Loads {
		load[binary.LittleEndian.Uint32(l.Raw())] = true
	}
	if !load[0x1b] || !load[0x1d] {
		log.Fatal("missing UUID or code signature")
	}
	return app
}

func archive(app, version string) []byte {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	add := func(name string, mode os.FileMode, data []byte) error {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(mode)
		f, e := z.CreateHeader(h)
		if e != nil {
			return e
		}
		_, e = f.Write(data)
		return e
	}
	// Explicitly list only release content. Keep local signing tools and
	// build intermediates out of the transfer archive.
	for _, rel := range []string{"Info.plist", "MacOS/Suchuan", "Resources/AppIcon.icns", "Resources/ThirdPartyNotices.txt", "_CodeSignature/CodeResources"} {
		mode := os.FileMode(0644)
		if rel == "MacOS/Suchuan" {
			mode = 0755
		}
		check(add("速传.app/Contents/"+rel, mode, read(filepath.Join(app, "Contents", rel))))
	}
	help := bytes.Replace(read("Mac快速上手.txt"), []byte("速传 "+macVersion), []byte("速传 "+version), 1)
	check(add("Mac快速上手.txt", 0644, help))
	check(z.Close())
	r, e := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	check(e)
	for _, member := range r.File {
		f, e := member.Open()
		check(e)
		_, e = io.Copy(io.Discard, f)
		check(e)
		check(f.Close())
		if strings.HasSuffix(member.Name, "/MacOS/Suchuan") && member.Mode().Perm() != 0755 {
			log.Fatal("executable mode lost")
		}
	}
	return buf.Bytes()
}

func main() {
	v := flag.String("version", macVersion, "release version")
	signer := flag.String("signer", "rcodesign", "cross-platform signing tool (outside macOS)")
	flag.Parse()
	if update.Order(*v) < 0 {
		log.Fatal("invalid version")
	}
	check(os.MkdirAll("build", 0755))
	check(os.MkdirAll("dist", 0755))
	dir, e := os.MkdirTemp("build", "mac-")
	check(e)
	app := bundle(dir, *v, *signer)
	zipData := archive(app, *v)
	check(update.VerifyMacArchive(zipData, *v, update.Public()))
	name := "速传-" + *v + "-macOS-arm64.zip"
	path := filepath.Join("dist", name)
	check(os.WriteFile(path, zipData, 0644))
	sum := fmt.Sprintf("%x  %s\n", sha256.Sum256(zipData), name)
	check(os.WriteFile(path+".sha256", []byte(sum), 0644))
	fmt.Printf("App: %s\nPackage: %s\n%s", app, path, sum)
}
