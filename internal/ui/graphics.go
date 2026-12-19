//go:build windows && amd64

// Windows native rendering. Geometry is drawn into a memory DIB. Text uses
// the installed Windows fonts via GDI and is always rendered at device DPI.
package ui

import (
	"image"

	"image/png"
	"math"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

func (p *paint) divider(x, y, w int) { p.box(x, y, w, 1, 0, p.line) }
func (p *paint) t(s string, x, y, w, sz int, c shade, bold bool) {
	p.text = append(p.text, label{s, rect{x, y - sz, w, sz * 2}, sz, bold, c, 0})
}
func (p *paint) center(s string, x, y, w, sz int, c shade, bold bool) {
	p.t(s, x, y, w, sz, c, bold)
	p.text[len(p.text)-1].align = 1
}
func (p *paint) right(s string, x, y, w, sz int, c shade) {
	p.t(s, x, y, w, sz, c, false)
	p.text[len(p.text)-1].align = 2
}
func (p *paint) hit(id string, x, y, w, h int) bool {
	if id == "" {
		return false
	}
	p.hits = append(p.hits, hit{rect{x, y, w, h}, id})
	return p.hover == id || p.focus == id
}
func (p *paint) button(id, s string, x, y, w int, primary bool) {
	bg, fg, edge := p.field, p.body, p.line
	if primary {
		bg, fg, edge = 0x2164ed, 0xffffff, 0x2164ed
	}
	if p.hit(id, x, y, w, 35) {
		if primary {
			bg = 0x144dca
		} else {
			bg = p.selected
			fg = p.blue
		}
		edge = p.blue
	}
	if id == "" {
		fg = p.secondary
		bg = p.soft
		edge = p.line
	}
	p.panel(x, y, w, 35, 7, bg, edge)
	if id == "delete" || id == "exit" || id == "cancel-transfer" {
		fg = p.red
	}
	icon := ""
	switch id {
	case "show":
		icon = "window"
	case "pause":
		icon = "pause"
		if s == "恢复同步" {
			icon = "play"
		}
	case "check":
		icon = "refresh"
	case "import":
		icon = "import"
	case "download":
		icon = "download"
	}
	if icon != "" && w >= 92 {
		p.icon(icon, x+(w-13*len([]rune(s))-6)/2, y+17, 16, fg)
		x += 22
		w -= 22
	}
	p.center(s, x+2, y+17, w-4, 13, fg, false)
}
func (p *paint) link(id, s string, x, y, w int) {
	if p.hit(id, x, y-15, w, 30) {
		p.box(x, y-15, w, 30, 5, p.selected)
	}
	if id == "exit" || id == "uphistory" {
		name := "power"
		if id == "uphistory" {
			name = "history"
		}
		p.icon(name, x+13, y, 15, p.blue)
		x += 21
		w -= 21
	}
	p.center(s, x, y, w, 13, p.blue, false)
}
func (p *paint) toggle(id string, x, y int, on bool, r rect) {
	hot := p.hit(id, r.X, r.Y, r.W, r.H)
	bg := shade(0xa7b5c9)
	offset := 10
	if on {
		bg = 0x2164ed
		offset = 25
	}
	if hot {
		if on {
			bg = 0x0549c9
		} else {
			bg = 0x8497b1
		}
	}
	p.box(x, y-10, 35, 20, 10, bg)
	p.dot(x+offset, y, 7, 0xffffff)
}
func (p *paint) overlay() {
	p.hits = nil
	// Blend GDI text and the base layer before drawing the modal surface.
	p.compose()
	p.SetRGBA(.05, .115, .23, .26)
	p.DrawRectangle(0, 0, float64(p.W), float64(p.H))
	p.Fill()
}
func (p *paint) focusRing() {
	if p.focus == "" {
		return
	}
	for _, h := range p.hits {
		if h.id == p.focus {
			p.DrawRoundedRectangle(float64(h.X)+1, float64(h.Y)+1, float64(h.W)-2, float64(h.H)-2, 6)
			p.brush(p.blue)
			p.SetLineWidth(1.5)
			p.Stroke()
		}
	}
}

type bitmapInfo struct {
	Size               uint32
	Width, Height      int32
	Planes, Bits       uint16
	Compression, Bytes uint32
	XP, YP             int32
	Used, Important    uint32
}

var (
	user         = windows.NewLazySystemDLL("user32.dll")
	gdi          = windows.NewLazySystemDLL("gdi32.dll")
	kernel       = windows.NewLazySystemDLL("kernel32.dll")
	createDC     = gdi.NewProc("CreateCompatibleDC")
	deleteDC     = gdi.NewProc("DeleteDC")
	createDIB    = gdi.NewProc("CreateDIBSection")
	selectObject = gdi.NewProc("SelectObject")
	deleteObject = gdi.NewProc("DeleteObject")
	fontProc     = gdi.NewProc("CreateFontW")
	setText      = gdi.NewProc("SetTextColor")
	drawText     = user.NewProc("DrawTextW")
	setBkg       = gdi.NewProc("SetBkMode")
	flush        = gdi.NewProc("GdiFlush")
)

func str(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }
func font(size int, bold bool) uintptr {
	wt := 400
	if bold {
		wt = 700
	}
	s := str("Microsoft YaHei UI")
	f, _, _ := fontProc.Call(uintptr(-size), 0, 0, 0, uintptr(wt), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(s)))
	runtime.KeepAlive(s)
	return f
}
func (p *paint) px(n int) int { return int(math.Round(float64(n) * p.scale)) }

