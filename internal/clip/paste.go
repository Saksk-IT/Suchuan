package clip

import (
	"bytes"
	"image/jpeg"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/tiff"
)

// File URLs are local Finder selections. Do not open network URLs, paths to
// the volume root, or names that would change meaning on the wire.
func filePath(s string) (string, error) {
	u, e := url.Parse(s)
	if e != nil || u.Scheme != "file" || (u.Host != "" && !strings.EqualFold(u.Host, "localhost")) || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", Invalid
	}
	return finderPath(u.Path)
}

func finderPath(path string) (string, error) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\x00") || !utf8.ValidString(path) {
		return "", Invalid
	}
	p := strings.TrimSuffix(path, "/")
	if p == "" {
		return "", Invalid
	}
	for _, part := range strings.Split(p[1:], "/") {
		if part == "" || part == "." || part == ".." {
			return "", Invalid
		}
	}
	return p, nil
}

func asPNG(kind string, b []byte) ([]byte, error) {
	if kind == "public.png" && ValidPNG(b) {
		return b, nil
	}
	if len(b) == 0 || len(b) > 4*MaxPixels+(1<<20) {
		return nil, Invalid
	}
	config, decode := tiff.DecodeConfig, tiff.Decode
	if kind == "public.jpeg" {
		config, decode = jpeg.DecodeConfig, jpeg.Decode
	} else if kind != "public.tiff" {
		return nil, Invalid
	}
	c, e := config(bytes.NewReader(b))
	if e != nil || c.Height <= 0 || c.Width <= 0 || c.Width > MaxPixels/c.Height {
		return nil, Invalid
	}
	img, e := decode(bytes.NewReader(b))
	if e != nil {
		return nil, Invalid
	}
	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if enc.Encode(&out, img) != nil || out.Len() > MaxImage {
		return nil, Invalid
	}
	return out.Bytes(), nil
}

// StageFiles builds a complete tree in a private, randomly named cache
// directory. Expose its top-level URLs only after every digest was verified.
// A hard link is local to the cache and avoids a second full copy.
func StageFiles(d Item) (roots []string, err error) {
	if d.Kind != Files || d.CacheDir == "" || d.Pull == nil || d.Allowed == nil || !d.Allowed() || Check(d.Files) != nil {
		return nil, Invalid
	}
	if d.Hold != nil {
		defer d.Hold()()
	}
	if d.Prime != nil {
		if err = d.Prime(); err != nil {
			return nil, err
		}
	}
	dir, err := os.MkdirTemp(d.CacheDir, "sc-paste-")
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(dir)
		}
	}()
	for i, f := range d.Files {
		if !d.Allowed() {
			return nil, Invalid
		}
		rel := strings.ReplaceAll(f.Path, "\\", "/")
		if !filepath.IsLocal(rel) {
			return nil, Invalid
		}
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if !strings.Contains(rel, "/") {
			roots = append(roots, path)
		}
		if f.Dir {
			if err = os.Mkdir(path, 0700); err != nil {
				return nil, err
			}
			continue
		}
		tmp, e := d.Pull(i)
		if e != nil {
			return nil, e
		}
		if !d.Allowed() || filepath.Dir(tmp) != d.CacheDir {
			return nil, Invalid
		}
		if err = os.Link(tmp, path); err != nil {
			return nil, err
		}
		if d.Staged != nil {
			d.Staged(i, path)
		}
		os.Remove(tmp)
	}
	if !d.Allowed() {
		return nil, Invalid
	}
	return roots, nil
}
