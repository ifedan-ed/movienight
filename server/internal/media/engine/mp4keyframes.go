package engine

// The picture's keyframes of an MP4 or QuickTime file, read from its index
// (the moov box) as matroskaKeyframes reads a Matroska file's Cues: no
// packet of the film is read, so a 17 GB film takes milliseconds where
// ffprobe's seeks took 14-31 s on the media host's disks.
//
// The index is the picture track's sample tables: stts (each sample's
// length, so its decode time), ctts (each sample's offset from decode to
// presentation time), stss (which samples are keyframes; none listed means
// every sample is one) and the edit list (elst), which ffmpeg applies to
// the times it hands out. A fragmented file keeps its samples in moof
// boxes instead, each with its decode time (tfdt) and samples (trun), read
// box by box.
// The times are made to equal ffmpeg's packet times exactly, since a cut
// must land on a keyframe ffmpeg's -ss seeks to (TestMP4Keyframes checks
// them against ffprobe's).

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
)

// mp4Keyframes reads the keyframes of the picture track that is ffprobe's
// stream number stream (ffmpeg makes a stream of every trak, in order), in
// seconds of the file's own timestamps.
func mp4Keyframes(file string, stream int) ([]float64, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	// The top-level boxes, by their headers alone: moov can be at the start
	// or after gigabytes of mdat, and a fragmented file's moof boxes are
	// spread through it.
	var moov []byte
	type span struct{ off, size int64 }
	var moofs []span
	for off := int64(0); off+8 <= st.Size(); {
		var h [16]byte
		if _, err := f.ReadAt(h[:8], off); err != nil {
			return nil, err
		}
		size := int64(binary.BigEndian.Uint32(h[:4]))
		kind := string(h[4:8])
		switch size {
		case 1:
			if _, err := f.ReadAt(h[8:16], off+8); err != nil {
				return nil, err
			}
			size = int64(binary.BigEndian.Uint64(h[8:16]))
		case 0:
			size = st.Size() - off
		}
		if size < 8 {
			return nil, errors.New("a damaged box")
		}
		switch kind {
		case "moov":
			if size > 256<<20 {
				return nil, fmt.Errorf("a moov of %d bytes", size)
			}
			moov = make([]byte, size)
			if _, err := f.ReadAt(moov, off); err != nil {
				return nil, err
			}
		case "moof":
			if size > 64<<20 {
				return nil, fmt.Errorf("a moof of %d bytes", size)
			}
			moofs = append(moofs, span{off, size})
		}
		off += size
	}
	if moov == nil {
		return nil, errors.New("no moov")
	}
	top := boxesOf(moov, 0, len(moov))
	if len(top) != 1 {
		return nil, errors.New("a damaged moov")
	}
	movieScale := uint32(0)
	var traks []box
	var mvex *box
	for _, b := range boxesOf(moov, top[0].body, top[0].end) {
		switch b.kind {
		case "mvex":
			mvex = &b
		case "mvhd":
			o := b.body + 4 + 8
			if moov[b.body] == 1 {
				o = b.body + 4 + 16
			}
			if o+4 <= b.end {
				movieScale = binary.BigEndian.Uint32(moov[o:])
			}
		case "trak":
			traks = append(traks, b)
		}
	}
	if stream < 0 || stream >= len(traks) {
		return nil, errors.New("the picture's track is not where ffprobe put it")
	}
	t, err := readTrak(moov, traks[stream])
	if err != nil {
		return nil, err
	}
	if !t.video {
		return nil, errors.New("the picture's track is not where ffprobe put it")
	}
	if t.timescale == 0 || movieScale == 0 {
		return nil, errors.New("no timescale")
	}
	empty, start, err := t.editShift(movieScale)
	if err != nil {
		return nil, err
	}
	// Every sample's presentation time, in the track's timescale: the
	// moov's, then a fragmented file's in its moof boxes (ffmpeg puts the
	// first fragment's samples in the moov unless the moov is written
	// empty), each fragment from its own decode time (tfdt).
	all := t.samplesOf()
	if mvex != nil {
		defDur, defFlags := trexDefaults(moov, *mvex, t.id)
		for _, m := range moofs {
			b := make([]byte, m.size)
			if _, err := f.ReadAt(b, m.off); err != nil {
				return nil, err
			}
			more, err := fragmentSamples(b, t.id, defDur, defFlags)
			if err != nil {
				return nil, err
			}
			all = append(all, more...)
		}
	}
	// ffmpeg's times: the track starts at the edit's media time, and with
	// an edit list the whole track is moved back when its first shown
	// sample would start after zero (mov_fix_index's min_corrected_pts);
	// an empty edit then delays it by its length.
	shift := -start
	if len(t.edits) > 0 {
		low := int64(-1)
		for _, sm := range all {
			if p := sm.pts + shift; p >= 0 && (low < 0 || p < low) {
				low = p
			}
		}
		if low > 0 {
			shift -= low
		}
	}
	shift += empty
	var kf []float64
	for _, sm := range all {
		if sm.sync {
			kf = append(kf, float64(sm.pts+shift)/float64(t.timescale))
		}
	}
	return uniqueSorted(kf), nil
}

