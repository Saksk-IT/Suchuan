//go:build windows && amd64

package clip

import (
	"errors"
	"golang.org/x/sys/windows"
	"runtime"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	user           = windows.NewLazySystemDLL("user32.dll")
	kernel         = windows.NewLazySystemDLL("kernel32.dll")
	shell          = windows.NewLazySystemDLL("shell32.dll")
	ole            = windows.NewLazySystemDLL("ole32.dll")
	oleSet         = ole.NewProc("OleSetClipboard")
	openClipboard  = user.NewProc("OpenClipboard")
	closeClipboard = user.NewProc("CloseClipboard")
	getData        = user.NewProc("GetClipboardData")
	setData        = user.NewProc("SetClipboardData")
	available      = user.NewProc("IsClipboardFormatAvailable")
	seqProc        = user.NewProc("GetClipboardSequenceNumber")
	alloc          = kernel.NewProc("GlobalAlloc")
	size           = kernel.NewProc("GlobalSize")
	moveMem        = kernel.NewProc("RtlMoveMemory")
	lock           = kernel.NewProc("GlobalLock")
	unlock         = kernel.NewProc("GlobalUnlock")
	free           = kernel.NewProc("GlobalFree")
	post           = user.NewProc("PostMessageW")
)

const (
	cfText = 13
	cfDIB  = 8
	cfV5   = 17
	cfDrop = 15
)

func wstr(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }
func reg(s string) uint16 {
	p := wstr(s)
	r, _, _ := user.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
	return uint16(r)
}

var fmtPNG, fmtMarker, fmtPrivate, fmtHistory, fmtDescriptor, fmtContents, fmtEffect, fmtHTML uint16

func initFormats() {
	fmtPNG = reg("PNG")
	fmtHTML = reg("HTML Format")
	fmtMarker = reg("Suchuan.Local.1")
	fmtPrivate = reg("ExcludeClipboardContentFromMonitorProcessing")
	fmtHistory = reg("CanIncludeInClipboardHistory")
	fmtDescriptor = reg("FileGroupDescriptorW")
	fmtContents = reg("FileContents")
	fmtEffect = reg("Preferred DropEffect")
}
func reparse(path string) bool {
	p := wstr(path)
	if p == nil {
		return true
	}
	x, e := windows.GetFileAttributes(p)
	return e != nil || x&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
func Seq() uint32        { r, _, _ := seqProc.Call(); return uint32(r) }
func has(id uint16) bool { r, _, _ := available.Call(uintptr(id)); return r != 0 }
func mem(b []byte) uintptr {
	h, _, _ := alloc.Call(0x42, uintptr(max(1, len(b))))
	if h == 0 {
		return 0
	}
	p, _, _ := lock.Call(h)
	if p == 0 {
		free.Call(h)
		return 0
	}
	if len(b) > 0 {
		moveMem.Call(p, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	}
	unlock.Call(h)
	return h
}
func put(id uint16, b []byte) bool {
	h := mem(b)
	if h == 0 {
		return false
	}
	r, _, _ := setData.Call(uintptr(id), h)
	if r == 0 {
		free.Call(h)
	}
	return r != 0
}
func get(id uint16, max int) []byte {
	if !has(id) {
		return nil
	}
	h, _, _ := getData.Call(uintptr(id))
	if h == 0 {
		return nil
	}
	n, _, _ := size.Call(h)
	if n == 0 || n > uintptr(max) {
		return nil
	}
	p, _, _ := lock.Call(h)
	if p == 0 {
		return nil
	}
	defer unlock.Call(h)
	buf := make([]byte, n)
	moveMem.Call(uintptr(unsafe.Pointer(&buf[0])), p, n)
	return buf
}
func wide(s string) []byte {
	a := utf16.Encode([]rune(s))
	b := make([]byte, 2*(len(a)+1))
	for i, c := range a {
		le.PutUint16(b[2*i:], c)
	}
	return b
}
func fileDrop(path string) []byte {
	return fileList([]string{path})
}
func fileList(paths []string) []byte {
	b := make([]byte, 20)
	b[0] = 20
	b[16] = 1
	for _, path := range paths {
		b = append(b, wide(path)...)
	}
	return append(b, 0, 0)
}
func paths() []string {
	h, _, _ := getData.Call(cfDrop)
	if h == 0 {
		return nil
	}
	drag := shell.NewProc("DragQueryFileW")
	n, _, _ := drag.Call(h, 0xffffffff, 0, 0)
	if n > MaxFiles {
		return nil
	}
	var names []string
	for i := uintptr(0); i < n; i++ {
		m, _, _ := drag.Call(h, i, 0, 0)
		if m > 32767 || m == 0 {
			return nil
		}
		buf := make([]uint16, m+1)
		if v, _, _ := drag.Call(h, i, uintptr(unsafe.Pointer(&buf[0])), m+1); v != m {
			return nil
		}
		names = append(names, windows.UTF16ToString(buf))
	}
	return names
}
func open(h uintptr) bool {
	for i := 0; i < 9; i++ {
		r, _, _ := openClipboard.Call(h)
		if r != 0 {
			return true
		}
		time.Sleep(time.Millisecond * 12)
	}
	return false
}

func capture(hwnd uintptr, f Flags, ignoreMarker bool) (Item, []byte) {
	if !open(hwnd) {
		return Item{}, nil
	}
	defer closeClipboard.Call()
	if !ignoreMarker && (has(fmtMarker) || has(fmtPrivate)) {
		return Item{}, nil
	}
	if !ignoreMarker {
		if b := get(fmtHistory, 64); len(b) >= 4 && le.Uint32(b) == 0 {
			return Item{}, nil
		}
	}
	if has(cfDrop) && !has(fmtPNG) && !has(cfDIB) && !has(cfV5) {
		if f.Files {
			return Item{Kind: Files, Local: paths()}, nil
		}
		return Item{}, nil
	}
	// Office also supplies a bitmap preview. Prefer the editable cell range.
	if f.Text && has(fmtHTML) && !has(cfDrop) {
		if markup := get(fmtHTML, MaxHTML+8192); len(markup) > 0 {
			if it := textItem(readText(), markup); len(it.HTML) > 0 {
				return it, nil
			}
		}
	}
	if f.Picture {
		if b := get(fmtPNG, MaxImage); ValidPNG(b) {
			return Item{Kind: Picture, Bytes: b}, nil
		}
		for _, id := range []uint16{cfV5, cfDIB} {
			if b := get(id, MaxPixels*4+4096); len(b) > 0 {
				return Item{Kind: Picture}, b
			}
		}
	}
	if f.Files && has(cfDrop) {
		return Item{Kind: Files, Local: paths()}, nil
	}
	if f.Text {
		return textItem(readText(), nil), nil
	}
	return Item{}, nil
}
func readText() []byte {
	b := get(cfText, MaxText*2+8)
	if len(b) < 2 {
		return nil
	}
	return []byte(windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&b[0])), len(b)/2)))
}

