package ui

import (
	"image/color"
	"math"

	"github.com/fogleman/gg"
)

type shade uint32

func (c shade) color() color.RGBA { return color.RGBA{byte(c >> 16), byte(c >> 8), byte(c), 255} }
func (c shade) bgr() uintptr      { return uintptr((c&255)<<16 | (c & 0xff00) | (c >> 16)) }

type palette struct{ paper, rail, soft, line, ink, body, secondary, blue, selected, green, red, sky, skyEnd, field shade }

var light = palette{0xffffff, 0xf5f8fd, 0xf6f9fd, 0xe1e8f2, 0x172338, 0x35415a, 0x627189, 0x1d61ec, 0xe0ebfe, 0x088960, 0xc6364a, 0xeaf4ff, 0xcddfff, 0xffffff}
var dark = palette{0x202430, 0x181e2a, 0x272e3c, 0x394152, 0xedf3ff, 0xd0d9eb, 0xa5b4cc, 0x8eb8ff, 0x24334d, 0x55d9aa, 0xff929e, 0x1b324d, 0x1e3e70, 0x2b3343}

type rect struct{ X, Y, W, H int }

func (r rect) in(x, y int) bool { return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H }

type hit struct {
	rect
	id string
}
type label struct {
	s     string
	r     rect
	size  int
	bold  bool
	c     shade
	align uint32
}
type paint struct {
	*gg.Context
	palette
	scale        float64
	W, H         int
	text         []label
	hits         []hit
	hover, focus string
}

func newPaint(w, h int, s float64, p palette) *paint {
	c := gg.NewContext(w, h)
	c.Scale(s, s)
	return &paint{Context: c, palette: p, scale: s, W: int(math.Round(float64(w) / s)), H: int(math.Round(float64(h) / s))}
}
func (p *paint) fill(c shade)  { p.SetColor(c.color()); p.Fill() }
func (p *paint) brush(c shade) { p.SetColor(c.color()) }
func (p *paint) box(x, y, w, h, r int, c shade) {
	if w <= 0 || h <= 0 {
		return
	}
	if r > 0 {
		p.DrawRoundedRectangle(float64(x), float64(y), float64(w), float64(h), float64(r))
	} else {
		p.DrawRectangle(float64(x), float64(y), float64(w), float64(h))
	}
	p.fill(c)
}
func (p *paint) panel(x, y, w, h, r int, bg, edge shade) {
	p.box(x, y, w, h, r, edge)
	p.box(x+1, y+1, w-2, h-2, r-1, bg)
}
func (p *paint) dot(x, y, r int, c shade) {
	p.DrawCircle(float64(x), float64(y), float64(r))
	p.fill(c)
}
func (p *paint) grad(x, y, w, h float64, cl ...shade) {
	x1, y1 := p.TransformPoint(x, y)
	x2, y2 := p.TransformPoint(x+w, y+h)
	g := gg.NewLinearGradient(x1, y1, x2, y2)
	for i, c := range cl {
		g.AddColorStop(float64(i)/float64(len(cl)-1), c.color())
	}
	p.SetFillStyle(g)
	p.Fill()
}
func (p *paint) poly(c shade, coords ...float64) {
	p.MoveTo(coords[0], coords[1])
	for i := 2; i < len(coords); i += 2 {
		p.LineTo(coords[i], coords[i+1])
	}
	p.ClosePath()
	p.fill(c)
}
func (p *paint) SetLineWidth(w float64) {
	x, y := p.TransformPoint(0, 0)
	xx, yy := p.TransformPoint(1, 0)
	p.Context.SetLineWidth(math.Max(.72, w*math.Hypot(xx-x, yy-y)))
}
func (p *paint) stroke(c shade, width float64, pts ...float64) {
	p.SetLineWidth(width)
	p.MoveTo(pts[0], pts[1])
	for i := 2; i < len(pts); i += 2 {
		p.LineTo(pts[i], pts[i+1])
	}
	p.brush(c)
	p.Stroke()
}
