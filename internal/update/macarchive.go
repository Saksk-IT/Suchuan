package update

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"debug/macho"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
)

const (
	macRoot = "速传.app/"
	macExe  = "Contents/MacOS/Suchuan"
	macInfo = "Contents/Info.plist"
)

func SignMac(path, out, version, notes string, key ed25519.PrivateKey) error {
	data, err := readSmall(path, MaxPayload)
	if err != nil {
		return err
	}
	if err = VerifyMacArchive(data, version, key.Public().(ed25519.PublicKey)); err != nil {
		return err
	}
	return signData(data, MacProduct, out, version, notes, key)
}

func VerifyMacPackage(path string, key ed25519.PublicKey) (Release, []byte, error) {
	r, b, e := parseFor(path, key, MacProduct)
	if e != nil {
		return Release{}, nil, e
	}
	if e = VerifyMacArchive(b, r.Manifest.Version, key); e != nil {
		return Release{}, nil, e
	}
	return r, b, nil
}

// Accept exactly the app files produced by macbundle. The guide is not
// installed inside the signed bundle. All callers verify the signed package
// before staging. No archive name is allowed to choose a destination path.
func readBundle(data []byte, version string, key ed25519.PublicKey) (map[string][]byte, error) {
	if len(key) != ed25519.PublicKeySize || Order(version) < 0 || len(data) > MaxPayload {
		return nil, Invalid
	}
	want := map[string]string{"Mac快速上手.txt": ""}
	for _, rel := range []string{macExe, macInfo, "Contents/Resources/AppIcon.icns", "Contents/Resources/ThirdPartyNotices.txt", "Contents/_CodeSignature/CodeResources"} {
		want[macRoot+rel] = rel
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) != len(want) {
		return nil, Invalid
	}
	files := make(map[string][]byte)
	left := int64(MaxPayload)
	for _, file := range z.File {
		rel, ok := want[file.Name]
		if !ok || !file.Mode().IsRegular() || file.UncompressedSize64 > uint64(left) || file.UncompressedSize64 == 0 {
			return nil, Invalid
		}
		delete(want, file.Name)
		mode := os.FileMode(0644)
		if rel == macExe {
			mode = 0755
		}
		if file.Mode().Perm() != mode {
			return nil, Invalid
		}
		reader, err := file.Open()
		if err != nil {
			return nil, Invalid
		}
		b, err := io.ReadAll(io.LimitReader(reader, int64(file.UncompressedSize64)+1))
		closeErr := reader.Close()
		if err != nil || closeErr != nil || len(b) != int(file.UncompressedSize64) {
			return nil, Invalid
		}
		left -= int64(len(b))
		if rel != "" {
			files[rel] = b
		}
	}
	for k, v := range map[string]string{
		"CFBundleIdentifier": "app.suchuan.desktop", "CFBundleExecutable": "Suchuan",
		"CFBundleShortVersionString": version, "CFBundleVersion": version, "CFBundlePackageType": "APPL",
	} {
		if bytes.Count(files[macInfo], []byte("<key>"+k+"</key>")) != 1 ||
			!bytes.Contains(files[macInfo], []byte("<key>"+k+"</key><string>"+v+"</string>")) {
			return nil, Invalid
		}
	}
	exe := files[macExe]
	if !bytes.Contains(exe, []byte(hex.EncodeToString(key))) {
		return nil, Invalid
	}
	m, err := macho.NewFile(bytes.NewReader(exe))
	if err != nil {
		return nil, Invalid
	}
	defer m.Close()
	if m.Cpu != macho.CpuArm64 || m.Type != macho.TypeExec || m.Section("__text") == nil {
		return nil, Invalid
	}
	for _, load := range m.Loads {
		b := load.Raw()
		if len(b) >= 16 && m.ByteOrder.Uint32(b) == 0x1d {
			offset, size := int(m.ByteOrder.Uint32(b[8:])), int(m.ByteOrder.Uint32(b[12:]))
			if size >= 12 && offset > 0 && offset+size == len(exe) {
				return files, nil
			}
		}
	}
	return nil, Invalid
}

func VerifyMacArchive(data []byte, version string, key ed25519.PublicKey) error {
	_, err := readBundle(data, version, key)
	return err
}

func stageBundle(dir string, files map[string][]byte) error {
	if err := os.Mkdir(dir, 0755); err != nil {
		return err
	}
	for rel, data := range files {
		if !filepath.IsLocal(rel) {
			return Invalid
		}
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return err
		}
		mode := os.FileMode(0644)
		if rel == macExe {
			mode = 0755
		}
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		if _, err = f.Write(data); err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return checkBundle(dir, files)
}

func checkBundle(dir string, files map[string][]byte) error {
	for rel, want := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		st, e := os.Lstat(path)
		if e != nil || !st.Mode().IsRegular() || st.Size() != int64(len(want)) {
			return Invalid
		}
		got, e := readSmall(path, int64(len(want)))
		if e != nil || !bytes.Equal(got, want) {
			return Invalid
		}
	}
	return nil
}
