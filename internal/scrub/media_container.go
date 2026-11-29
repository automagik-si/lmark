package scrub

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type mediaLayout struct {
	payloadStart int
	payloadEnd   int
	nalLength    int
}

// The accepted profile is a self-contained MP4 with a single AVC track. A
// box outside this profile can carry metadata or change presentation.
func (a audit) mp4(data []byte, where string) (mediaLayout, error) {
	layout := mediaLayout{}
	count := 0
	err := a.mp4Boxes(data, 0, "", where, &layout, &count, 0)
	if err != nil {
		return layout, err
	}
	if layout.payloadStart == 0 || layout.nalLength == 0 {
		return layout, errors.New("MP4 is missing its video data or codec configuration")
	}
	return layout, nil
}

func (a audit) mp4Boxes(data []byte, offset int, parent, where string, layout *mediaLayout, count *int, depth int) error {
	if depth > maxDepth {
		return errors.New("MP4 box nesting limit reached")
	}
	for len(data) != 0 {
		(*count)++
		if len(data) < 8 || *count > maxItems {
			return errors.New("MP4 box header missing or box limit reached")
		}
		size, header := uint64(binary.BigEndian.Uint32(data)), 8
		if size == 1 && len(data) >= 16 {
			size, header = binary.BigEndian.Uint64(data[8:]), 16
		}
		if size < uint64(header) || size > uint64(len(data)) {
			return errors.New("invalid MP4 box size")
		}
		kind := string(data[4:8])
		body := data[header:size]
		loc := fmt.Sprintf("%s/box:%d", where, *count)
		if parent == "ilst" {
			a.text(latin1([]byte(kind)), loc+"/tag-name", 0)
			kind = "ilst-tag"
		}
		child, skip, err := a.mp4Box(kind, parent, body, offset+header, loc, layout)
		if err != nil {
			return err
		}
		if child {
			if len(body) < skip {
				return errors.New("truncated MP4 box")
			}
			if err := a.mp4Boxes(body[skip:], offset+header+skip, kind, where, layout, count, depth+1); err != nil {
				return err
			}
		}
		offset += int(size)
		data = data[size:]
	}
	return nil
}

func (a audit) mp4Box(kind, parent string, body []byte, offset int, where string, layout *mediaLayout) (bool, int, error) {
	switch parent + "/" + kind {
	case "/moov", "moov/trak", "trak/mdia", "trak/edts", "mdia/minf",
		"minf/dinf", "minf/stbl", "moov/udta", "meta/ilst", "ilst/ilst-tag":
		return true, 0, nil
	case "udta/meta":
		return true, 4, nil
	case "dinf/dref", "stbl/stsd":
		if len(body) < 8 || binary.BigEndian.Uint64(body) != 1 {
			return false, 0, errors.New("MP4 requires one local source and one sample description")
		}
		return true, 8, nil
	case "stsd/avc1":
		if len(body) < 78 || binary.BigEndian.Uint16(body[6:8]) != 1 {
			return false, 0, errors.New("invalid AVC sample entry")
		}
		name := body[42:74]
		if name[0] > 31 {
			return false, 0, errors.New("invalid AVC encoder name")
		}
		a.text(name[1:1+int(name[0])], where+"/encoder", 0)
		if len(bytes.TrimRight(name[1+int(name[0]):], "\x00")) != 0 {
			return false, 0, errors.New("AVC name padding contains data")
		}
		return true, 78, nil
	case "dref/url ":
		if !bytes.Equal(body, []byte{0, 0, 0, 1}) {
			return false, 0, errors.New("MP4 has a nonlocal data reference")
		}
	case "/ftyp":
		if len(body) < 8 || len(body)%4 != 0 {
			return false, 0, errors.New("invalid MP4 file type")
		}
		a.text(append(bytes.Clone(body[:4]), body[8:]...), where+"/brands", 0)
	case "/free":
		if len(bytes.Trim(body, "\x00")) != 0 {
			return false, 0, errors.New("MP4 padding contains data")
		}
	case "/mdat":
		if layout.payloadStart != 0 || len(body) == 0 {
			return false, 0, errors.New("MP4 requires exactly one video payload")
		}
		layout.payloadStart, layout.payloadEnd = offset, offset+len(body)
	case "avc1/avcC":
		if len(body) < 7 || body[0] != 1 || layout.nalLength != 0 {
			return false, 0, errors.New("invalid AVC configuration")
		}
		layout.nalLength = int(body[4]&3) + 1
		a.mediaTextRuns(body, where)
	case "mdia/hdlr", "meta/hdlr":
		if len(body) < 24 {
			return false, 0, errors.New("invalid MP4 handler")
		}
		name := bytes.TrimRight(body[24:], "\x00")
		a.text(name, where+"/handler", 0)
	case "moov/mvhd", "trak/tkhd", "edts/elst", "mdia/mdhd", "minf/vmhd",
		"stbl/stts", "stbl/stss", "stbl/ctts", "stbl/stsc", "stbl/stsz",
		"stbl/stco", "stbl/co64", "stbl/sdtp", "stbl/sgpd", "stbl/sbgp",
		"avc1/pasp", "avc1/colr", "avc1/btrt", "avc1/fiel":
		// Fixed-format playback structures. FFprobe and the independent
		// decoder must agree on the bounds and presentation timestamps.
		a.mediaTextRuns(body, where)
	default:
		if parent == "ilst-tag" && kind == "data" && len(body) >= 8 && binary.BigEndian.Uint32(body) == 1 {
			a.text(body[8:], where+"/tag", 0)
			break
		}
		return false, 0, errors.New("MP4 contains an unsupported box or metadata encoding")
	}
	return false, 0, nil
}

