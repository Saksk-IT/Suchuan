package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"debug/pe"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"suchuan/internal/secure"
)

const universalProduct = "suchuan/windows-amd64+darwin-arm64/stable/v1"

// The outer signature binds the exact pair, including both independent v1
// signatures. A LAN client still receives just its native v1 payload.
type universal struct {
	win, mac       Release
	winRaw, macRaw []byte
}

func split(data []byte, key ed25519.PublicKey, version string) (universal, error) {
	var u universal
	if len(data) < 5 || len(data) > MaxPayload {
		return u, Invalid
	}
	n := int(binary.BigEndian.Uint32(data[:4]))
	if n == 0 || n >= len(data)-4 {
		return u, Invalid
	}
	u.winRaw, u.macRaw = data[4:4+n], data[4+n:]
	win, exe, e := parsePackage(u.winRaw, key, Product)
	if e != nil || win.Manifest.Version != version {
		return u, Invalid
	}
	mac, zip, e := parsePackage(u.macRaw, key, MacProduct)
	if e != nil || mac.Manifest.Version != version || VerifyMacArchive(zip, version, key) != nil {
		return u, Invalid
	}
	image, e := pe.NewFile(bytes.NewReader(exe))
	if e != nil {
		return u, Invalid
	}
	defer image.Close()
	h, ok := image.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || image.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || image.Characteristics&pe.IMAGE_FILE_DLL != 0 || h.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI || image.Section(".rsrc") == nil || !bytes.Contains(exe, []byte(hex.EncodeToString(key))) {
		return u, Invalid
	}
	u.win, u.mac = win, mac
	return u, nil
}
func SignUniversal(winPath, macPath, out, version, notes string, key ed25519.PrivateKey) error {
	a, e := readSmall(winPath, MaxPayload-4)
	if e != nil {
		return e
	}
	b, e := readSmall(macPath, MaxPayload-4-int64(len(a)))
	if e != nil {
		return e
	}
	data := make([]byte, 4, 4+len(a)+len(b))
	binary.BigEndian.PutUint32(data, uint32(len(a)))
	data = append(append(data, a...), b...)
	if _, e = split(data, key.Public().(ed25519.PublicKey), version); e != nil {
		return e
	}
	return signData(data, universalProduct, out, version, notes, key)
}
func parseUniversal(raw []byte, k ed25519.PublicKey) (universal, error) {
	outer, payload, e := parsePackage(raw, k, universalProduct)
	if e != nil {
		return universal{}, e
	}
	return split(payload, k, outer.Manifest.Version)
}

// Repeating the same import is safe. Never replace a newer or conflicting
// pending release, even if an older running instance has stale state.
func stageNative(path string, raw []byte, r Release, k ed25519.PublicKey) error {
	if old, _, err := parseFor(path, k, r.Manifest.Product); err == nil {
		if old.Manifest.Version == r.Manifest.Version && old.Manifest.SHA256 == r.Manifest.SHA256 {
			return nil
		}
		if Order(old.Manifest.Version) >= Order(r.Manifest.Version) {
			return Old
		}
	}
	return secure.Atomic(path, raw)
}
func (m *Manager) importUniversal(ctx context.Context, u universal) (string, Release, error) {
	if ctx.Err() != nil {
		return "", Release{}, ctx.Err()
	}
	if m.product == MacProduct {
		if !m.allowed(u.mac) {
			return "", Release{}, Old
		}
		return "ready", u.mac, stageNative(m.pending(), u.macRaw, u.mac, m.key)
	}
	same := u.win.Manifest.Version == m.version
	if !m.allowed(u.win) && !same {
		return "", Release{}, Old
	}
	if same {
		// Only the installed and health-checked version may be shared.
		cur, _, e := Parse(m.shared(), m.key)
		if e != nil || cur.Manifest.Version != m.version || cur.Manifest.SHA256 != u.win.Manifest.SHA256 {
			return "", Release{}, Old
		}
	}
	old, e := readSmall(m.relayPath(), MaxPayload+8193)
	if e != nil && !os.IsNotExist(e) {
		return "", Release{}, e
	}
	if e = stageNative(m.relayPath(), u.macRaw, u.mac, m.key); e != nil {
		return "", Release{}, e
	}
	if !same {
		if e = stageNative(m.pending(), u.winRaw, u.win, m.key); e != nil {
			// Undo the relay change if Windows staging failed.
			if bytes.Equal(old, u.macRaw) {
				return "", Release{}, e
			}
			if old != nil {
				e = errors.Join(e, secure.Atomic(m.relayPath(), old))
			} else {
				e = errors.Join(e, os.Remove(m.relayPath()))
			}
			return "", Release{}, e
		}
	}
	m.mu.Lock()
	m.state.MacRelay = u.mac.Manifest.Version
	m.mu.Unlock()
	if same {
		return "relay", Release{}, nil
	}
	return "ready", u.win, nil
}

// Publish verifies before touching the developer's update directory. The two
// staged files are also readable by an already-installed 0.1.2 bootstrap.
func Publish(path, version, dir string, key ed25519.PublicKey) error {
	raw, e := readSmall(path, MaxPayload+8193)
	if e != nil {
		return e
	}
	u, e := parseUniversal(raw, key)
	if e != nil || u.win.Manifest.Version != version {
		return Invalid
	}
	if dir == "" {
		return nil
	} // verification only
	up := filepath.Join(dir, "Updates")
	installed, e := os.ReadFile(filepath.Join(up, "installed"))
	if e != nil || Order(string(installed)) < 0 {
		return errors.New("无法确认开发端的已安装版本，请先启动已安装的速传")
	}
	m := managerForProduct(dir, nil, key, nil, nil, string(installed), Product)
	if _, _, e = m.importUniversal(context.Background(), u); e != nil {
		return e
	}
	for _, x := range []struct {
		path string
		r    Release
	}{{m.relayPath(), u.mac}, {m.pending(), u.win}} {
		if x.r.Manifest.Product == Product && m.version == version {
			x.path = m.shared()
		}
		got, _, err := parseFor(x.path, key, x.r.Manifest.Product)
		if err != nil || got.Manifest.SHA256 != x.r.Manifest.SHA256 || got.Manifest.Version != version {
			return Invalid
		}
	}
	if m.version == version {
		return nil
	}
	return secure.Atomic(filepath.Join(up, "publisher-ready"), []byte(u.win.Manifest.SHA256))
}

// A local publisher writes this marker last. Reading a marker alone never
// authorizes installation. Always verify both signatures and both payloads.
func (m *Manager) loadPublished() {
	path := filepath.Join(m.dir, "publisher-ready")
	hash, e := readSmall(path, 64)
	if e != nil || len(hash) != 64 {
		return
	}
	m.mu.Lock()
	if m.cancel != nil || m.state.Stage == "ready" {
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	w, _, e := Parse(m.pending(), m.key)
	if e != nil || !m.allowed(w) || w.Manifest.SHA256 != string(hash) {
		return
	}
	mac, _, e := VerifyMacPackage(m.relayPath(), m.key)
	if e != nil || mac.Manifest.Version != w.Manifest.Version {
		return
	}
	if _, ok := m.begin("verify"); !ok {
		return
	}
	m.mu.Lock()
	m.state.MacRelay = mac.Manifest.Version
	m.mu.Unlock()
	m.finish("ready", w, "", nil)
}
