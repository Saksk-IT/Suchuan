package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"suchuan/internal/secure"
)

func PublisherKey(create bool) (ed25519.PrivateKey, error) {
	return secure.Key(filepath.Join(os.Getenv("LOCALAPPDATA"), "SuchuanPublisher", "release-key.dpapi"), create)
}

func (m *Manager) Prepare(hidden bool) error {
	if m.State().Stage != "ready" {
		return Invalid
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.HasPrefix(exe, `\\`) {
		return Invalid
	}
	r, _, err := Parse(m.pending(), m.key)
	if err != nil || !m.allowed(r) || r != m.State().Candidate {
		return Invalid
	}
	data, err := readSmall(exe, MaxPayload)
	if err != nil {
		return err
	}
	helper := filepath.Join(m.dir, "install-helper.exe")
	if err = secure.Atomic(helper, data); err != nil {
		return err
	}
	// Confirm that the directory is writable before the running app exits.
	probe, err := os.CreateTemp(filepath.Dir(exe), ".sc-check-")
	if err != nil {
		return err
	}
	probe.Close()
	os.Remove(probe.Name())
	cmd := exec.Command(helper, "--apply", strconv.Itoa(os.Getpid()), exe, strconv.FormatBool(hidden))
	if err = cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
func HealthEvent(name string, signal bool) (windows.Handle, error) {
	if len(name) != 32 {
		return 0, Invalid
	}
	if _, err := hex.DecodeString(name); err != nil {
		return 0, Invalid
	}
	key, _ := windows.UTF16PtrFromString(`Local\SuchuanHealth-` + name)
	if signal {
		h, e := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, key)
		if e != nil {
			return 0, e
		}
		defer windows.CloseHandle(h)
		return 0, windows.SetEvent(h)
	}
	return windows.CreateEvent(nil, 1, 0, key)
}
func waitExit(pid int) error {
	h, e := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(e, windows.ERROR_INVALID_PARAMETER) {
		return nil
	}
	if e != nil {
		return e
	}
	defer windows.CloseHandle(h)
	r, e := windows.WaitForSingleObject(h, 15000)
	if e != nil || r != windows.WAIT_OBJECT_0 {
		return Invalid
	}
	return nil
}
func Apply(args []string) error {
	if len(args) != 3 {
		return Invalid
	}
	pid, e := strconv.Atoi(args[0])
	if e != nil || pid <= 0 {
		return Invalid
	}
	target := args[1]
	if !filepath.IsAbs(target) || !strings.EqualFold(filepath.Ext(target), ".exe") || strings.HasPrefix(target, `\\`) {
		return Invalid
	}
	self, e := os.Executable()
	if e != nil || strings.EqualFold(target, self) {
		return Invalid
	}
	dir := filepath.Join(DefaultDir(), "Updates")
	if !strings.EqualFold(filepath.Dir(self), dir) {
		return Invalid
	}
	parent, e := readSmall(self, MaxPayload)
	if e != nil {
		return e
	}
	orig, e := readSmall(target, MaxPayload)
	if e != nil || !bytes.Equal(orig, parent) {
		return Invalid
	}
	r, payload, e := Parse(filepath.Join(dir, pendingName), Public())
	if e != nil || Order(r.Manifest.Version) <= Order(Version) {
		return Invalid
	}
	for _, name := range []string{"failed", "installed"} {
		if b, e := os.ReadFile(filepath.Join(dir, name)); e == nil && Order(r.Manifest.Version) <= Order(string(b)) {
			return Old
		}
	}
	flags := []string{}
	if args[2] == "true" {
		flags = append(flags, "--tray")
	}
	if e = waitExit(pid); e != nil {
		return e
	}
	return switchVersion(target, dir, orig, payload, r, flags, func() bool {
		var nonce [16]byte
		rand.Read(nonce[:])
		id := hex.EncodeToString(nonce[:])
		h, e := HealthEvent(id, false)
		if e != nil {
			return false
		}
		defer windows.CloseHandle(h)
		cmd := exec.Command(target, append(flags, "--health", id)...)
		if cmd.Start() != nil {
			return false
		}
		proc, openErr := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(cmd.Process.Pid))
		var result uint32
		var err error
		if openErr == nil {
			defer windows.CloseHandle(proc)
			result, err = windows.WaitForMultipleObjects([]windows.Handle{h, proc}, false, 30000)
		} else {
			result, err = windows.WaitForSingleObject(h, 30000)
		}
		if err == nil && result == windows.WAIT_OBJECT_0 {
			cmd.Process.Release()
			return true
		}
		cmd.Process.Kill()
		cmd.Wait()
		return false
	}, func() { exec.Command(target, append(flags, "--recovered")...).Start() })
}

// Only the exact current executable is eligible for replacement. Use a
// same-volume atomic rename and retain a private fallback until health passes.
func switchVersion(target, dir string, orig, payload []byte, r Release, flags []string, healthy func() bool, restart func()) error {
	success := false
	defer func() {
		if !success {
			secure.Atomic(filepath.Join(dir, "failed"), []byte(r.Manifest.Version))
			restart()
		}
	}()
	if !matches(r, payload) {
		return Invalid
	}
	now, err := readSmall(target, MaxPayload)
	if err != nil || !bytes.Equal(orig, now) {
		// Do not replace or start a target changed by another process.
		success = true
		return Invalid
	}
	backup := filepath.Join(dir, "previous.exe")
	if err := secure.Atomic(backup, orig); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".suchuan-*.exe")
	if err != nil {
		return err
	}
	path := tmp.Name()
	defer os.Remove(path)
	_, err = tmp.Write(payload)
	if err == nil {
		err = tmp.Sync()
	}
	ce := tmp.Close()
	if err != nil || ce != nil || verifyPE(path) != nil {
		return Invalid
	}
	b, e := readSmall(path, MaxPayload)
	if e != nil || !matches(r, b) {
		return Invalid
	}
	for j := 0; j < 20; j++ {
		err = os.Rename(path, target)
		if err == nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		return err
	}
	if healthy() {
		success = true
		return nil
	}
	secure.Atomic(filepath.Join(dir, "failed"), []byte(r.Manifest.Version))
	for j := 0; j < 20; j++ {
		err = secure.Atomic(target, orig)
		if err == nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		success = true
		return err
	}
	return errors.New("新版本未通过启动检查，已恢复上一版")
}
