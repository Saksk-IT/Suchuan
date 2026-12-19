//go:build windows && amd64

package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Run copies of this test process with disposable public keys, package, data
// and executable in the test's private directory. Never install the real app.
func TestMain(m *testing.M) {
	if os.Getenv("SUCHUAN_TEST_UPDATE_PROCESS") == "" {
		os.Exit(m.Run())
	}
	PublicHex = os.Getenv("SUCHUAN_TEST_UPDATE_PROCESS")
	args := os.Args[1:]
	if len(args) == 0 {
		os.Exit(7)
	}
	switch args[0] {
	case "--prepare":
		mgr := New(DefaultDir(), nil, nil, func(string) {})
		if mgr.DeferInstall() != nil || !mgr.NextStart() || mgr.Prepare(true) != nil {
			os.Exit(2)
		}
	case "--apply":
		e := Apply(args[1:])
		result := "ok"
		if e != nil {
			result = e.Error()
		}
		if os.WriteFile(filepath.Join(DefaultDir(), "result"), []byte(result), 0600) != nil {
			os.Exit(3)
		}
	case "--tray":
		if len(args) == 2 && args[1] == "--recovered" {
			os.WriteFile(filepath.Join(DefaultDir(), "restored"), []byte("ok"), 0600)
			return
		}
		if len(args) != 3 || args[1] != "--health" || os.Getenv("SUCHUAN_TEST_FAIL") == "true" {
			os.Exit(4)
		}
		Version = "1.2.3"
		mgr := New(DefaultDir(), nil, nil, func(string) {})
		if mgr.Promote() != nil || !mgr.State().Shared {
			os.Exit(5)
		}
		if _, err := HealthEvent(args[2], true); err != nil {
			os.Exit(6)
		}
	default:
		os.Exit(7)
	}
}

func TestInstallerProcess(t *testing.T) {
	for _, mode := range []string{"healthy", "rollback"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "Suchuan", "Updates")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			exe, _ := os.Executable()
			old, err := os.ReadFile(exe)
			if err != nil {
				t.Fatal(err)
			}
			next := append(bytes.Clone(old), []byte("new release")...)
			target := filepath.Join(root, "速传 测试.exe")
			source := filepath.Join(root, "new.exe")
			if os.WriteFile(target, old, 0700) != nil || os.WriteFile(source, next, 0700) != nil {
				t.Fatal("write test exe")
			}
			pub, priv, _ := ed25519.GenerateKey(rand.Reader)
			if err = Sign(source, filepath.Join(dir, "pending.scup"), "1.2.3", "test", priv); err != nil {
				t.Fatal(err)
			}
			// Avoid inheriting the parent's output pipe in the detached helper.
			cmd := exec.Command(target, "--prepare")
			cmd.Env = append(os.Environ(), "LOCALAPPDATA="+root, "SUCHUAN_TEST_UPDATE_PROCESS="+hex.EncodeToString(pub))
			if mode == "rollback" {
				cmd.Env = append(cmd.Env, "SUCHUAN_TEST_FAIL=true")
			}
			if err = cmd.Run(); err != nil {
				t.Fatal(err)
			}
			waitFile := func(name string) string {
				t.Helper()
				for end := time.Now().Add(12 * time.Second); time.Now().Before(end); {
					if b, e := os.ReadFile(filepath.Join(root, "Suchuan", name)); e == nil && len(b) > 0 {
						return string(b)
					}
					time.Sleep(30 * time.Millisecond)
				}
				t.Fatalf("no %s from installer", name)
				return ""
			}
			result := waitFile("result")
			if mode == "rollback" && (!strings.Contains(result, "已恢复") || waitFile("restored") != "ok") {
				t.Fatalf("rollback: %s", result)
			}
			got, err := os.ReadFile(target)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "healthy" {
				if result != "ok" || !bytes.Equal(got, next) {
					t.Fatal(result)
				}
				if _, _, err := Parse(filepath.Join(dir, "current.scup"), pub); err != nil {
					t.Fatal(err)
				}
				if _, e := os.Stat(filepath.Join(dir, "next-start")); !os.IsNotExist(e) {
					t.Fatal("stale schedule")
				}
			} else {
				if !bytes.Equal(got, old) {
					t.Fatal("wrong recovery executable")
				}
				mgr := newManager(filepath.Join(root, "Suchuan"), nil, pub, nil, func(string) {})
				if mgr.State().Stage == "ready" || mgr.blocked != Order("1.2.3") {
					t.Fatal("repeated automatic install")
				}
			}
			// Allow the detached child to release its image before TempDir cleanup.
			time.Sleep(120 * time.Millisecond)
		})
	}
}
