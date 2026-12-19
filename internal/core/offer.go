package core

import (
	"encoding/json"
	"io"
	"suchuan/internal/clip"
	"suchuan/internal/lan"
)

// The normal v1 path stays byte-compatible. A large list travels as a
// bounded body so that the general-purpose frame limit never has to grow.
func makeOffer(m manifest, d clip.Item, token string) (lan.Frame, []byte, bool, error) {
	f := lan.Frame{Op: "offer", Token: token}
	large := len(d.Files) > clip.LegacyFiles || clip.LongPaths(d.Files)
	body := d.Bytes
	if d.Kind == clip.Text && len(d.HTML) > 0 {
		m.HTML = len(d.HTML)
		body = make([]byte, 0, len(d.Bytes)+m.HTML)
		body = append(append(body, d.Bytes...), d.HTML...)
	}
	var err error
	if !large {
		f.Data, err = json.Marshal(m)
		large = len(f.Data) > lan.MaxHeader-1024
	}
	if large {
		body, err = json.Marshal(d.Files)
		if err != nil || len(body) > clip.MaxList {
			return f, nil, true, clip.Invalid
		}
		m.Files = nil
		m.Count = len(d.Files)
		f.Op = "offer-list"
		f.Data, err = json.Marshal(m)
	}
	f.Size = int64(len(body))
	return f, body, large, err
}

func readList(r io.Reader, size int64, n int) ([]clip.Entry, error) {
	if size < 2 || size > clip.MaxList || n < 1 || n > clip.MaxFiles {
		return nil, clip.Invalid
	}
	lr := &io.LimitedReader{R: r, N: size}
	dec := json.NewDecoder(lr)
	begin, err := dec.Token()
	if err != nil || begin != json.Delim('[') {
		return nil, clip.Invalid
	}
	list := make([]clip.Entry, n)
	for i := range list {
		if !dec.More() || dec.Decode(&list[i]) != nil {
			return nil, clip.Invalid
		}
	}
	end, err := dec.Token()
	if err != nil || end != json.Delim(']') || dec.InputOffset() != size || lr.N != 0 {
		return nil, clip.Invalid
	}
	return list, clip.Check(list)
}
