// Package clip bridges system clipboard formats to transient application data.
package clip

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/image/bmp"
)

const (
	Text        = "文字"
	Picture     = "图片"
	Files       = "文件"
	MaxText     = 4 << 20
	MaxImage    = 64 << 20
	MaxPixels   = 32 << 20
	LegacyFiles = 4096
	MaxFiles    = 65536
	MaxList     = 64 << 20
	MaxHTML     = 8 << 20
	MaxPath     = 768
)

var Invalid = errors.New("不支持的剪贴板数据")
var ErrCount = errors.New("一次最多同步 65,536 个文件和目录，请分批复制")
var ErrSpace = errors.New("缓存磁盘空间不足，请清理空间后重试，需预留 1 GB")
var ErrPrepare = errors.New("已收到文件清单，请在传输记录中点「准备文件」")
var ErrSelection = errors.New("无法读取访达的文件列表，请在速传的传输记录中选择文件发送")

type Flags struct{ Text, Picture, Files bool }

type Entry struct {
	Path     string
	Size     int64
	Dir      bool
	Modified int64
}
type Item struct {
	Kind     string
	Bytes    []byte
	HTML     []byte
	Prime    func() error
	Hold     func() func()
	Prepared func(string)
	Staged   func(int, string)
	Files    []Entry
	Local    []string
	// Pull downloads one file from the current offer, after a paste request.
	Pull func(index int) (string, error)
	// Drop returns verified local paths for programs that cannot read virtual
	// files. It runs after a paste request and gives up after a short wait.
	Drop     func() ([]string, error)
	Allowed  func() bool
	PNGPath  string
	CacheDir string
}

func (d Item) Total() int64 {
	n := int64(len(d.Bytes) + len(d.HTML))
	for _, f := range d.Files {
		n += f.Size
	}
	return n
}
func (d Item) Label() string {
	if d.Kind == Text && len(d.HTML) > 0 {
		if bytes.Contains(d.HTML, []byte("<table")) {
			return "表格"
		}
		return "富文本"
	}
	if d.Kind != Files {
		return d.Kind
	}
	if len(d.Files) > 0 && d.Files[0].Dir {
		return "文件夹"
	}
	if len(d.Files) > 1 {
		return "多文件"
	}
	return Files
}

func (d Item) OnlyFolders() bool {
	if d.Kind != Files || len(d.Files) == 0 {
		return false
	}
	for _, f := range d.Files {
		if !f.Dir {
			return false
		}
	}
	return true
}

