//go:build windows && amd64

package clip

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// FORMATETC and STGMEDIUM on Windows x64.
type format struct {
	ID     uint16
	Target uintptr
	Aspect uint32
	Index  int32
	Medium uint32
}
type storage struct {
	Type           uint32
	Value, Release uintptr
}

const (
	hglobal     = 1
	stream      = 4
	noInterface = 0x80004002
	notImpl     = 0x80004001
	badArg      = 0x80070057
	badFormat   = 0x80040064
	badIndex    = 0x80040068
	badMedium   = 0x80040069
	readFail    = 0x8003001e
	oom         = 0x8007000e
	noAdvise    = 0x80040003
)

var (
	iUnknown = windows.GUID{Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iData    = windows.GUID{Data1: 0x10e, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	// OLE owns references across syscalls. Keep the Go objects rooted until
	// the last Release. The vtable contains only Win64 callback entrypoints.
	objects  sync.Map
	vtbl     [12]uintptr
	once     sync.Once
	shStream = windows.NewLazySystemDLL("shlwapi.dll").NewProc("SHCreateStreamOnFileEx")
	shEnum   = shell.NewProc("SHCreateStdEnumFmtEtc")
)

type dataObject struct {
	Table *[12]uintptr
	pin   runtime.Pinner
	refs  atomic.Int32
	data  Item
}

func newObject(d Item) *dataObject {
	once.Do(func() {
		cb := syscall.NewCallback
		vtbl = [12]uintptr{
			cb(query), cb(addRef), cb(releaseRef), cb(dataGet),
			cb(func(a, b, c uintptr) uintptr { return notImpl }), cb(dataQuery), cb(canonical), cb(dataSet),
			cb(enumerate), cb(func(a, b, c, d, e uintptr) uintptr { return noAdvise }),
			cb(func(a, b uintptr) uintptr { return noAdvise }), cb(func(a, b uintptr) uintptr { return noAdvise }),
		}
	})
	o := &dataObject{Table: &vtbl, data: d}
	o.pin.Pin(o)
	o.refs.Store(1)
	objects.Store(uintptr(unsafe.Pointer(o)), o)
	return o
}
func (o *dataObject) release() uintptr {
	v := o.refs.Add(-1)
	if v == 0 {
		objects.Delete(uintptr(unsafe.Pointer(o)))
		o.pin.Unpin()
	}
	return uintptr(v)
}
func query(o *dataObject, id *windows.GUID, p *uintptr) uintptr {
	if p == nil || id == nil {
		return badArg
	}
	*p = 0
	if *id != iUnknown && *id != iData {
		return noInterface
	}
	addRef(o)
	*p = uintptr(unsafe.Pointer(o))
	return 0
}
func addRef(o *dataObject) uintptr     { return uintptr(o.refs.Add(1)) }
func releaseRef(o *dataObject) uintptr { return o.release() }
func canonical(o *dataObject, in, out *format) uintptr {
	if out != nil {
		out.Target = 0
	}
	return 0x40130
}
func dataSet(o *dataObject, f *format, s *storage, dispose uintptr) uintptr {
	if dispose != 0 && s != nil {
		ole.NewProc("ReleaseStgMedium").Call(uintptr(unsafe.Pointer(s)))
	}
	return 0
}

// Explorer copies with the first format it knows, so the streamed files stay
// ahead of CF_HDROP. Browsers and chat windows only look for CF_HDROP. Reading
// it starts a download, so clipboard managers are asked to leave it alone.
func (o *dataObject) formats() []format {
	a := []format{{fmtDescriptor, 0, 1, -1, hglobal}, {fmtContents, 0, 1, -1, stream | hglobal}, {fmtEffect, 0, 1, -1, hglobal}, {fmtMarker, 0, 1, -1, hglobal}}
	if o.data.Drop != nil {
		a = append(a, format{cfDrop, 0, 1, -1, hglobal}, format{fmtPrivate, 0, 1, -1, hglobal})
	}
	return a
}
func enumerate(o *dataObject, dir uintptr, out *uintptr) uintptr {
	if out == nil {
		return badArg
	}
	*out = 0
	if dir != 1 {
		return notImpl
	}
	a := o.formats()
	r, _, _ := shEnum.Call(uintptr(len(a)), uintptr(unsafe.Pointer(&a[0])), uintptr(unsafe.Pointer(out)))
	runtime.KeepAlive(a)
	return r
}

// Explorer probes CF_HDROP several times before it streams the files, and does
// fine without it. Answering would stall a large paste for no benefit.
var explorerAsks = func() bool {
	// A program that renders a format directly has the clipboard open. Calls
	// through OLE may not, but a paste always comes from the active window.
	self := windows.GetCurrentProcessId()
	for _, name := range []string{"GetOpenClipboardWindow", "GetForegroundWindow"} {
		var pid uint32
		if h, _, _ := user.NewProc(name).Call(); h != 0 {
			windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
		}
		if pid != 0 && pid != self {
			return isExplorer(pid)
		}
	}
	return false
}

func isExplorer(pid uint32) bool {
	p, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if e != nil {
		return false
	}
	defer windows.CloseHandle(p)
	var buf [windows.MAX_LONG_PATH]uint16
	n := uint32(len(buf))
	dir, e := windows.GetWindowsDirectory()
	if e != nil || windows.QueryFullProcessImageName(p, 0, &buf[0], &n) != nil {
		return false
	}
	return strings.EqualFold(windows.UTF16ToString(buf[:n]), filepath.Join(dir, "explorer.exe"))
}
func dataQuery(o *dataObject, f *format) uintptr {
	if f == nil {
		return badArg
	}
	for _, v := range o.formats() {
		if f.ID == v.ID {
			if f.Medium&v.Medium == 0 {
				return badMedium
			}
			if f.ID == fmtContents && (f.Index < -1 || int(f.Index) >= len(o.data.Files)) {
				return badIndex
			}
			return 0
		}
	}
	return badFormat
}

// FILEGROUPDESCRIPTORW is packed at 4 bytes. Per-file offsets are relative
// to FILEDESCRIPTORW (592 bytes). No source path is exposed.
func descriptors(entries []Entry) []byte {
	b := make([]byte, 4+592*len(entries))
	le.PutUint32(b, uint32(len(entries)))
	for i, e := range entries {
		f := b[4+592*i:]
		flags := uint32(0x4 | 0x40 | 0x4000)
		attr := uint32(0x80)
		if e.Dir {
			attr = 0x10
		}
		le.PutUint32(f[36:], attr)
		if e.Modified != 0 {
			flags |= 0x20
			le.PutUint64(f[56:], uint64(e.Modified/100+116444736000000000))
		}
		le.PutUint32(f, flags)
		le.PutUint32(f[64:], uint32(e.Size>>32))
		le.PutUint32(f[68:], uint32(e.Size))
		for j, c := range utf16.Encode([]rune(e.Path)) {
			if j >= 259 {
				break
			}
			le.PutUint16(f[72+j*2:], c)
		}
	}
	return b
}
func dataGet(o *dataObject, f *format, s *storage) uintptr {
	if s == nil {
		return badArg
	}
	*s = storage{}
	if hr := dataQuery(o, f); hr != 0 {
		return hr
	}
	var b []byte
	switch f.ID {
	case fmtMarker, fmtEffect, fmtPrivate:
		b = []byte{1, 0, 0, 0}
	case fmtDescriptor:
		b = descriptors(o.data.Files)
	case cfDrop:
		if explorerAsks() {
			return readFail
		}
		names, e := o.data.Drop()
		if e != nil || len(names) == 0 {
			return readFail
		}
		b = fileList(names)
	case fmtContents:
		i := int(f.Index)
		if i < 0 && len(o.data.Files) == 1 {
			i = 0
		}
		if i < 0 || o.data.Files[i].Dir {
			return badIndex
		}
		if o.data.Pull == nil || o.data.Allowed != nil && !o.data.Allowed() {
			return readFail
		}
		if f.Medium&stream == 0 && o.data.Files[i].Size > 64<<20 {
			return badMedium
		}
		name, e := o.data.Pull(i)
		if e != nil {
			return readFail
		}
		if f.Medium&stream != 0 {
			p := wstr(name)
			var obj uintptr
			r, _, _ := shStream.Call(uintptr(unsafe.Pointer(p)), 0x20, 0, 0, 0, uintptr(unsafe.Pointer(&obj)))
			runtime.KeepAlive(p)
			if int32(r) < 0 {
				return r
			}
			if obj == 0 {
				return readFail
			}
			s.Type = stream
			s.Value = obj
			return 0
		}
		b, e = os.ReadFile(name)
		if e != nil {
			return readFail
		}
	}
	h := mem(b)
	if h == 0 {
		return oom
	}
	s.Type = hglobal
	s.Value = h
	return 0
}
