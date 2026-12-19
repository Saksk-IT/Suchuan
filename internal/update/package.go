// Package update verifies signed GitHub Releases and stages only native assets.
package update

import (
	"crypto/ed25519"
	"crypto/sha256"
	"debug/pe"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"suchuan/internal/secure"
)

//go:embed VERSION
var versionText string

//go:embed release-public.txt
var PublicHex string

var Version = strings.TrimSpace(versionText)

const MaxPayload = 128 << 20
const Product = "suchuan/windows-amd64/github/v1"
const MacProduct = "suchuan/darwin-arm64/github/v1"

var Invalid = errors.New("更新包签名、版本或文件校验未通过")
var Old = errors.New("版本过旧或已被标为启动异常")
var Offline = errors.New("无法访问 GitHub，请稍后重试")

type Manifest struct {
	Product, Version, SHA256 string
	Size, Expires            int64
	Notes                    string
}
type Release struct {
	Manifest  Manifest
	Signature string
}

func Order(s string) int64 {
	a := strings.Split(s, ".")
	if len(a) != 3 {
		return -1
	}
	var n int64
	for _, t := range a {
		x, e := strconv.ParseUint(t, 10, 16)
		if e != nil || strconv.FormatUint(x, 10) != t {
			return -1
		}
		n = n*65536 + int64(x)
	}
	return n
}
func (r Release) valid(key ed25519.PublicKey) bool {
	return r.validFor(key, Product)
}
func (r Release) validFor(key ed25519.PublicKey, product string) bool {
	m := r.Manifest
	sig, e := hex.DecodeString(r.Signature)
	if e != nil || len(key) != 32 || len(sig) != 64 {
		return false
	}
	if (product != Product && product != MacProduct) || m.Product != product || m.Size <= 0 || m.Size > MaxPayload || len(m.Notes) > 1024 || len(m.SHA256) != 64 || m.Expires <= time.Now().Unix() || Order(m.Version) < 0 {
		return false
	}
	digest, err := hex.DecodeString(m.SHA256)
	raw, e := json.Marshal(m)
	return e == nil && err == nil && len(digest) == sha256.Size && ed25519.Verify(key, raw, sig)
}
func verifyPE(path string) error {
	f, e := pe.Open(path)
	if e != nil {
		return Invalid
	}
	defer f.Close()
	if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || f.Characteristics&pe.IMAGE_FILE_DLL != 0 {
		return Invalid
	}
	return nil
}
func readSmall(path string, max int64) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, max+1))
	if e != nil || int64(len(b)) > max {
		return nil, Invalid
	}
	return b, nil
}

// SignAsset binds a normal release asset to its platform, version and expiry.
// No private key or executable is included in the published JSON index.
func SignAsset(data []byte, product, version, notes string, key ed25519.PrivateKey) (Release, error) {
	if len(key) != ed25519.PrivateKeySize {
		return Release{}, Invalid
	}
	hash := sha256.Sum256(data)
	m := Manifest{product, version, hex.EncodeToString(hash[:]), int64(len(data)), time.Now().AddDate(1, 0, 0).Unix(), notes}
	raw, e := json.Marshal(m)
	if e != nil {
		return Release{}, e
	}
	r := Release{m, hex.EncodeToString(ed25519.Sign(key, raw))}
	if !r.validFor(key.Public().(ed25519.PublicKey), product) {
		return Release{}, Invalid
	}
	return r, nil
}

// The local restart helper re-verifies the same metadata and bytes in one
// atomic cache file. This file is never accepted as an external update source.
func savePackage(path string, r Release, data []byte) error {
	h, e := json.Marshal(r)
	if e != nil || len(h) > 8192 {
		return Invalid
	}
	return secure.Atomic(path, append(append(h, '\n'), data...))
}
func Parse(path string, key ed25519.PublicKey) (Release, []byte, error) {
	return parseFor(path, key, Product)
}
func parseFor(path string, key ed25519.PublicKey, product string) (Release, []byte, error) {
	var r Release
	b, e := readSmall(path, MaxPayload+8193)
	if e != nil {
		return r, nil, e
	}
	return parsePackage(b, key, product)
}
func parsePackage(b []byte, key ed25519.PublicKey, product string) (Release, []byte, error) {
	var r Release
	i := 0
	for i < 8193 && i < len(b) && b[i] != '\n' {
		i++
	}
	if i > 8192 || i >= len(b) || json.Unmarshal(b[:i], &r) != nil || !r.validFor(key, product) {
		return r, nil, Invalid
	}
	data := b[i+1:]
	if !matches(r, data) {
		return r, nil, Invalid
	}
	return r, data, nil
}
func matches(r Release, data []byte) bool {
	digest := sha256.Sum256(data)
	return int64(len(data)) == r.Manifest.Size && hex.EncodeToString(digest[:]) == r.Manifest.SHA256
}
func Public() ed25519.PublicKey { b, _ := hex.DecodeString(strings.TrimSpace(PublicHex)); return b }
func DefaultDir() string        { return filepath.Join(os.Getenv("LOCALAPPDATA"), "Suchuan") }
