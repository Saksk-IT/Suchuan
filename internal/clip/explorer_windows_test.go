//go:build windows && amd64

package clip

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func method(obj uintptr, i int, args ...uintptr) uintptr {
	var table, fn uintptr
	moveMem.Call(uintptr(unsafe.Pointer(&table)), obj, 8)
	moveMem.Call(uintptr(unsafe.Pointer(&fn)), table+uintptr(i)*8, 8)
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

// Hand the offer to the drop target that Explorer uses for a folder. This needs
// no clipboard. Explorer must keep streaming each file and must not start the
// blocking CF_HDROP download, even though it asks for that format first.
func TestExplorerKeepsStreaming(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := ole.NewProc("OleInitialize").Call(0)
	if int32(hr) < 0 {
		t.Fatalf("OLE: %x", hr)
	}
	defer ole.NewProc("OleUninitialize").Call()
	initFormats()
	asked := 0
	asks := explorerAsks
	defer func() { explorerAsks = asks }()
	explorerAsks = func() bool { asked++; return true }

	src, dst := t.TempDir(), t.TempDir()
	data := bytes.Repeat([]byte("资料"), 5000)
	it := Item{Kind: Files}
	var local []string
	for _, name := range []string{"一.txt", "二.txt"} {
		path := filepath.Join(src, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		local = append(local, path)
		it.Files = append(it.Files, Entry{Path: name, Size: int64(len(data))})
	}
	pulls, drops := 0, 0
	it.Pull = func(i int) (string, error) { pulls++; return local[i], nil }
	it.Drop = func() ([]string, error) { drops++; return local, nil }
	obj := newObject(it)
	defer obj.release()

	var pidl, folder, target uintptr
	path := wstr(dst)
	iFolder := windows.GUID{Data1: 0x214e6, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iTarget := windows.GUID{Data1: 0x122, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	shell.NewProc("SHParseDisplayName").Call(uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&pidl)), 0, 0)
	if pidl == 0 {
		t.Skip("no shell namespace")
	}
	defer ole.NewProc("CoTaskMemFree").Call(pidl)
	shell.NewProc("SHBindToObject").Call(0, pidl, 0, uintptr(unsafe.Pointer(&iFolder)), uintptr(unsafe.Pointer(&folder)))
	if folder == 0 {
		t.Skip("no shell folder")
	}
	defer method(folder, 2)
	method(folder, 8, 0, uintptr(unsafe.Pointer(&iTarget)), uintptr(unsafe.Pointer(&target)))
	if target == 0 {
		t.Skip("no shell drop target")
	}
	defer method(target, 2)

	const copyEffect, leftButton = 1, 1
	self := uintptr(unsafe.Pointer(obj))
	effect := uint32(copyEffect)
	if hr := method(target, 3, self, leftButton, 0, uintptr(unsafe.Pointer(&effect))); int32(hr) < 0 || effect != copyEffect {
		t.Fatalf("DragEnter: %#x, effect %d", hr, effect)
	}
	if pulls != 0 {
		t.Fatal("file read before paste")
	}
	if hr := method(target, 6, self, leftButton, 0, uintptr(unsafe.Pointer(&effect))); int32(hr) < 0 {
		t.Fatalf("Drop: %#x", hr)
	}
	complete := func() bool {
		for _, f := range it.Files {
			if got, err := os.ReadFile(filepath.Join(dst, f.Path)); err != nil || !bytes.Equal(got, data) {
				return false
			}
		}
		return true
	}
	var msg WinMessage
	for end := time.Now().Add(10 * time.Second); !complete() && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		for {
			if r, _, _ := user.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1); r == 0 {
				break
			}
			user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
	if !complete() || pulls != 2 || drops != 0 {
		t.Fatalf("streamed copy: complete %v, pulls %d, drops %d", complete(), pulls, drops)
	}
	t.Logf("shell copied 2 streamed files and was refused CF_HDROP %d times", asked)
}

func TestExplorerProcess(t *testing.T) {
	if isExplorer(windows.GetCurrentProcessId()) || isExplorer(0) {
		t.Fatal("mistook another process for Explorer")
	}
	var pid uint32
	h, _, _ := user.NewProc("GetShellWindow").Call()
	if h == 0 {
		t.Skip("no desktop shell")
	}
	windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
	if !isExplorer(pid) {
		t.Fatal("desktop shell not recognised")
	}
}