// mp4Sample is one sample's presentation time (track timescale, before the
// edit list) and whether it is a keyframe.
type mp4Sample struct {
	pts  int64
	sync bool
}

// trakIndex is what is read of one trak.
type trakIndex struct {
	id        uint32
	timescale uint32
	video     bool
	samples   int
	stts      [][2]uint32 // sample count, sample length
	ctts      [][2]int64  // sample count, presentation offset
	stss      []uint32    // keyframes' sample numbers, from 1; nil: all
	hasStss   bool
	edits     [][2]int64 // segment duration (movie timescale), media time (-1: empty)
}

func readTrak(b []byte, trak box) (*trakIndex, error) {
	t := &trakIndex{}
	u32 := func(o int) uint32 { return binary.BigEndian.Uint32(b[o:]) }
	var walk func(parent box)
	walk = func(parent box) {
		for _, c := range boxesOf(b, parent.body, parent.end) {
			switch c.kind {
			case "mdia", "minf", "stbl", "edts":
				walk(c)
			case "tkhd":
				o := c.body + 4 + 8
				if b[c.body] == 1 {
					o = c.body + 4 + 16
				}
				if o+4 <= c.end {
					t.id = u32(o)
				}
			case "mdhd":
				o := c.body + 4 + 8
				if b[c.body] == 1 {
					o = c.body + 4 + 16
				}
				if o+4 <= c.end {
					t.timescale = u32(o)
				}
			case "hdlr":
				// The media's handler (under mdia); QuickTime has a data
				// handler under minf too, which says nothing of the track.
				if parent.kind == "mdia" && c.body+12 <= c.end {
					t.video = string(b[c.body+8:c.body+12]) == "vide"
				}
			case "elst":
				if c.body+8 > c.end {
					continue
				}
				v1 := b[c.body] == 1
				n := int(u32(c.body + 4))
				o := c.body + 8
				for range n {
					if v1 {
						if o+20 > c.end {
							break
						}
						t.edits = append(t.edits, [2]int64{int64(binary.BigEndian.Uint64(b[o:])), int64(binary.BigEndian.Uint64(b[o+8:]))})
						o += 20
					} else {
						if o+12 > c.end {
							break
						}
						t.edits = append(t.edits, [2]int64{int64(u32(o)), int64(int32(u32(o + 4)))})
						o += 12
					}
				}
			case "stts":
				n := int(u32(c.body + 4))
				for i, o := 0, c.body+8; i < n && o+8 <= c.end; i, o = i+1, o+8 {
					t.stts = append(t.stts, [2]uint32{u32(o), u32(o + 4)})
					t.samples += int(u32(o))
				}
			case "ctts":
				// Version 0 offsets are unsigned by the standard, but
				// ffmpeg reads them as signed, as some muxers write them.
				n := int(u32(c.body + 4))
				for i, o := 0, c.body+8; i < n && o+8 <= c.end; i, o = i+1, o+8 {
					t.ctts = append(t.ctts, [2]int64{int64(u32(o)), int64(int32(u32(o + 4)))})
				}
			case "stss":
				t.hasStss = true
				n := int(u32(c.body + 4))
				for i, o := 0, c.body+8; i < n && o+4 <= c.end; i, o = i+1, o+4 {
					t.stss = append(t.stss, u32(o))
				}
			}
		}
	}
	walk(trak)
	return t, nil
}

// samplesOf is every sample of the moov's tables: its presentation time
// (decode time plus its ctts offset) and whether it is a keyframe.
func (t *trakIndex) samplesOf() []mp4Sample {
	out := make([]mp4Sample, 0, t.samples)
	var dts int64
	sample := uint32(1)
	si := 0                 // the next stss entry
	ci, used := 0, int64(0) // the ctts run, and how many of its samples are past
	for _, run := range t.stts {
		for range run[0] {
			var off int64
			for ci < len(t.ctts) && used >= t.ctts[ci][0] {
				ci, used = ci+1, 0
			}
			if ci < len(t.ctts) {
				off = t.ctts[ci][1]
				used++
			}
			for t.hasStss && si < len(t.stss) && t.stss[si] < sample {
				si++ // an out-of-order or repeated entry
			}
			out = append(out, mp4Sample{pts: dts + off, sync: !t.hasStss || (si < len(t.stss) && t.stss[si] == sample)})
			dts += int64(run[1])
			sample++
		}
	}
	return out
}