type request struct {
	item    Item
	seq     uint32
	result  chan error
	expires time.Time
}
type Board struct {
	hwnd     uintptr
	send     chan request
	last     uint32
	busy     atomic.Int32
	formats  func() Flags
	onCopy   func(Item, uint32, error)
	onChange func()
}

const (
	updateMsg = 0x31d
	writeMsg  = 0x8000 + 502
	stopMsg   = writeMsg + 1
)

type WinMessage struct {
	H       uintptr
	ID      uint32
	W, L    uintptr
	Time    uint32
	X, Y    int32
	Private uint32
}

func NewBoard(formats func() Flags, onChange func(), copy func(Item, uint32, error)) (*Board, error) {
	b := &Board{send: make(chan request, 16), formats: formats, onCopy: copy, onChange: onChange}
	result := make(chan error, 1)
	go b.loop(result)
	if err := <-result; err != nil {
		return nil, err
	}
	return b, nil
}
func (b *Board) Busy() bool { return b.busy.Load() != 0 || len(b.send) > 0 }
func (b *Board) Close()     { post.Call(b.hwnd, stopMsg, 0, 0) }
func (b *Board) Write(item Item, seq uint32) error {
	req := request{item, seq, make(chan error, 1), time.Now().Add(20 * time.Second)}
	select {
	case b.send <- req:
	default:
		return errors.New("剪贴板忙")
	}
	post.Call(b.hwnd, writeMsg, 0, 0)
	select {
	case err := <-req.result:
		return err
	case <-time.After(20 * time.Second):
		return errors.New("写入剪贴板超时")
	}
}
func (b *Board) loop(result chan error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h, _, _ := ole.NewProc("OleInitialize").Call(0)
	if int32(h) < 0 {
		result <- errors.New("无法初始化 OLE")
		return
	}
	defer ole.NewProc("OleUninitialize").Call()
	initFormats()
	name := wstr("STATIC")
	win, _, err := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, ^uintptr(2), 0, 0, 0)
	if win == 0 {
		result <- err
		return
	}
	b.hwnd = win
	defer user.NewProc("DestroyWindow").Call(win)
	b.last = Seq()
	ok, _, e := user.NewProc("AddClipboardFormatListener").Call(win)
	if ok == 0 {
		result <- e
		return
	}
	defer user.NewProc("RemoveClipboardFormatListener").Call(win)
	result <- nil
	var msg WinMessage
	gm := user.NewProc("GetMessageW")
	dispatch := user.NewProc("DispatchMessageW")
	for {
		r, _, _ := gm.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		if msg.H == win {
			switch msg.ID {
			case stopMsg:
				return
			case writeMsg:
				select {
				case req := <-b.send:
					if time.Now().After(req.expires) {
						req.result <- Invalid
						continue
					}
					b.busy.Add(1)
					err := b.install(req.item, req.seq)
					b.busy.Add(-1)
					req.result <- err
				default:
				}
				continue
			case updateMsg:
				b.changed()
				continue
			}
		}
		dispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}
