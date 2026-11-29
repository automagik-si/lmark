package scrub

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"slices"
)

// zipLayout accounts for the bytes around the members that archive/zip reads.
// Self-extracting prefixes, alternate directories, ZIP64 and unindexed data
// have no role in this bounded candidate format.
func zipLayout(b []byte, reader *zip.Reader) bool {
	end := len(b) - 22 - len(reader.Comment)
	if end < 0 || string(b[end:end+4]) != "PK\x05\x06" {
		return false
	}
	footer := b[end:]
	u16 := func(b []byte) int { return int(binary.LittleEndian.Uint16(b)) }
	u32 := func(b []byte) int { return int(binary.LittleEndian.Uint32(b)) }
	count := len(reader.File)
	start := u32(footer[16:])
	if u16(footer[4:]) != 0 || u16(footer[6:]) != 0 || u16(footer[8:]) != count || u16(footer[10:]) != count ||
		u16(footer[20:]) != len(reader.Comment) || start > end || u32(footer[12:]) != end-start {
		return false
	}
	type extent struct{ first, after int }
	members := make([]extent, 0, count)
	for _, f := range reader.File {
		if end-start < 46 {
			return false
		}
		h := b[start:end]
		n, ext, comment := u16(h[28:]), u16(h[30:]), u16(h[32:])
		member := u32(h[42:])
		if string(h[:4]) != "PK\x01\x02" || u16(h[34:]) != 0 || 46+n+ext+comment > len(h) ||
			string(h[46:46+n]) != f.Name || !zipMetadata(h[46+n:46+n+ext]) {
			return false
		}
		start += 46 + n + ext + comment
		if member+30 > end {
			return false
		}
		local := b[member:end]
		if !bytes.HasPrefix(local, []byte("PK\x03\x04")) || u16(local[6:]) != int(f.Flags) ||
			u16(local[8:]) != int(f.Method) || f.Flags&1 != 0 || f.CompressedSize64 > uint64(end) {
			return false
		}
		nameLen, extraLen := u16(local[26:]), u16(local[28:])
		dataOffset := 30 + nameLen + extraLen
		if dataOffset > len(local) || string(local[30:30+nameLen]) != f.Name || !zipMetadata(local[30+nameLen:dataOffset]) {
			return false
		}
		observed, err := f.DataOffset()
		if err != nil || int(observed) != member+dataOffset {
			return false
		}
		after := dataOffset + int(f.CompressedSize64)
		if after > len(local) {
			return false
		}
		if f.Flags&8 != 0 {
			if bytes.HasPrefix(local[after:], []byte("PK\x07\x08")) {
				after += 4
			}
			if len(local)-after < 12 || !zipCheck(local[after:], f) {
				return false
			}
			after += 12
		} else if !zipCheck(local[14:], f) {
			return false
		}
		members = append(members, extent{member, member + after})
	}
	if start != end {
		return false
	}
	slices.SortFunc(members, func(a, b extent) int { return a.first - b.first })
	pos := 0
	for _, m := range members {
		if m.first != pos {
			return false
		}
		pos = m.after
	}
	return pos == u32(footer[16:])
}

func zipCheck(b []byte, f *zip.File) bool {
	return binary.LittleEndian.Uint32(b) == f.CRC32 &&
		uint64(binary.LittleEndian.Uint32(b[4:])) == f.CompressedSize64 &&
		uint64(binary.LittleEndian.Uint32(b[8:])) == f.UncompressedSize64
}