// editShift reads the edit list as ffmpeg applies it: an empty edit at
// the start delays the track by its length (empty: movie timescale turned
// into the track's), and the first edit with media starts the track at its
// media time (start). Only that common shape is
// read: more than one edit with media (a file cut by its edit list) is
// left to ffprobe.
func (t *trakIndex) editShift(movieScale uint32) (empty, start int64, err error) {
	var emptyLen int64
	media := 0
	for _, e := range t.edits {
		if e[1] == -1 {
			if media == 0 {
				emptyLen += e[0]
			}
			continue
		}
		media++
		if media == 1 {
			start = e[1]
		}
	}
	if media > 1 {
		return 0, 0, errors.New("an edit list with several edits")
	}
	return emptyLen * int64(t.timescale) / int64(movieScale), start, nil
}

// trexDefaults is the track's default sample length and flags for its
// fragments (mvex → trex).
func trexDefaults(b []byte, mvex box, id uint32) (dur, flags uint32) {
	for _, c := range boxesOf(b, mvex.body, mvex.end) {
		if c.kind == "trex" && c.body+24 <= c.end && binary.BigEndian.Uint32(b[c.body+4:]) == id {
			return binary.BigEndian.Uint32(b[c.body+12:]), binary.BigEndian.Uint32(b[c.body+20:])
		}
	}
	return 0, 0
}

// fragmentSamples reads one moof's samples of track id: the fragment's
// decode time (tfdt), each sample's length and composition offset (trun,
// else tfhd's or trex's defaults) and whether it is a keyframe (the
// sample_is_non_sync_sample flag clear).
func fragmentSamples(b []byte, id, defDur, defFlags uint32) ([]mp4Sample, error) {
	top := boxesOf(b, 0, len(b))
	if len(top) != 1 || top[0].kind != "moof" {
		return nil, errors.New("a damaged moof")
	}
	u32 := func(o int) uint32 { return binary.BigEndian.Uint32(b[o:]) }
	var out []mp4Sample
	for _, traf := range boxesOf(b, top[0].body, top[0].end) {
		if traf.kind != "traf" {
			continue
		}
		dur, flags := defDur, defFlags
		var decode int64
		haveDecode, mine := false, false
		var runs []box
		for _, c := range boxesOf(b, traf.body, traf.end) {
			switch c.kind {
			case "tfhd":
				if c.body+8 > c.end {
					return nil, errors.New("a damaged tfhd")
				}
				tf := u32(c.body) & 0xFFFFFF
				mine = u32(c.body+4) == id
				o := c.body + 8
				if tf&0x1 != 0 {
					o += 8 // base_data_offset
				}
				if tf&0x2 != 0 {
					o += 4 // sample_description_index
				}
				if tf&0x8 != 0 && o+4 <= c.end {
					dur = u32(o)
					o += 4
				}
				if tf&0x10 != 0 {
					o += 4 // default_sample_size
				}
				if tf&0x20 != 0 && o+4 <= c.end {
					flags = u32(o)
				}
			case "tfdt":
				if b[c.body] == 1 && c.body+12 <= c.end {
					decode, haveDecode = int64(binary.BigEndian.Uint64(b[c.body+4:])), true
				} else if c.body+8 <= c.end {
					decode, haveDecode = int64(u32(c.body+4)), true
				}
			case "trun":
				runs = append(runs, c)
			}
		}
		if !mine {
			continue
		}
		if !haveDecode {
			return nil, errors.New("a fragment without tfdt")
		}
		for _, r := range runs {
			if r.body+8 > r.end {
				return nil, errors.New("a damaged trun")
			}
			word := u32(r.body)
			rf := word & 0xFFFFFF
			n := int(u32(r.body + 4))
			o := r.body + 8
			if rf&0x1 != 0 {
				o += 4 // data_offset
			}
			first, haveFirst := uint32(0), false
			if rf&0x4 != 0 {
				first, haveFirst = u32(o), true
				o += 4
			}
			for i := range n {
				d, fl, off := dur, flags, int64(0)
				if rf&0x100 != 0 {
					d = u32(o)
					o += 4
				}
				if rf&0x200 != 0 {
					o += 4 // sample_size
				}
				if rf&0x400 != 0 {
					fl = u32(o)
					o += 4
				}
				if rf&0x800 != 0 {
					// Signed in version 1; ffmpeg reads version 0's as
					// signed too.
					off = int64(int32(u32(o)))
					o += 4
				}
				if i == 0 && haveFirst {
					fl = first
				}
				if o > r.end {
					return nil, errors.New("a damaged trun")
				}
				out = append(out, mp4Sample{pts: decode + off, sync: fl&0x10000 == 0})
				decode += int64(d)
			}
		}
	}
	return out, nil
}
