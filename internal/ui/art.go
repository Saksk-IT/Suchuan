package ui

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"math"
)

func (p *paint) logo(x, y, size int) {
	p.Push()
	defer p.Pop()
	p.Translate(float64(x), float64(y))
	s := float64(size) / 32
	p.Scale(s, s)
	p.DrawRoundedRectangle(0, 0, 32, 32, 9)
	p.grad(6, 0, 20, 32, 0x53b8ff, 0x1871ff, 0x1b48d8)
	p.poly(0xffffff, 5, 17, 15, 5, 26, 5, 14, 19, 16, 12)
	p.poly(0xe7f3ff, 27, 15, 17, 27, 6, 27, 18, 13, 16, 20)
}
// Artwork reuses the original vector drawings for the Mac app and its Retina display.
func Artwork(name string, width int) []byte {
	h := width
	colors := light
	if name == "night" {
		colors = dark
	}
	if name == "day" || name == "night" {
		h = width * 160 / 720
	}
	p := newPaint(width, h, 1, colors)
	switch name {
	case "day", "night":
		p.wideBanner(0, 0, width, h, false)
	case "mac":
		p.logo(width/10, width/10, width-width/10*2)
	default:
		p.logo(0, 0, width)
	}
	var buf bytes.Buffer
	png.Encode(&buf, p.Image())
	return buf.Bytes()
}