type winRect struct{ Left, Top, Right, Bottom int32 }

func (p *paint) compose() {
	if len(p.text) == 0 {
		return
	}
	img := p.Image().(*image.RGBA)
	w, h := img.Rect.Dx(), img.Rect.Dy()
	dc, _, _ := createDC.Call(0)
	if dc == 0 {
		return
	}
	defer deleteDC.Call(dc)
	info := bitmapInfo{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, Bits: 32}
	var address *byte
	bm, _, _ := createDIB.Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&address)), 0, 0)
	if bm == 0 {
		return
	}
	defer deleteObject.Call(bm)
	old, _, _ := selectObject.Call(dc, bm)
	defer selectObject.Call(dc, old)
	dst := unsafe.Slice(address, len(img.Pix))
	for i := 0; i < len(dst); i += 4 {
		dst[i] = img.Pix[i+2]
		dst[i+1] = img.Pix[i+1]
		dst[i+2] = img.Pix[i]
		dst[i+3] = 255
	}
	setBkg.Call(dc, 1)
	fonts := map[int]uintptr{}
	for _, l := range p.text {
		if l.s == "" || l.r.W <= 0 {
			continue
		}
		key := l.size
		if l.bold {
			key = -key
		}
		f := fonts[key]
		if f == 0 {
			f = font(p.px(l.size), l.bold)
			fonts[key] = f
		}
		prev, _, _ := selectObject.Call(dc, f)
		setText.Call(dc, l.c.bgr())
		x := l.r
		rr := winRect{int32(p.px(x.X)), int32(p.px(x.Y)), int32(p.px(x.X + x.W)), int32(p.px(x.Y + x.H))}
		s := str(l.s)
		if s != nil {
			flags := uintptr(0x8000 | 0x800 | 0x20 | 4 | l.align)
			if l.align == 8 {
				flags = 0x8000 | 0x800 | 0x10 | 0x2000 // wrap information panels
			}
			drawText.Call(dc, uintptr(unsafe.Pointer(s)), 0xffffffff, uintptr(unsafe.Pointer(&rr)), flags)
			runtime.KeepAlive(s)
		}
		selectObject.Call(dc, prev)
	}
	flush.Call()
	for _, f := range fonts {
		deleteObject.Call(f)
	}
	for i := 0; i < len(dst); i += 4 {
		img.Pix[i] = dst[i+2]
		img.Pix[i+1] = dst[i+1]
		img.Pix[i+2] = dst[i]
		img.Pix[i+3] = 255
	}
	p.text = nil
}
func (p *paint) render(dc uintptr) {
	p.focusRing()
	p.compose()
	m := p.Image().(*image.RGBA)
	w, h := m.Rect.Dx(), m.Rect.Dy()
	for i := 0; i < len(m.Pix); i += 4 {
		m.Pix[i], m.Pix[i+2] = m.Pix[i+2], m.Pix[i]
	}
	bi := bitmapInfo{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, Bits: 32}
	gdi.NewProc("SetDIBitsToDevice").Call(dc, 0, 0, uintptr(w), uintptr(h), 0, 0, 0, uintptr(h), uintptr(unsafe.Pointer(&m.Pix[0])), uintptr(unsafe.Pointer(&bi)), 0)
	runtime.KeepAlive(m)
}
func (p *paint) save(path string) error {
	p.compose()
	file, e := os.Create(path)
	if e != nil {
		return e
	}
	defer file.Close()
	return png.Encode(file, p.Image())
}
