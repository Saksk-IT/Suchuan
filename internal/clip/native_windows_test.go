//go:build windows && amd64

package clip

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The clipboard belongs to a window station. Use a helper process, require a
// newly created noninteractive station, and fail closed before touching data.
func TestPrivateClipboard(t *testing.T) {
	if os.Getenv("SUCHUAN_CLIPBOARD_TEST_CHILD") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestPrivateClipboard$", "-test.v", "-test.timeout=20s")
		cmd.Env = append(os.Environ(), "SUCHUAN_CLIPBOARD_TEST_CHILD=1")
		b, err := cmd.CombinedOutput()
		if bytes.Contains(b, []byte("--- SKIP:")) {
			t.Skip(string(b))
		}
		t.Log(string(b))
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	runtime.LockOSThread()
	call := func(name string, args ...uintptr) uintptr {
		t.Helper()
		v, _, e := user.NewProc(name).Call(args...)
		if v == 0 {
			t.Fatalf("%s failed: %v", name, e)
		}
		return v
	}
	prev := call("GetProcessWindowStation")
	name := wstr(fmt.Sprintf("SuchuanTest-%d", os.Getpid()))
	st, _, e := user.NewProc("CreateWindowStationW").Call(uintptr(unsafe.Pointer(name)), 1, 0x37f, 0)
	if st == 0 {
		t.Log("named station:", e)
		// A standard user may only create an automatically named station.
		st, _, e = user.NewProc("CreateWindowStationW").Call(0, 1, 0x37f, 0)
	}
	if st == 0 || st == prev {
		t.Skipf("cannot create private station: %v", e)
	}
	call("SetProcessWindowStation", st)
	desk := wstr("SuchuanIsolated")
	d := call("CreateDesktopW", uintptr(unsafe.Pointer(desk)), 0, 0, 0, 0x1ff, 0)
	call("SetThreadDesktop", d)
	var flags [3]uint32
	var needed uint32
	call("GetUserObjectInformationW", st, 1, uintptr(unsafe.Pointer(&flags)), unsafe.Sizeof(flags), uintptr(unsafe.Pointer(&needed)))
	if call("GetProcessWindowStation") != st || flags[2]&1 != 0 || call("GetThreadDesktop", uintptr(windows.GetCurrentThreadId())) != d {
		t.Fatal("no isolated desktop")
	}
	hr, _, _ := ole.NewProc("OleInitialize").Call(0)
	if int32(hr) < 0 {
		t.Fatalf("OLE: %x", hr)
	}
	defer ole.NewProc("OleUninitialize").Call()
	initFormats()
	class := wstr("STATIC")
	h := call("CreateWindowExW", 0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, ^uintptr(2), 0, 0, 0)
	defer user.NewProc("DestroyWindow").Call(h)
	call("AddClipboardFormatListener", h)
	defer user.NewProc("RemoveClipboardFormatListener").Call(h)
	b := &Board{hwnd: h}
	f := Flags{true, true, true}
	before := Seq()
	txt := []byte("隔离的剪贴板 · 跨电脑 ✨\r\nCtrl+C")
	if err := b.install(Item{Kind: Text, Bytes: txt}, before); err != nil {
		t.Fatal(err)
	}
	var msg WinMessage
	call("PeekMessageW", uintptr(unsafe.Pointer(&msg)), h, updateMsg, updateMsg, 1)
	if msg.ID != updateMsg || Seq() == before {
		t.Fatal("missing clipboard notification")
	}
	it, _ := capture(h, f, true)
	if it.Kind != Text || !bytes.Equal(txt, it.Bytes) {
		t.Fatal("CF_UNICODETEXT")
	}
	if it, _ = capture(h, f, false); it.Kind != "" {
		t.Fatal("clipboard echo")
	}
	if b.install(Item{Kind: Text, Bytes: []byte("stale")}, before) == nil {
		t.Fatal("stale clipboard write")
	}
	img := image.NewNRGBA(image.Rect(0, 0, 31, 17))
	img.SetNRGBA(4, 3, color.NRGBA{R: 50, G: 150, B: 230, A: 195})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "图像.png")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := b.install(Item{Kind: Picture, Bytes: buf.Bytes(), PNGPath: path}, Seq()); err != nil {
		t.Fatal(err)
	}
	if it, _ = capture(h, f, true); it.Kind != Picture || !bytes.Equal(it.Bytes, buf.Bytes()) {
		t.Fatal("PNG")
	}
	if !open(h) {
		t.Fatal("OpenClipboard")
	}
	dib := get(cfDIB, 1<<20)
	drop := paths()
	closeClipboard.Call()
	if _, err := DIBToPNG(dib); err != nil || len(drop) != 1 || drop[0] != path {
		t.Fatal("CF_DIB / CF_HDROP", err, drop)
	}
	t.Log("isolated WM_CLIPBOARDUPDATE, CF_UNICODETEXT, PNG, CF_DIB, CF_HDROP and echo suppression passed")
	testVirtualFile(t, b, path, buf.Bytes())
}