func IconBytes() []byte {
	var head, data bytes.Buffer
	le := binary.LittleEndian
	sizes := []int{16, 24, 32, 48, 64, 128, 256}
	for _, h := range []uint16{0, 1, uint16(len(sizes))} {
		binary.Write(&head, le, h)
	}
	for _, size := range sizes {
		p := newPaint(size, size, 1, light)
		p.logo(0, 0, size)
		var b bytes.Buffer
		png.Encode(&b, p.Image())
		head.Write([]byte{byte(size), byte(size), 0, 0, 1, 0, 32, 0})
		binary.Write(&head, le, uint32(b.Len()))
		binary.Write(&head, le, uint32(6+16*len(sizes)+data.Len()))
		data.Write(b.Bytes())
	}
	return append(head.Bytes(), data.Bytes()...)
}
func (p *paint) icon(name string, x, y, sz int, col shade) {
	p.Push()
	defer p.Pop()
	p.Translate(float64(x)-float64(sz)*.5, float64(y)-float64(sz)*.5)
	z := float64(sz) / 24
	p.Scale(z, z)
	line := func(a ...float64) { p.stroke(col, 1.8, a...) }
	circle := func(cx, cy, r float64) { p.DrawCircle(cx, cy, r); p.SetLineWidth(1.7); p.brush(col); p.Stroke() }
	frame := func(x, y, w, h, r float64) {
		p.DrawRoundedRectangle(x, y, w, h, r)
		p.SetLineWidth(1.7)
		p.brush(col)
		p.Stroke()
	}
	switch name {
	case "home":
		line(3, 10, 12, 2.5, 21, 10, 21, 21, 15, 21, 15, 14, 9, 14, 9, 21, 3, 21, 3, 10)
	case "devices", "monitor":
		frame(2, 4, 20, 13, 1.7)
		line(8, 21, 16, 21)
		line(12, 17, 12, 21)
		if name == "devices" {
			p.box(13, 9, 11, 15, 2, p.rail)
			frame(15, 11, 7, 11, 1.4)
		}
	case "window":
		frame(2, 4, 20, 16, 2)
		line(2, 9, 22, 9)
		line(5, 6.5, 6, 6.5)
	case "import":
		line(5, 2, 14, 2, 20, 8, 20, 22, 5, 22, 5, 2)
		line(14, 3, 14, 8, 20, 8)
		line(9, 15, 12, 12, 15, 15)
		line(12, 12, 12, 19)
	case "history":
		p.DrawArc(12, 12, 9.4, 3.4, 9.1)
		p.SetLineWidth(1.85)
		p.brush(col)
		p.Stroke()
		line(2.5, 4, 2.5, 10, 8, 10)
		line(12, 7, 12, 12, 16, 14)
	case "logs":
		frame(5, 3, 14, 18, 2)
		line(8, 8, 16, 8)
		line(8, 12, 16, 12)
		line(8, 16, 13, 16)
	case "settings":
		for i := 0; i < 24; i++ {
			r := 8.7
			if i%4 < 2 {
				r = 10.6
			}
			a := float64(i) * math.Pi / 12
			xx, yy := 12+r*math.Cos(a), 12+r*math.Sin(a)
			if i == 0 {
				p.MoveTo(xx, yy)
			} else {
				p.LineTo(xx, yy)
			}
		}
		p.ClosePath()
		p.brush(col)
		p.SetLineWidth(1.7)
		p.Stroke()
		circle(12, 12, 3.5)
	case "shield":
		line(12, 2, 3.5, 5.5, 4, 14, 6, 18, 12, 22, 18, 18, 20, 14, 20.5, 5.5, 12, 2)
		line(8, 12, 11, 15, 16, 9)
	case "right":
		line(9, 5, 16, 12, 9, 19)
	case "left":
		line(15, 5, 8, 12, 15, 19)
	case "down":
		line(5, 9, 12, 16, 19, 9)
	case "add":
		line(3, 12, 21, 12)
		line(12, 3, 12, 21)
	case "min":
		line(4, 12, 20, 12)
	case "max":
		frame(4, 4, 16, 16, 1.5)
	case "restore":
		frame(4, 7, 13, 13, 1)
		line(7, 6, 7, 4, 20, 4, 20, 17, 18, 17)
	case "close":
		line(5, 5, 19, 19)
		line(5, 19, 19, 5)
	case "pause":
		frame(5, 4, 4, 16, .8)
		frame(15, 4, 4, 16, .8)
	case "play":
		line(6, 3, 20, 12, 6, 21, 6, 3)
	case "check":
		circle(12, 12, 9.6)
		line(7.5, 12, 11, 15.5, 16.5, 9)
	case "warn":
		circle(12, 12, 9.6)
		line(12, 7, 12, 13)
		p.dot(12, 17, 1, col)
	case "out":
		line(5, 19, 19, 5, 8, 5)
		line(19, 5, 19, 16)
	case "in":
		line(19, 5, 5, 19, 16, 19)
		line(5, 19, 5, 8)
	case "refresh":
		p.DrawArc(12, 12, 9, 3.7, 6.02)
		p.DrawArc(12, 12, 9, .55, 2.91)
		p.SetLineWidth(1.8)
		p.brush(col)
		p.Stroke()
		line(15, 10, 21, 10, 21, 4)
		line(3, 20, 3, 14, 9, 14)
	case "power":
		p.DrawArc(12, 12, 9, -.92, 4.07)
		p.SetLineWidth(1.8)
		p.brush(col)
		p.Stroke()
		line(12, 2, 12, 12)
	case "bell":
		line(4, 17, 6, 13, 6, 8, 8, 5, 12, 4, 16, 5, 18, 8, 18, 13, 20, 17, 4, 17)
		line(10, 20, 12, 21, 14, 20)
	case "theme":
		circle(12, 12, 5)
		for i := 0; i < 8; i++ {
			a := float64(i) * math.Pi / 4
			u, v := math.Cos(a), math.Sin(a)
			line(12+u*8, 12+v*8, 12+u*10.5, 12+v*10.5)
		}
	case "download":
		line(12, 3, 12, 15, 7, 10)
		line(12, 15, 17, 10)
		line(3, 15, 3, 20, 21, 20, 21, 15)
	case "drive":
		line(2, 13, 5, 4, 19, 4, 22, 13)
		frame(2, 13, 20, 7, 1.5)
		line(6, 16, 8, 16)
	case "text":
		p.DrawRoundedRectangle(2, 2, 20, 20, 4.5)
		p.grad(5, 2, 14, 20, 0x4eb7ff, 0x0e60ea, 0x1546c0)
		p.stroke(0xffffff, 1.85, 7, 9, 7, 7, 17, 7, 17, 9)
		p.stroke(0xffffff, 1.85, 12, 7, 12, 17)
		p.stroke(0xffffff, 1.6, 10, 17, 14, 17)
	case "picture":
		p.DrawRoundedRectangle(1, 3, 22, 18, 4)
		p.grad(4, 3, 12, 18, 0x66e0c3, 0x00b680)
		p.dot(8, 9, 2, 0xffffff)
		p.poly(0xb0f4d9, 3, 18, 9, 12, 14, 18)
		p.poly(0xffffff, 9, 18, 15, 10, 21, 17, 21, 18)
	case "folder":
		p.box(1, 5, 10, 9, 2, 0xffa410)
		p.box(1, 7, 22, 13, 2, 0xffb620)
		p.box(2, 8, 20, 6, 2, 0xffedbb)
		p.DrawRoundedRectangle(1, 10, 22, 11, 2.6)
		p.grad(1, 10, 2, 11, 0xffda76, 0xffa212)
	default:
		circle(12, 12, 9)
	}
}
func (p *paint) wall(x, y, w, h float64, mute bool) {
	p.Push()
	defer p.Pop()
	p.Translate(x, y)
	p.Scale(w/120, h/72)
	p.DrawRectangle(0, 0, 120, 72)
	p.grad(38, 0, 54, 72, 0xa6caff, 0x6bd2ff, 0x2660ef, 0x1414a1)
	p.MoveTo(0, 57)
	p.CubicTo(44, 50, 48, -8, 85, 13)
	p.CubicTo(102, 23, 108, 23, 120, 10)
	p.LineTo(120, 72)
	p.LineTo(0, 72)
	p.ClosePath()
	p.grad(34, 13, 24, 50, 0xbbfaff, 0x227cff, 0x1021b3)
	p.MoveTo(0, 68)
	p.CubicTo(48, 63, 48, 0, 87, 15)
	p.CubicTo(62, 21, 88, 54, 120, 36)
	p.LineTo(120, 72)
	p.LineTo(0, 72)
	p.ClosePath()
	p.grad(35, 20, 60, 36, 0x54c7ff, 0x172fda, 0x615dfa)
	p.MoveTo(23, 72)
	p.CubicTo(54, 66, 54, 17, 86, 15)
	p.CubicTo(66, 29, 78, 55, 120, 31)
	p.LineTo(120, 72)
	p.ClosePath()
	p.grad(53, 12, 22, 60, 0xb0f7ff, 0x249cff, 0x112cd1)
	p.MoveTo(45, 72)
	p.CubicTo(72, 38, 102, 56, 120, 30)
	p.LineTo(120, 72)
	p.ClosePath()
	p.grad(67, 49, 13, 28, 0x5f82ff, 0x3145ff, 0x0017a4)
	for _, v := range []float64{0, 9} {
		p.MoveTo(18+v, 72)
		p.CubicTo(46+v, 55, 56, 13, 84+v, 14)
		p.SetLineWidth(.8)
		p.brush(0xb9edff)
		p.Stroke()
	}
	if mute {
		p.SetRGBA(.55, .60, .66, .85)
		p.DrawRectangle(0, 0, 120, 72)
		p.Fill()
	}
}
func (p *paint) computer(x, y, w int, laptop, muted bool) {
	p.Push()
	defer p.Pop()
	p.Translate(float64(x), float64(y))
	z := float64(w) / 50
	p.Scale(z, z)
	edge := shade(0x21395b)
	if muted {
		edge = 0x8797ad
	}
	if laptop {
		p.box(5, 4, 40, 28, 3, edge)
		p.wall(7, 6, 36, 23, muted)
		p.poly(0xbacde8, 5, 31, 45, 31, 50, 34, 48, 36, 2, 36, 0, 34)
		p.stroke(0x8597b4, 1, 1, 35, 49, 35)
	} else {
		p.box(20, 26, 10, 10, 2, 0xa8bedc)
		p.box(14, 36, 22, 2, 1, 0xb2c5e0)
		p.box(2, 1, 46, 31, 3, edge)
		p.wall(4, 3, 42, 26, muted)
		p.box(2, 29, 46, 3, 1, 0xb7cee9)
	}
}
func (p *paint) wideBanner(x, y, w, h int, update bool) {
	p.Push()
	defer p.Pop()
	p.Translate(float64(x), float64(y))
	a, b := float64(w), float64(h)
	p.DrawRoundedRectangle(0, 0, a, b, 13)
	p.grad(0, 0, a, b, p.sky, p.skyEnd)
	p.DrawRoundedRectangle(0, 0, a, b, 13)
	p.Clip()
	p.MoveTo(a*.13, b)
	p.CubicTo(a*.45, b*.98, a*.42, b*.06, a*.69, b*.36)
	p.QuadraticTo(a*.92, b*.60, a, b*.09)
	p.LineTo(a, b)
	p.ClosePath()
	p.SetRGBA(1, 1, 1, .22)
	if p.paper == dark.paper {
		p.SetRGBA(1, 1, 1, .07)
	}
	p.Fill()
	p.MoveTo(a*.32, b)
	p.CubicTo(a*.6, b*.42, a*.75, b*1.1, a, b*.40)
	p.LineTo(a, b)
	p.ClosePath()
	p.Fill()
	p.MoveTo(a*.24, b)
	p.CubicTo(a*.55, b*.27, a*.65, b*1.25, a, b*.05)
	p.SetLineWidth(1.3)
	p.SetRGBA(1, 1, 1, .38)
	p.Stroke()
	p.ResetClip()
	scale := math.Min(b/155, a*.50/365)
	p.Translate(a-377*scale, (b-150*scale)/2)
	p.Scale(scale, scale)
	if update {
		p.Translate(57, 0)
		p.updateArt()
		return
	}
	for _, cx := range []int{77, 240} {
		p.SetRGBA(.11, .24, .56, .025)
		for i := 0; i < 14; i++ {
			p.DrawEllipse(float64(cx), 132, float64(88-i*4), 14-float64(i)*.72)
			p.Fill()
		}
	}
	p.SetDash(2, 5)
	p.MoveTo(129, 16)
	p.QuadraticTo(175, -1, 234, 24)
	p.SetLineWidth(1.4)
	p.brush(0x84acfa)
	p.Stroke()
	p.SetDash()
	p.poly(0x869fce, 72, 91, 99, 95, 98, 125, 107, 130, 60, 125, 69, 121)
	p.poly(0xd8e8fa, 60, 122, 109, 127, 95, 133, 42, 126)
	p.stroke(0x6b83af, 2, 42, 126, 96, 133, 108, 129)
	p.Push()
	p.Translate(19, 13)
	p.Shear(0, .129)
	p.box(-4, 1, 132, 86, 6, 0x87a1cb)
	p.box(-2, 0, 131, 85, 6, 0xdbeafe)
	p.box(0, 0, 129, 85, 5, 0x253e64)
	p.wall(4, 4, 121, 76, false)
	p.Pop()
	p.Push()
	p.Translate(220, 44)
	p.Shear(-.064, -.156)
	p.Scale(.96, .96)
	p.box(2, 0, 100, 69, 4, 0x819ec5)
	p.box(0, 0, 100, 69, 4, 0x203458)
	p.wall(4, 4, 92, 60, false)
	p.Pop()
	p.Translate(0, -3)
	p.poly(0x8da6cb, 173, 137, 278, 129, 315, 96, 314, 102, 282, 136, 179, 145, 173, 143)
	p.poly(0xcbdff7, 173, 137, 215, 113, 315, 96, 280, 131, 173, 142)
	p.poly(0x627da5, 198, 128, 219, 115, 306, 100, 286, 117)
	for i := 0; i < 9; i++ {
		q := float64(i) * 10
		p.stroke(0xc2d6f1, .78, 217+q, 115-.16*q, 199+q*1.06, 129-.15*q)
	}
	for i := 0; i < 4; i++ {
		q := float64(i)
		p.stroke(0xc2d6f1, .8, 219-q*6, 115+q*4, 307-q*5, 101+q*5)
	}
	p.poly(0xa5bfe4, 219, 134, 229, 127, 260, 123, 252, 131)
	p.Translate(0, 3)
	p.dot(268, 19, 2, 0xffffff)
	p.poly(0xffffff, 310, 62, 312, 68, 317, 70, 312, 72, 310, 77, 308, 72, 303, 70, 308, 68)
	p.stroke(0x1264ed, 4, 161, 60, 199, 60, 190, 51)
	p.stroke(0x1264ed, 4, 199, 60, 190, 69)
	p.stroke(0x277bff, 4, 201, 84, 162, 84, 171, 75)
	p.stroke(0x277bff, 4, 162, 84, 171, 93)
	p.poly(0xffffff, 180, 11, 182, 17, 188, 19, 182, 21, 180, 27, 178, 21, 172, 19, 178, 17)
}
func (p *paint) updateArt() {
	p.DrawEllipse(151, 131, 87, 12)
	p.SetRGBA(.14, .27, .53, .08)
	p.Fill()
	p.Push()
	p.RotateAbout(-.24, 144, 75)
	p.DrawEllipse(144, 75, 126, 41)
	p.SetRGBA(1, 1, 1, .6)
	p.SetLineWidth(1)
	p.Stroke()
	p.Pop()
	p.dot(88, 35, 2, 0xffffff)
	p.dot(179, 20, 2, 0xffffff)
	p.dot(238, 27, 4, 0x78a4f4)
	p.dot(22, 102, 3, 0xffffff)
	p.poly(0xffffff, 55, 25, 57, 32, 63, 34, 57, 36, 55, 43, 53, 36, 46, 34, 53, 32)
	p.Push()
	p.RotateAbout(-.24, 144, 75)
	p.DrawEllipse(144, 75, 106, 28)
	p.SetRGBA(1, 1, 1, .68)
	p.SetDash(2, 5)
	p.SetLineWidth(1)
	p.Stroke()
	p.Pop()
	p.poly(0x8da7ce, 65, 92, 215, 92, 215, 112, 164, 140, 65, 121)
	p.MoveTo(65, 96)
	p.LineTo(165, 117)
	p.LineTo(165, 139)
	p.LineTo(65, 120)
	p.ClosePath()
	p.grad(65, 111, 100, 22, 0xb9d2ef, 0xe0edff, 0xa3bde0)
	p.dot(145, 123, 4, 0xffffff)
	p.dot(145, 123, 3, 0x13bf90)
	p.poly(0xe0efff, 65, 94, 123, 73, 215, 91, 165, 118)
	p.poly(0x456099, 85, 91, 125, 78, 196, 89, 155, 105)
	p.stroke(0x49638b, 3, 85, 111, 112, 117)
	p.poly(0x86cfff, 115, 15, 133, 8, 168, 15, 151, 24)
	p.poly(0x5481e8, 149, 24, 168, 15, 168, 52, 191, 48, 197, 58, 148, 99, 132, 99)
	p.MoveTo(115, 15)
	p.LineTo(151, 23)
	p.LineTo(151, 59)
	p.LineTo(180, 64)
	p.LineTo(139, 103)
	p.LineTo(90, 48)
	p.LineTo(115, 53)
	p.ClosePath()
	p.grad(132, 14, 0, 82, 0x71d5ff, 0x327afd, 0x184de0)
	p.poly(0xf1f8ff, 180, 94, 202, 84, 224, 94, 222, 117, 215, 128, 202, 136, 188, 128, 180, 116)
	p.poly(0x16bd91, 184, 97, 202, 88, 220, 97, 218, 116, 211, 126, 202, 131, 191, 124, 184, 115)
	p.stroke(0xffffff, 4, 193, 108, 200, 115, 211, 102)
}