// Protocol v1 always uses Windows relative paths, even between two Macs.
func validateName(v string) bool {
	if v == "" || !utf8.ValidString(v) || !filepath.IsLocal(v) || strings.ContainsAny(v, "/:?*<>|\"\x00") || len(utf16.Encode([]rune(v))) > MaxPath {
		return false
	}
	for _, s := range strings.Split(v, `\`) {
		if s == "" || len(utf16.Encode([]rune(s))) > 255 || strings.TrimRight(s, ". ") != s || strings.IndexFunc(s, func(c rune) bool { return c < 32 }) >= 0 {
			return false
		}
		base, _, _ := strings.Cut(s, ".")
		base = strings.ToUpper(strings.TrimRight(base, " "))
		switch base {
		case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
			return false
		}
		if (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && len([]rune(base)) == 4 && strings.Contains("123456789¹²³", base[3:]) {
			return false
		}
	}
	return true
}
func LongPaths(files []Entry) bool {
	for _, f := range files {
		if len(f.Path) > 255 && len(utf16.Encode([]rune(f.Path))) > 255 {
			return true
		}
	}
	return false
}
func Check(files []Entry) error {
	if len(files) == 0 || len(files) > MaxFiles {
		return Invalid
	}
	paths := make(map[string]bool)
	var total int64
	for _, f := range files {
		p := strings.ToLower(f.Path)
		if !validateName(f.Path) || f.Size < 0 || f.Size > math.MaxInt64-total || f.Dir && f.Size != 0 {
			return Invalid
		}
		if _, dup := paths[p]; dup {
			return Invalid
		}
		if i := strings.LastIndexByte(p, '\\'); i >= 0 && !paths[p[:i]] {
			return Invalid
		}
		paths[p] = f.Dir
		total += f.Size
	}
	return nil
}
func Collect(roots []string) (Item, error) {
	d := Item{Kind: Files}
	for _, root := range roots {
		if !filepath.IsAbs(root) || strings.HasPrefix(root, `\\`) {
			return Item{}, Invalid
		}
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if len(d.Files) >= MaxFiles {
				return ErrCount
			}
			if entry.Type()&os.ModeSymlink != 0 || reparse(path) {
				return Invalid
			}
			rel, err := filepath.Rel(filepath.Dir(root), path)
			if err != nil {
				return err
			}
			s, err := entry.Info()
			if err != nil {
				return err
			}
			if !s.Mode().IsRegular() && !s.IsDir() {
				return Invalid
			}
			if filepath.Separator != '\\' {
				if strings.ContainsRune(rel, '\\') {
					return Invalid
				}
				rel = strings.ReplaceAll(rel, "/", "\\")
			}
			f := Entry{rel, s.Size(), s.IsDir(), s.ModTime().UnixNano()}
			if f.Dir {
				f.Size = 0
			}
			d.Files = append(d.Files, f)
			d.Local = append(d.Local, path)
			return nil
		})
		if err != nil {
			return Item{Kind: Files}, err
		}
	}
	return d, Check(d.Files)
}

var le = binary.LittleEndian

func ValidPNG(data []byte) bool {
	if len(data) > MaxImage {
		return false
	}
	c, e := png.DecodeConfig(bytes.NewReader(data))
	return e == nil && c.Width > 0 && c.Height > 0 && c.Width <= MaxPixels/c.Height
}
func DIBToPNG(data []byte) ([]byte, error) {
	if len(data) < 40 {
		return nil, Invalid
	}
	head := int(le.Uint32(data))
	if head != 40 && head != 108 && head != 124 || head > len(data) {
		return nil, Invalid
	}
	w, h := int(int32(le.Uint32(data[4:]))), int(int32(le.Uint32(data[8:])))
	top := h < 0
	if top {
		h = -h
	}
	if w <= 0 || h <= 0 || w > MaxPixels/h {
		return nil, Invalid
	}
	bits, codec := le.Uint16(data[14:]), le.Uint32(data[16:])
	off := head
	if codec == 3 && head == 40 {
		off += 12
	}
	if bits <= 8 {
		n := int(le.Uint32(data[32:]))
		if n == 0 {
			n = 1 << bits
		}
		if n > 256 {
			return nil, Invalid
		}
		off += 4 * n
	}
	if off > len(data) {
		return nil, Invalid
	}
	var img image.Image
	if (bits == 24 || bits == 32) && (codec == 0 || codec == 3) {
		bpp := int(bits / 8)
		stride := (w*bpp + 3) &^ 3
		if len(data)-off < h*stride {
			return nil, Invalid
		}
		rgba := image.NewNRGBA(image.Rect(0, 0, w, h))
		alpha := false
		for y := 0; y < h; y++ {
			src := y
			if !top {
				src = h - 1 - y
			}
			row := data[off+stride*src:]
			for x := 0; x < w; x++ {
				p := row[x*bpp:]
				a := byte(255)
				if bpp == 4 {
					a = p[3]
					if a != 0 {
						alpha = true
					}
				}
				rgba.SetNRGBA(x, y, color.NRGBA{p[2], p[1], p[0], a})
			}
		}
		if !alpha && bpp == 4 {
			for j := 3; j < len(rgba.Pix); j += 4 {
				rgba.Pix[j] = 255
			}
		}
		img = rgba
	} else {
		header := make([]byte, 14)
		copy(header, "BM")
		le.PutUint32(header[2:], uint32(len(data)+14))
		le.PutUint32(header[10:], uint32(off+14))
		var err error
		img, err = bmp.Decode(bytes.NewReader(append(header, data...)))
		if err != nil {
			return nil, err
		}
	}
	var out bytes.Buffer
	e := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := e.Encode(&out, img); err != nil {
		return nil, err
	}
	if out.Len() > MaxImage {
		return nil, Invalid
	}
	return out.Bytes(), nil
}
func PNGToDIB(data []byte) ([]byte, error) {
	if !ValidPNG(data) {
		return nil, Invalid
	}
	m, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	w, h := m.Bounds().Dx(), m.Bounds().Dy()
	d := make([]byte, 40+w*h*4)
	for i, x := range []int{40, w, h, 32<<16 | 1, 0, w * h * 4} {
		le.PutUint32(d[4*i:], uint32(x))
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(m.At(x, y)).(color.NRGBA)
			p := 40 + ((h-y-1)*w+x)*4
			d[p] = c.B
			d[p+1] = c.G
			d[p+2] = c.R
			d[p+3] = c.A
		}
	}
	return d, nil
}