type unknown struct{ table *[12]uintptr }

func testVirtualFile(t *testing.T, b *Board, path string, data []byte) {
	t.Helper()
	pulls, drops := 0, 0
	asks := explorerAsks
	defer func() { explorerAsks = asks }()
	explorerAsks = func() bool { return false }
	it := Item{Kind: Files, Files: []Entry{{Path: "资料", Dir: true}, {Path: `资料\图片.png`, Size: int64(len(data))}}, Pull: func(i int) (string, error) {
		pulls++
		if i != 1 {
			return "", Invalid
		}
		return path, nil
	}, Drop: func() ([]string, error) {
		drops++
		return []string{path}, nil
	}}
	var obj *unknown
	if b == nil {
		obj = (*unknown)(unsafe.Pointer(newObject(it)))
	} else {
		if err := b.install(it, Seq()); err != nil {
			t.Fatal(err)
		}
		defer oleSet.Call(0)
		hr, _, _ := ole.NewProc("OleGetClipboard").Call(uintptr(unsafe.Pointer(&obj)))
		if int32(hr) < 0 || obj == nil {
			t.Fatalf("OleGetClipboard: %#x", hr)
		}
	}
	defer syscall.SyscallN(obj.table[2], uintptr(unsafe.Pointer(obj)))
	var pin runtime.Pinner
	defer pin.Unpin()
	var enum *unknown
	pin.Pin(&enum)
	hr, _, _ := syscall.SyscallN(obj.table[8], uintptr(unsafe.Pointer(obj)), 1, uintptr(unsafe.Pointer(&enum)))
	if int32(hr) < 0 || enum == nil {
		t.Fatalf("EnumFormatEtc: %#x", hr)
	}
	syscall.SyscallN(enum.table[2], uintptr(unsafe.Pointer(enum)))
	getMedium := func(id uint16, index int32, medium uint32) storage {
		t.Helper()
		var out storage
		f := format{id, 0, 1, index, medium}
		pin.Pin(&out)
		pin.Pin(&f)
		r, _, _ := syscall.SyscallN(obj.table[3], uintptr(unsafe.Pointer(obj)), uintptr(unsafe.Pointer(&f)), uintptr(unsafe.Pointer(&out)))
		if int32(r) < 0 || out.Type != medium || out.Value == 0 {
			t.Fatalf("GetData(%d,%d) failed: %#x", id, index, r)
		}
		return out
	}
	desc := getMedium(fmtDescriptor, -1, hglobal)
	ole.NewProc("ReleaseStgMedium").Call(uintptr(unsafe.Pointer(&desc)))
	if pulls != 0 || drops != 0 {
		t.Fatal("file read before paste")
	}
	streamData := getMedium(fmtContents, 1, stream)
	defer ole.NewProc("ReleaseStgMedium").Call(uintptr(unsafe.Pointer(&streamData)))
	var vtable *[4]uintptr
	moveMem.Call(uintptr(unsafe.Pointer(&vtable)), streamData.Value, unsafe.Sizeof(vtable))
	got := make([]byte, len(data))
	var n uint32
	hr, _, _ = syscall.SyscallN(vtable[3], streamData.Value, uintptr(unsafe.Pointer(&got[0])), uintptr(len(got)), uintptr(unsafe.Pointer(&n)))
	if int32(hr) < 0 || int(n) != len(data) || !bytes.Equal(got, data) || pulls != 1 {
		t.Fatalf("IStream.Read: %#x bytes %d, pulled %d", hr, n, pulls)
	}
	// Browsers and chat windows read real paths instead of the stream.
	drop := getMedium(cfDrop, -1, hglobal)
	var name [300]uint16
	length, _, _ := shell.NewProc("DragQueryFileW").Call(drop.Value, 0, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	ole.NewProc("ReleaseStgMedium").Call(uintptr(unsafe.Pointer(&drop)))
	if length == 0 || windows.UTF16ToString(name[:]) != path || drops != 1 || pulls != 1 {
		t.Fatalf("CF_HDROP on demand: drops %d, pulls %d", drops, pulls)
	}
	t.Log("OLE descriptor, indexed FileContents IStream and CF_HDROP read on demand passed")
	if b == nil {
		return
	}
	// The same read through the plain clipboard API, as a browser does it.
	before := Seq()
	if !open(b.hwnd) {
		t.Fatal("OpenClipboard")
	}
	names, private := paths(), has(fmtPrivate)
	closeClipboard.Call()
	if len(names) != 1 || names[0] != path || !private {
		t.Fatal("delayed CF_HDROP", names, private)
	}
	// Rendering may advance the sequence. The batch can still be replaced by
	// its own verified paths, but never after another program has copied.
	it.Local, it.Allowed = []string{path}, func() bool { return true }
	if err := b.install(it, before); err != nil {
		t.Fatal("publish after rendering", err)
	}
	if !open(b.hwnd) {
		t.Fatal("OpenClipboard")
	}
	user.NewProc("EmptyClipboard").Call()
	put(cfText, wide("newer"))
	closeClipboard.Call()
	if b.install(it, before) == nil {
		t.Fatal("replaced a newer copy")
	}
}
func TestOLEDataObject(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := ole.NewProc("OleInitialize").Call(0)
	if int32(hr) < 0 {
		t.Fatalf("OLE: %x", hr)
	}
	defer ole.NewProc("OleUninitialize").Call()
	initFormats()
	path := filepath.Join(t.TempDir(), "测试 文档.txt")
	content := bytes.Repeat([]byte("即时文件"), 9587)
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	testVirtualFile(t, nil, path, content)
	h := mem(fileDrop(path))
	if h == 0 {
		t.Fatal("HGLOBAL")
	}
	defer free.Call(h)
	var dst [260]uint16
	n, _, _ := shell.NewProc("DragQueryFileW").Call(h, 0, uintptr(unsafe.Pointer(&dst[0])), 260)
	if n == 0 || windows.UTF16ToString(dst[:]) != path {
		t.Fatal("CF_HDROP")
	}
}

// Exercise the registration used in the released build. No real clipboard
// events are processed and no clipboard formats are queried.
func TestListenerRegistration(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := ole.NewProc("OleInitialize").Call(0)
	if int32(hr) < 0 {
		t.Fatalf("OLE: %x", hr)
	}
	defer ole.NewProc("OleUninitialize").Call()
	class := wstr("STATIC")
	win, _, err := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, ^uintptr(2), 0, 0, 0)
	if win == 0 {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(win)
	if ok, _, e := user.NewProc("AddClipboardFormatListener").Call(win); ok == 0 {
		t.Fatal(e)
	}
	if ok, _, e := user.NewProc("RemoveClipboardFormatListener").Call(win); ok == 0 {
		t.Fatal(e)
	}
}