func (b *Board) changed() {
	seq := Seq()
	if b.last == seq {
		return
	}
	if has(fmtMarker) {
		b.last = seq
		return
	}
	b.last = seq
	b.onChange()
	f := b.formats()
	if !f.Text && !f.Picture && !f.Files {
		return
	}
	item, raw := capture(b.hwnd, f, false)
	if item.Kind == "" {
		return
	}
	if seq != Seq() {
		// Delayed rendering may increment the sequence while capturing.
		// Re-evaluate on the STA to avoid labeling an old item with a new sequence.
		post.Call(b.hwnd, updateMsg, 0, 0)
		return
	}
	b.busy.Add(1)
	go func() {
		defer b.busy.Add(-1)
		var err error
		if item.Kind == Files {
			item, err = Collect(item.Local)
			item.Kind = Files
		}
		if len(raw) > 0 {
			item.Bytes, err = DIBToPNG(raw)
		}
		if Seq() == seq {
			b.onCopy(item, seq, err)
		}
	}()
}

// Rendering a delayed format also advances the sequence number. Real paths may
// still replace the offer they belong to, which carries our marker. A newer
// copy has no marker, and a newer offer revokes Allowed.
func stale(d Item, seq uint32) bool {
	return Seq() != seq && !(d.Kind == Files && len(d.Local) > 0 && d.Allowed != nil && has(fmtMarker))
}
func (b *Board) install(d Item, seq uint32) error {
	if d.Allowed != nil && !d.Allowed() || stale(d, seq) {
		return Invalid
	}
	if d.Kind == Files && len(d.Local) == 0 {
		if err := Check(d.Files); err != nil {
			return err
		}
		if LongPaths(d.Files) {
			return ErrPrepare
		}
		obj := newObject(d)
		if Seq() != seq || d.Allowed != nil && !d.Allowed() {
			obj.release()
			return Invalid
		}
		res, _, _ := oleSet.Call(uintptr(unsafe.Pointer(obj)))
		obj.release()
		if int32(res) < 0 {
			return errors.New("OLE 写入失败")
		}
		b.last = Seq()
		return nil
	}
	var dib []byte
	if d.Kind == Picture {
		var e error
		dib, e = PNGToDIB(d.Bytes)
		if e != nil {
			return e
		}
	} else if d.Kind != Text && (d.Kind != Files || len(d.Local) == 0) {
		return Invalid
	}
	if !open(b.hwnd) {
		return errors.New("剪贴板被占用")
	}
	if stale(d, seq) || d.Allowed != nil && !d.Allowed() {
		closeClipboard.Call()
		return Invalid
	}
	ok, _, _ := user.NewProc("EmptyClipboard").Call()
	if ok != 0 {
		put(fmtMarker, []byte{1, 0, 0, 0})
		if d.Kind == Files {
			if !put(cfDrop, fileList(d.Local)) {
				ok = 0
			}
			put(fmtEffect, []byte{1, 0, 0, 0})
		} else if d.Kind == Text {
			if !put(cfText, wide(string(d.Bytes))) {
				ok = 0
			}
			if len(d.HTML) > 0 {
				put(fmtHTML, append(htmlClipboard(d.HTML), 0))
			}
		} else {
			a := put(fmtPNG, d.Bytes)
			c := put(cfDIB, dib)
			if !a && !c {
				ok = 0
			}
			if d.PNGPath != "" {
				put(cfDrop, fileDrop(d.PNGPath))
				put(fmtEffect, []byte{1, 0, 0, 0})
			}
		}
	}
	closeClipboard.Call()
	b.last = Seq()
	if ok == 0 {
		return errors.New("无法写入系统剪贴板")
	}
	return nil
}
