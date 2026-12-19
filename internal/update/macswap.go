package update

import (
	"errors"
	"os"
	"path/filepath"

	"suchuan/internal/secure"
)

// The running process watches its replacement. The original app remains at
// staged until the new process has opened its UI and accepted its package.
// Do not clean up either directory if an outside change prevents rollback.
func swapAndCheck(target, staged, dir, version string, swap func(string, string) error, healthy func() bool) (bool, error) {
	original, e := os.Lstat(target)
	if e != nil || !original.IsDir() {
		return false, Invalid
	}
	candidate, e := os.Lstat(staged)
	if e != nil || !candidate.IsDir() || os.SameFile(candidate, original) {
		return false, Invalid
	}
	if e = swap(target, staged); e != nil {
		return false, e
	}
	if healthy() {
		return true, nil
	}
	markerErr := secure.Atomic(filepath.Join(dir, "failed"), []byte(version))
	now, e1 := os.Lstat(target)
	prev, e2 := os.Lstat(staged)
	if e1 != nil || e2 != nil || !os.SameFile(now, candidate) || !os.SameFile(prev, original) || swap(target, staged) != nil {
		return true, errors.New("自动恢复失败，请保留更新目录中的旧版并手动重新安装")
	}
	if markerErr != nil {
		return true, markerErr
	}
	return false, errors.New("新版未通过启动检查，已恢复上一版")
}