func (a audit) mediaTextRuns(body []byte, where string) {
	if !a.budget(body, where, 0) {
		return
	}
	n := 0
	for start := 0; start < len(body); {
		end := start
		for end < len(body) && body[end] >= 32 && body[end] <= 126 {
			end++
		}
		if end-start >= 6 {
			n++
			if n > maxItems {
				a.gap("decoding-limit", where, "media metadata text limit reached")
				return
			}
			a.text(body[start:end], fmt.Sprintf("%s/text:%d", where, n), 0)
		}
		start = end + 1
	}
}

type videoPacket struct {
	Pos  string `json:"pos"`
	Size string `json:"size"`
}

func (a audit) videoPackets(data []byte, packets []videoPacket, layout mediaLayout, where string) error {
	next := layout.payloadStart
	for i, packet := range packets {
		pos, posErr := strconv.Atoi(packet.Pos)
		n, sizeErr := strconv.Atoi(packet.Size)
		if posErr != nil || sizeErr != nil || pos != next || n < layout.nalLength || n > layout.payloadEnd-next {
			return errors.New("unindexed bytes or invalid video packet bounds")
		}
		if err := a.avcPacket(data[next:next+n], layout.nalLength, fmt.Sprintf("%s/packet:%d", where, i+1)); err != nil {
			return err
		}
		next += n
	}
	if next != layout.payloadEnd {
		return errors.New("video packets do not account for the MP4 payload")
	}
	return nil
}

func (a audit) avcPacket(data []byte, length int, where string) error {
	index := 0
	for len(data) > 0 {
		index++
		if len(data) <= length || index > maxItems {
			return errors.New("invalid AVC unit header or unit limit reached")
		}
		n := uint32(0)
		for _, b := range data[:length] {
			n = n<<8 | uint32(b)
		}
		data = data[length:]
		if n == 0 || uint64(n) > uint64(len(data)) {
			return errors.New("invalid AVC unit length")
		}
		unit := data[:n]
		data = data[n:]
		switch unit[0] & 31 {
		case 1, 5, 7, 8, 9:
		case 6:
			if err := a.avcSEI(unit[1:], where); err != nil {
				return err
			}
		default:
			return errors.New("unsupported AVC unit")
		}
	}
	return nil
}

func (a audit) avcSEI(data []byte, where string) error {
	data = bytes.ReplaceAll(data, []byte{0, 0, 3}, []byte{0, 0})
	for len(data) != 0 {
		if bytes.Equal(data, []byte{0x80}) {
			return nil
		}
		typ, rest, ok := seiValue(data)
		size, dataTail, valid := seiValue(rest)
		if !ok || !valid || size > len(dataTail) {
			break
		}
		payload := dataTail[:size]
		data = dataTail[size:]
		if typ != 5 || len(payload) < 16 {
			return errors.New("AVC contains unsupported supplemental metadata")
		}
		a.mediaTextRuns(payload[:16], where+"/supplemental-id")
		a.text(bytes.TrimRight(payload[16:], "\x00"), where+"/supplemental-text", 0)
	}
	return errors.New("invalid AVC supplemental metadata")
}

func seiValue(data []byte) (int, []byte, bool) {
	n := 0
	for i, v := range data {
		n += int(v)
		if v != 255 {
			return n, data[i+1:], true
		}
		if i > 1<<16 {
			break
		}
	}
	return 0, nil, false
}

func strictPNG(data []byte) error {
	if !bytes.HasPrefix(data, pngMagic) || len(data) < 33 || string(data[12:16]) != "IHDR" || data[24] != 8 {
		return errors.New("PNG is missing its header or is not an 8-bit still")
	}
	for data = data[8:]; len(data) >= 12; {
		n := int(binary.BigEndian.Uint32(data))
		kind := string(data[4:8])
		if n > len(data)-12 {
			break
		}
		if kind == "IEND" {
			if len(data) == 12 && n == 0 {
				return nil
			}
			break
		}
		if !slices.Contains(strings.Fields("IHDR PLTE IDAT tRNS sRGB pHYs gAMA cHRM bKGD tEXt zTXt iTXt"), kind) {
			return errors.New("PNG contains an unsupported chunk or animation")
		}
		data = data[n+12:]
	}
	return errors.New("invalid or trailing PNG data")
}
