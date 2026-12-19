//go:build windows && amd64

package clip

import (
	"testing"
	"unsafe"
)

func TestWin64DescriptorLayout(t *testing.T) {
	if unsafe.Sizeof(format{}) != 32 || unsafe.Sizeof(storage{}) != 24 {
		t.Fatal("Win64 layout")
	}
	files := []Entry{{Path: "测试", Dir: true}, {Path: "测试\\你好.txt", Size: 1<<33 + 99}}
	b := descriptors(files)
	if len(b) != 1188 || le.Uint32(b[660:]) != 2 || le.Uint32(b[664:]) != 99 {
		t.Fatal("file descriptor")
	}
}
