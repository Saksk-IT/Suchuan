// Copied into the last public client's internal/update package by the read-only
// verification job. Exercise its actual updater and embedded public key without
// changing the user's installation, clipboard, identity or preferences.
package update

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPreviousClientUpgrade(t *testing.T) {
	target := os.Getenv("VERSION_INPUT")
	if Version != os.Getenv("PREVIOUS_VERSION") || Order(target) <= Order(Version) {
		t.Fatal("unexpected upgrade pair", Version, target)
	}
	for _, product := range []string{Product, MacProduct} {
		t.Run(product, func(t *testing.T) {
			root := t.TempDir()
			prefs := func() (bool, int) { return true, 1 }
			m := managerForProduct(root, Public(), prefs, nil, Version, product)
			defer m.Stop()
			m.Check()
			for end := time.Now().Add(3 * time.Minute); time.Now().Before(end); {
				s := m.State()
				if s.Stage == "error" {
					t.Fatal(s.Message)
				}
				if s.Stage == "ready" {
					break
				}
				time.Sleep(150 * time.Millisecond)
			}
			s := m.State()
			if s.Stage != "ready" || s.Candidate.Manifest.Version != target || s.Percent != 100 {
				t.Fatal("expected downloaded update", target, s.Stage, s.Message)
			}
			r, b, err := parseFor(m.pending(), Public(), product)
			if err != nil || r != s.Candidate {
				t.Fatal("old client failed to verify staged update", err)
			}
			name := filepath.Base(assetURL(r))
			expected, err := os.ReadFile(filepath.Join(os.Getenv("SUCHUAN_RELEASE_DIR"), name))
			if err != nil || !bytes.Equal(b, expected) {
				t.Fatal("different downloaded bytes", err)
			}
			afterRestart := managerForProduct(root, Public(), prefs, nil, Version, product)
			defer afterRestart.Stop()
			if afterRestart.State().Stage != "ready" {
				t.Fatal("lost staged update on restart")
			}
			t.Logf("%s -> %s: %s verified, %d bytes staged", Version, target, name, len(b))
		})
	}
}
