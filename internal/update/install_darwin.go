package update

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

const healthArg = "--suchuan-update-check"

func macTarget() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	target := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	if !filepath.IsAbs(target) || filepath.Ext(target) != ".app" || exe != filepath.Join(target, macExe) {
		return "", Invalid
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil || resolved != exe {
		return "", Invalid
	}
	return target, nil
}

func verifyCode(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", path).Run() != nil {
		return Invalid
	}
	return nil
}

// No external argument can specify an installation path. Use the live app's
// own location and stage a sibling on the same volume, without elevation.
func (m *Manager) InstallMac(stop func()) (bool, error) {
	s := m.State()
	if m.product != MacProduct || s.Stage != "ready" {
		return false, Invalid
	}
	r, data, err := parseFor(m.pending(), m.key, MacProduct)
	if err != nil || !m.allowed(r) || s.Candidate != r {
		return false, Invalid
	}
	files, err := readBundle(data, r.Manifest.Version, m.key)
	if err != nil {
		return false, err
	}
	target, err := macTarget()
	if err != nil || verifyCode(target) != nil {
		return false, Invalid
	}
	original, err := os.Lstat(target)
	if err != nil || !original.IsDir() {
		return false, Invalid
	}
	temp, err := os.MkdirTemp(filepath.Dir(target), ".suchuan-upgrade-")
	if err != nil {
		return false, err
	}
	staged := filepath.Join(temp, "速传.app")
	// A failed second swap must leave the backup in place for recovery.
	preserve := false
	defer func() {
		if !preserve {
			os.RemoveAll(temp)
		}
	}()
	if err = stageBundle(staged, files); err != nil {
		return false, err
	}
	if err = verifyCode(staged); err != nil {
		return false, err
	}
	current, err := os.Lstat(target)
	if err != nil || !os.SameFile(current, original) {
		return false, Invalid
	}
	exchange := func(a, b string) error { return unix.RenamexNp(a, b, unix.RENAME_SWAP) }
	stopped := false
	swapped, err := swapAndCheck(target, staged, m.dir, r.Manifest.Version, exchange, func() bool {
		if checkBundle(target, files) != nil {
			return false
		}
		stop()
		stopped = true
		return startAndCheck(filepath.Join(target, macExe))
	})
	if err != nil && swapped {
		preserve = true
		return stopped, err
	}
	if err != nil && stopped {
		// The previous bundle has been restored. Do not pass a health flag
		// or allow an immediate retry of the failed version.
		if verifyCode(target) != nil {
			return true, Invalid
		}
		cmd := exec.Command(filepath.Join(target, macExe))
		if e := cmd.Start(); e != nil {
			return true, e
		}
		cmd.Process.Release()
	}
	return stopped, err
}

func startAndCheck(exe string) bool {
	reader, writer, err := os.Pipe()
	if err != nil {
		return false
	}
	defer reader.Close()
	cmd := exec.Command(exe, healthArg)
	cmd.ExtraFiles = []*os.File{writer}
	err = cmd.Start()
	writer.Close()
	if err != nil {
		return false
	}
	// Allow time for a macOS keychain prompt after replacing an ad hoc app.
	ready := make(chan bool, 1)
	go func() {
		var b [1]byte
		_, err := io.ReadFull(reader, b[:])
		ready <- err == nil && b[0] == 1
	}()
	select {
	case ok := <-ready:
		if ok {
			cmd.Process.Release()
			return true
		}
	case <-time.After(2 * time.Minute):
	}
	cmd.Process.Kill()
	cmd.Wait()
	return false
}

// Called once, on the first ready notification from our local WebKit UI.
func (m *Manager) ConfirmMacStartup() error {
	if len(os.Args) != 2 || os.Args[1] != healthArg {
		return nil
	}
	pipe := os.NewFile(3, "update-check")
	if pipe == nil {
		return Invalid
	}
	defer pipe.Close()
	st, err := pipe.Stat()
	if err != nil || st.Mode()&os.ModeNamedPipe == 0 || m.product != MacProduct {
		return Invalid
	}
	r, b, err := parseFor(m.pending(), m.key, MacProduct)
	if err != nil || m.version != r.Manifest.Version {
		return Invalid
	}
	files, err := readBundle(b, m.version, m.key)
	if err != nil {
		return err
	}
	target, err := macTarget()
	if err != nil || checkBundle(target, files) != nil || verifyCode(target) != nil {
		return Invalid
	}
	if err = m.promoteVerified(); err != nil {
		return err
	}
	if _, err = pipe.Write([]byte{1}); err != nil {
		return errors.New("无法确认更新已启动")
	}
	return nil
}
