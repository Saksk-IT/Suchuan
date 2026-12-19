package main

import (
	"bytes"
	"crypto/sha256"
	"debug/macho"
	"encoding/binary"
	"errors"
	"fmt"
)

// checkAdHoc checks only the local build format emitted by rcodesign. It
// does not assert a developer identity, notarization or Gatekeeper approval.
func checkAdHoc(exe, info, resources []byte) error {
	bad := errors.New("invalid ad-hoc code directory")
	f, err := macho.NewFile(bytes.NewReader(exe))
	if err != nil {
		return err
	}
	defer f.Close()
	sigAt := 0
	for _, l := range f.Loads {
		b := l.Raw()
		if len(b) >= 16 && f.ByteOrder.Uint32(b) == 0x1d {
			sigAt = int(f.ByteOrder.Uint32(b[8:]))
		}
	}
	if sigAt <= 0 || sigAt > len(exe)-12 {
		return bad
	}
	sb := exe[sigAt:]
	u := func(b []byte) int { return int(binary.BigEndian.Uint32(b)) }
	if u(sb) != 0xfade0cc0 || u(sb[4:]) > len(sb) || u(sb[4:]) < 12 {
		return bad
	}
	sb = sb[:u(sb[4:])]
	blobs := map[int][]byte{}
	n := u(sb[8:])
	if n > (len(sb)-12)/8 {
		return bad
	}
	for i := range n {
		slot, off := u(sb[12+8*i:]), u(sb[16+8*i:])
		if off > len(sb)-8 {
			return bad
		}
		size := u(sb[off+4:])
		if size < 8 || size > len(sb)-off {
			return bad
		}
		blobs[slot] = sb[off : off+size]
	}
	cd := blobs[0]
	if len(cd) < 44 || u(cd) != 0xfade0c02 || u(cd[12:])&2 == 0 || cd[36] != 32 || cd[37] != 2 || cd[39] > 20 {
		return bad
	}
	start, id, count, limit := u(cd[16:]), u(cd[20:]), u(cd[28:]), u(cd[32:])
	page := 1 << cd[39]
	if id >= len(cd) || !bytes.HasPrefix(cd[id:], []byte("app.suchuan.desktop\x00")) ||
		u(cd[24:]) != 3 || start < 96 || start+count*32 > len(cd) || limit != sigAt || count != (limit+page-1)/page {
		return bad
	}
	matches := func(slot int, b []byte) bool {
		pos := start + slot*32
		hash := sha256.Sum256(b)
		return bytes.Equal(cd[pos:pos+32], hash[:])
	}
	if len(blobs[2]) == 0 || !matches(-1, info) || !matches(-2, blobs[2]) || !matches(-3, resources) {
		return errors.New("bundle metadata digest mismatch")
	}
	for i := range count {
		if !matches(i, exe[i*page:min(limit, (i+1)*page)]) {
			return fmt.Errorf("executable digest mismatch on page %d", i)
		}
	}
	fmt.Printf("Ad-hoc integrity checked: %d pages, Info.plist, requirements, CodeResources\n", count)
	return nil
}
