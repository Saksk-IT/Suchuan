package secure

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"suchuan/internal/cocoa"
)

var testIdentities sync.Map

// Identity uses the login keychain. The file-based macOS keychain works with
// ad hoc builds without a team provisioning profile. Never fall back to disk.
func Identity(dir string) (ed25519.PrivateKey, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if testing.Testing() {
		// Loopback tests must not create or prompt for real keychain items.
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		v, _ := testIdentities.LoadOrStore(dir, key)
		return v.(ed25519.PrivateKey), nil
	}
	h, err := cocoa.Framework("Security")
	if err != nil {
		return nil, err
	}
	defer cocoa.Pool()()
	var find, add func(objc.ID, *objc.ID) int32
	purego.RegisterLibFunc(&find, h, "SecItemCopyMatching")
	purego.RegisterLibFunc(&add, h, "SecItemAdd")
	var lookup func(uintptr, string) *objc.ID
	purego.RegisterLibFunc(&lookup, purego.RTLD_DEFAULT, "dlsym")
	names := []string{"kSecClass", "kSecClassGenericPassword", "kSecAttrAccount", "kSecAttrService", "kSecReturnData", "kSecValueData", "kSecAttrLabel"}
	keys := map[string]objc.ID{}
	for _, s := range names {
		v := lookup(h, s)
		if v == nil || *v == 0 {
			return nil, errors.New("无法读取钥匙串参数")
		}
		keys[s] = *v
	}
	q := cocoa.Class("NSMutableDictionary").Send(cocoa.Sel("dictionary"))
	set := func(k string, v objc.ID) { q.Send(cocoa.Sel("setObject:forKey:"), v, keys[k]) }
	set("kSecClass", keys["kSecClassGenericPassword"])
	set("kSecAttrService", cocoa.Str("app.suchuan.desktop.identity"))
	set("kSecAttrAccount", cocoa.Str(fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.Clean(dir))))))
	set("kSecReturnData", cocoa.Class("NSNumber").Send(cocoa.Sel("numberWithBool:"), true))
	var data objc.ID
	switch status := find(q, &data); status {
	case 0:
		defer data.Send(cocoa.Sel("release"))
		seed := cocoa.Bytes(data, ed25519.SeedSize)
		defer clear(seed)
		if len(seed) != ed25519.SeedSize {
			return nil, errors.New("钥匙串中的设备密钥已损坏")
		}
		return ed25519.NewKeyFromSeed(seed), nil
	case -25300: // errSecItemNotFound
		if _, e := os.Stat(filepath.Join(dir, "devices.json")); !os.IsNotExist(e) {
			return nil, errors.New("找不到原设备密钥，请检查登录钥匙串")
		}
		_, key, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			return nil, e
		}
		seed := key.Seed()
		defer clear(seed)
		q.Send(cocoa.Sel("removeObjectForKey:"), keys["kSecReturnData"])
		set("kSecAttrLabel", cocoa.Str("速传 · 本机设备身份"))
		set("kSecValueData", cocoa.Data(seed))
		if status = add(q, nil); status != 0 {
			return nil, fmt.Errorf("无法保存设备密钥 (%d)", status)
		}
		return key, nil
	default:
		return nil, fmt.Errorf("无法读取登录钥匙串 (%d)", status)
	}
}
