package engine

// Just enough of fragmented MP4 to join a remux run's pieces into segments.
//
// A remux run writes one piece per keyframe (keyframes.go says why):
// styp, sidx and one moof+mdat fragment. A segment is the pieces from its
// start to the next segment's start, joined: the first piece's styp, then
// every piece's fragment. The sidx boxes are left out: each indexes only
// its own piece, and HLS players don't need them. Every fragment carries
// its own decode time (tfdt; ffmpeg's frag_discont) and its sample data
// offsets count from its own moof, so fragments join as they are.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

type box struct {
	kind       string
	start, end int // the whole box, header included
	body       int
}

// boxesOf lists the boxes in b[start:end]; one running past end ends the
// list (a head read short).
func boxesOf(b []byte, start, end int) []box {
	var out []box
	for o := start; o+8 <= end; {
		size := int(binary.BigEndian.Uint32(b[o:]))
		kind := string(b[o+4 : o+8])
		header := 8
		switch size {
		case 1:
			if o+16 > end {
				return out
			}
			size = int(binary.BigEndian.Uint64(b[o+8:]))
			header = 16
		case 0:
			size = end - o
		}
		if size < header {
			return out
		}
		out = append(out, box{kind: kind, start: o, end: min(o+size, end), body: o + header})
		o += size
	}
	return out
}

// fragmentTracks is the init segment's tracks: each one's timescale and
// whether it is the picture.
type fragmentTracks map[uint32]struct {
	timescale uint32
	video     bool
}

// readTracks reads the tracks of an init segment (moov → trak → tkhd, mdhd,
// hdlr).
func readTracks(path string) (fragmentTracks, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := fragmentTracks{}
	for _, moov := range boxesOf(b, 0, len(b)) {
		if moov.kind != "moov" {
			continue
		}
		for _, trak := range boxesOf(b, moov.body, moov.end) {
			if trak.kind != "trak" {
				continue
			}
			var id, scale uint32
			video := false
			for _, c := range boxesOf(b, trak.body, trak.end) {
				switch c.kind {
				case "tkhd":
					o := c.body + 4 + 8
					if b[c.body] == 1 {
						o = c.body + 4 + 16
					}
					if o+4 <= c.end {
						id = binary.BigEndian.Uint32(b[o:])
					}
				case "mdia":
					for _, m := range boxesOf(b, c.body, c.end) {
						switch m.kind {
						case "mdhd":
							o := m.body + 4 + 8
							if b[m.body] == 1 {
								o = m.body + 4 + 16
							}
							if o+4 <= m.end {
								scale = binary.BigEndian.Uint32(b[o:])
							}
						case "hdlr":
							if m.body+12 <= m.end {
								video = string(b[m.body+8:m.body+12]) == "vide"
							}
						}
					}
				}
			}
			if id != 0 && scale != 0 {
				out[id] = struct {
					timescale uint32
					video     bool
				}{scale, video}
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("the init segment has no tracks")
	}
	return out, nil
}

// pieceStart is when a piece's picture begins, in seconds on the segments'
// clock: its first video sample's presentation time, the fragment's decode
// time (tfdt) plus that sample's composition offset (trun). The sample is
// the keyframe the piece was cut at, so this is the keyframe's own time.
// Only the head of the file is read.
func pieceStart(path string, tracks fragmentTracks) (float64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	head := make([]byte, 64<<10)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return 0, err
	}
	head = head[:n]
	for _, moof := range boxesOf(head, 0, len(head)) {
		if moof.kind != "moof" {
			continue
		}
		for _, traf := range boxesOf(head, moof.body, moof.end) {
			if traf.kind != "traf" {
				continue
			}
			var id uint32
			var decode uint64
			var shift int64
			haveDecode := false
			for _, c := range boxesOf(head, traf.body, traf.end) {
				switch c.kind {
				case "tfhd":
					if c.body+8 <= c.end {
						id = binary.BigEndian.Uint32(head[c.body+4:])
					}
				case "tfdt":
					if head[c.body] == 1 && c.body+12 <= c.end {
						decode, haveDecode = binary.BigEndian.Uint64(head[c.body+4:]), true
					} else if c.body+8 <= c.end {
						decode, haveDecode = uint64(binary.BigEndian.Uint32(head[c.body+4:])), true
					}
				case "trun":
					shift = firstCompositionOffset(head, c)
				}
			}
			if t, ok := tracks[id]; ok && t.video && haveDecode {
				return (float64(decode) + float64(shift)) / float64(t.timescale), nil
			}
		}
		break // only the first fragment
	}
	return 0, fmt.Errorf("%s: no picture fragment", path)
}

// firstCompositionOffset is a trun's first sample's composition time
// offset (0 when it lists none): version 1 offsets are signed.
func firstCompositionOffset(b []byte, trun box) int64 {
	if trun.body+8 > trun.end {
		return 0
	}
	word := binary.BigEndian.Uint32(b[trun.body:])
	version, flags := word>>24, word&0xFFFFFF
	if flags&0x800 == 0 {
		return 0
	}
	o := trun.body + 8 // version and flags, sample_count
	for _, f := range []uint32{0x1, 0x4, 0x100, 0x200, 0x400} {
		// data_offset, first_sample_flags, then the first sample's
		// duration, size and flags, each when present.
		if flags&f != 0 {
			o += 4
		}
	}
	if o+4 > trun.end {
		return 0
	}
	raw := binary.BigEndian.Uint32(b[o:])
	if version == 0 {
		return int64(raw)
	}
	return int64(int32(raw))
}

// joinPieces writes the pieces, in order, as one segment at dst: the
// first piece's styp, then each piece's boxes but styp and sidx. It is
// written beside dst and renamed, so dst appears complete or not at all.
func joinPieces(dst string, pieces []string) error {
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	for i, p := range pieces {
		b, err := os.ReadFile(p)
		if err != nil {
			return fail(err)
		}
		for _, bx := range boxesOf(b, 0, len(b)) {
			if bx.kind == "sidx" || (bx.kind == "styp" && i > 0) {
				continue
			}
			if _, err := out.Write(b[bx.start:bx.end]); err != nil {
				return fail(err)
			}
		}
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
