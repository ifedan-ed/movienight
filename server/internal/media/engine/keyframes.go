package engine

// Where a remux's segments begin.
//
// A remux copies the picture, so a segment can only begin at one of the
// file's own keyframes. ffmpeg's HLS muxer picks those itself, counting
// seconds from wherever its run started, so a run started at a later
// segment (a seek, or a resume after the play's job was ended by a long
// pause) numbered the same stretch of film differently from the run before
// it: measured on The Martian, segment 216 of a run started at 200 began at
// 21:42.55, and the same segment of a run started at 216 at 21:34.46. A
// player that had read 213-215 from the first run and 216 from the second
// was handed eight seconds of film again, stamped with earlier times, after
// a pause of more than IdleAfter; Media3 and AVPlayer then drew the
// subtitles that many seconds off the picture.
//
// So the segments of a remux are fixed once per file, from its keyframes:
// segment n begins at the keyframe nearest to n x plan.SegmentSeconds
// (two segments never share one), its length in the playlist is exactly the stretch to the
// next, and every run, wherever it starts, cuts the film at those same
// keyframes (jobs.go). A segment is then the same film with the same
// times whichever run made it, and the playlist's times are the segments'
// own.
//
// The keyframes come from the file's index, read here directly: a
// Matroska file's Cues or an MP4's moov (mp4keyframes.go), each one read of
// a few hundred kilobytes to a few megabytes. For any other container
// (AVI, a file whose index can't be read here) ffprobe seeks to every
// probeEvery mark and reports the keyframe it lands on, which on a large
// file on spinning disks takes half a minute: WarmKeyframes does those
// when the media service starts. They are kept on disk (CacheDir/keyframes), keyed
// by the file's path, size and time, so each file is read once.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"movienight/server/internal/media/plan"
	"movienight/server/internal/media/probe"
)

const (
	keyframesDir = "keyframes"
	// keyframesVersion is written into every cached list; a list of
	// another version is read again (bump it when what is stored changes).
	keyframesVersion = 1
	// minSegment: two segment starts are never closer than this. Keyframes
	// a few frames apart (a scene cut) would otherwise make a segment of a
	// fraction of a second.
	minSegment = 1.0
	// probeEvery is how far apart ffprobe's seeks are in a file whose index
	// is not read here (an AVI): one keyframe per six seconds, so those
	// files' segments are about six seconds long. Seeking every
	// plan.SegmentSeconds instead would triple a walk that already takes
	// half a minute on spinning disks, for files that are rare.
	probeEvery = 6.0
	// keyframesTimeout bounds ffprobe's walk through a file without Cues.
	keyframesTimeout = 10 * time.Minute
)

// keyframeList is what is cached per file: its video keyframes, in seconds
// of the file's own timestamps (before StartTime is taken off).
type keyframeList struct {
	Version   int       `json:"version"`
	Size      int64     `json:"size"`
	MTime     int64     `json:"mtime"`
	Source    string    `json:"source"` // "cues", "moov" or "ffprobe"
	Keyframes []float64 `json:"keyframes"`
}

// keyframeCache finds and keeps the keyframes of files: in memory for the
// files played lately, on disk for every file played.
type keyframeCache struct {
	log     *slog.Logger
	dir     string
	ffprobe string
	mu      sync.Mutex
	m       map[string]*keyframeList // by path; checked against size and time
	group   singleflight.Group
}

func newKeyframeCache(cacheDir string, log *slog.Logger) *keyframeCache {
	return &keyframeCache{log: log, dir: filepath.Join(cacheDir, keyframesDir), ffprobe: "ffprobe", m: map[string]*keyframeList{}}
}

// get is the file's keyframes, from memory, from disk, or read now.
func (c *keyframeCache) get(ctx context.Context, file string, pr *probe.Probe) ([]float64, error) {
	st, err := os.Stat(file)
	if err != nil {
		return nil, ErrNotFound
	}
	fresh := func(l *keyframeList) bool {
		return l != nil && l.Version == keyframesVersion && l.Size == st.Size() && l.MTime == st.ModTime().UnixNano()
	}
	c.mu.Lock()
	if l := c.m[file]; fresh(l) {
		c.mu.Unlock()
		return l.Keyframes, nil
	}
	c.mu.Unlock()
	got, err, _ := c.group.Do(file, func() (any, error) {
		sum := sha256.Sum256([]byte(file))
		disk := filepath.Join(c.dir, hex.EncodeToString(sum[:12])+".json")
		var l *keyframeList
		if b, err := os.ReadFile(disk); err == nil {
			var d keyframeList
			if json.Unmarshal(b, &d) == nil && fresh(&d) {
				l = &d
				// Used: the sweep keeps it (sweepCache removes what no
				// play touched for keyframesKeep).
				now := time.Now()
				_ = os.Chtimes(disk, now, now)
			}
		}
		if l == nil {
			kf, source, err := c.read(context.WithoutCancel(ctx), file, pr)
			if err != nil {
				return nil, err
			}
			l = &keyframeList{Version: keyframesVersion, Size: st.Size(), MTime: st.ModTime().UnixNano(), Source: source, Keyframes: kf}
			if err := os.MkdirAll(c.dir, 0o755); err == nil {
				if b, err := json.Marshal(l); err == nil {
					tmp := disk + ".tmp"
					if os.WriteFile(tmp, b, 0o644) == nil {
						_ = os.Rename(tmp, disk)
					}
				}
			}
		}
		c.mu.Lock()
		if len(c.m) >= 256 {
			// A handful of films play at once; the rest is on disk.
			clear(c.m)
		}
		c.m[file] = l
		c.mu.Unlock()
		return l, nil
	})
	if err != nil {
		return nil, err
	}
	return got.(*keyframeList).Keyframes, nil
}

// read finds the file's video keyframes: the Cues of a Matroska file, else
// ffprobe. Sorted, each once.
func (c *keyframeCache) read(ctx context.Context, file string, pr *probe.Probe) ([]float64, string, error) {
	v, ok := pr.Video()
	if !ok {
		return nil, "", errors.New("the file has no picture")
	}
	// Why ffprobe is used, said in the log: a slow first play is then
	// explained.
	reason := "a " + pr.Container + " file has no index read here"
	if pr.Container == "mkv" || pr.Container == "webm" {
		kf, err := matroskaKeyframes(file, v.Index)
		if err == nil && len(kf) >= 2 {
			return kf, "cues", nil
		}
		// No Cues (a file written as a live stream) or none for the
		// picture: ffprobe finds them as for any other container.
		reason = "its Cues: " + errText(err, len(kf))
	}
	if pr.Container == "mp4" || pr.Container == "mov" {
		kf, err := mp4Keyframes(file, v.Index)
		if err == nil && len(kf) >= 2 {
			return kf, "moov", nil
		}
		// An index read here can't follow (an edit list of several
		// edits, a damaged box): ffprobe.
		reason = "its moov: " + errText(err, len(kf))
	}
	c.log.Info("media: keyframes by ffprobe", "file", file, "reason", reason)
	kf, err := c.probeKeyframes(ctx, file, v.Index, pr.StartTime, pr.Duration)
	if err != nil {
		return nil, "", err
	}
	return kf, "ffprobe", nil
}

// probeKeyframes asks ffprobe for the keyframe at every probeEvery mark:
// it seeks there (by the container's index) and reports the first packet
// of the picture, which a seek always lands on a keyframe for. One process
// for the whole file; only the packets at the marks are read.
func (c *keyframeCache) probeKeyframes(ctx context.Context, file string, stream int, startTime, duration float64) ([]float64, error) {
	ctx, cancel := context.WithTimeout(ctx, keyframesTimeout)
	defer cancel()
	var iv strings.Builder
	for t := 0.0; t < duration; t += probeEvery {
		if iv.Len() > 0 {
			iv.WriteByte(',')
		}
		// Absolute times (the file's own, StartTime included): a start
		// with no + is a time, not an offset.
		fmt.Fprintf(&iv, "%.3f%%+#1", startTime+t)
	}
	out, err := exec.CommandContext(ctx, c.ffprobe, "-v", "error", "-select_streams", strconv.Itoa(stream),
		"-read_intervals", iv.String(), "-show_entries", "packet=pts_time,dts_time,flags", "-of", "csv=p=0", file).Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("listing the keyframes took longer than %s", keyframesTimeout)
		}
		return nil, fmt.Errorf("ffprobe couldn't list the keyframes: %w", err)
	}
	var kf []float64
	for _, line := range strings.Split(string(out), "\n") {
		// pts, dts, flags. An AVI's packets have no pts ("N/A"): its
		// dts is the time ffmpeg makes (+genpts) for a keyframe.
		f := strings.Split(strings.TrimSpace(line), ",")
		if len(f) != 3 || !strings.HasPrefix(f[2], "K") {
			continue
		}
		t, err := strconv.ParseFloat(f[0], 64)
		if err != nil {
			t, err = strconv.ParseFloat(f[1], 64)
		}
		if err == nil {
			kf = append(kf, t)
		}
	}
	kf = uniqueSorted(kf)
	if len(kf) == 0 {
		return nil, errors.New("ffprobe found no keyframes")
	}
	return kf, nil
}

// errText says why an index gave no keyframe list.
func errText(err error, n int) string {
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("%d keyframes", n)
}

func uniqueSorted(v []float64) []float64 {
	sort.Float64s(v)
	out := v[:0]
	for i, t := range v {
		if i == 0 || t-out[len(out)-1] > 1e-6 {
			out = append(out, t)
		}
	}
	return out
}

// remuxStarts is where each segment of a remux begins, in seconds on the
// segments' clock (the file's timestamps minus StartTime, as
// -start_at_zero makes them): 0 first, then for every SegmentSeconds mark the
// keyframe nearest to it, skipping one that is not at least minSegment
// past the last start or that leaves less than minSegment before the end.
// The playlist lists these, and every run cuts there.
func remuxStarts(keyframes []float64, startTime, duration float64) []float64 {
	kf := make([]float64, len(keyframes))
	for i, k := range keyframes {
		kf[i] = k - startTime
	}
	starts := []float64{0}
	for mark := float64(plan.SegmentSeconds); mark < duration; mark += plan.SegmentSeconds {
		i := sort.SearchFloat64s(kf, mark) // the first keyframe at or after the mark
		best := -1
		for _, c := range []int{i - 1, i} {
			if c >= 0 && c < len(kf) && (best < 0 || math.Abs(kf[c]-mark) < math.Abs(kf[best]-mark)) {
				best = c
			}
		}
		if best < 0 {
			continue
		}
		k := kf[best]
		if k-starts[len(starts)-1] >= minSegment && duration-k >= minSegment {
			starts = append(starts, k)
		}
	}
	return starts
}

// gridStarts is where each segment of a transcode begins: every
// plan.SegmentSeconds, where ffmpeg forces a keyframe.
func gridStarts(duration float64) []float64 {
	n := Segments(duration)
	starts := make([]float64, n)
	for i := range starts {
		starts[i] = float64(i * plan.SegmentSeconds)
	}
	return starts
}

// segmentOf is the segment a time on the segments' clock falls in: the
// last start at or before it, give or take tol.
func segmentOf(starts []float64, t, tol float64) int {
	return sort.SearchFloat64s(starts, t+tol+1e-9) - 1
}

// ---------------------------------------------------------------- Matroska

// Matroska element IDs read here (with their length marker bits, as the
// specification writes them).
const (
	mkvEBML           = 0x1A45DFA3
	mkvSegment        = 0x18538067
	mkvSeekHead       = 0x114D9B74
	mkvSeek           = 0x4DBB
	mkvSeekID         = 0x53AB
	mkvSeekPosition   = 0x53AC
	mkvInfo           = 0x1549A966
	mkvTimestampScale = 0x2AD7B1
	mkvTracks         = 0x1654AE6B
	mkvTrackEntry     = 0xAE
	mkvTrackNumber    = 0xD7
	mkvTrackType      = 0x83
	mkvCues           = 0x1C53BB6B
	mkvCuePoint       = 0xBB
	mkvCueTime        = 0xB3
	mkvCueTrackPos    = 0xB7
	mkvCueTrack       = 0xF7
	mkvCluster        = 0x1F43B675
)

// matroskaKeyframes reads the picture's keyframes from a Matroska file's
// Cues: the index a player seeks by, which mkvmerge and ffmpeg write with
// an entry for every keyframe of the picture. stream is ffprobe's index of
// the picture, which is its place among the file's tracks. Times are the
// file's own, in seconds.
func matroskaKeyframes(file string, stream int) ([]float64, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := &ebml{f: f}
	id, size, err := r.header(0)
	if err != nil || id != mkvEBML {
		return nil, errors.New("not Matroska")
	}
	off := r.pos + size
	id, size, err = r.header(off)
	if err != nil || id != mkvSegment {
		return nil, errors.New("no Segment")
	}
	seg := r.pos // positions in the SeekHead count from here
	end := seg + size
	if size < 0 {
		end = math.MaxInt64
	}

	scale := int64(1_000_000) // TimestampScale's default: milliseconds
	var cuesAt int64 = -1
	tracks := []struct{ number, kind uint64 }{}
	var cues []byte

	// The top-level elements up to the first Cluster: the SeekHead, Info
	// and Tracks are there; the Cues usually after the Clusters, found
	// through the SeekHead.
	for off = seg; off < end; {
		id, size, err := r.header(off)
		if err != nil {
			break
		}
		body := r.pos
		if id == mkvCluster || size < 0 {
			break
		}
		switch id {
		case mkvSeekHead:
			b, err := r.read(body, size, 1<<20)
			if err != nil {
				return nil, err
			}
			for _, s := range children(b) {
				if s.id != mkvSeek {
					continue
				}
				var sid, spos uint64
				for _, e := range children(s.body) {
					switch e.id {
					case mkvSeekID:
						sid = uintOf(e.body)
					case mkvSeekPosition:
						spos = uintOf(e.body)
					}
				}
				if sid == mkvCues {
					cuesAt = seg + int64(spos)
				}
			}
		case mkvInfo:
			b, err := r.read(body, size, 1<<20)
			if err != nil {
				return nil, err
			}
			for _, e := range children(b) {
				if e.id == mkvTimestampScale {
					if v := uintOf(e.body); v > 0 {
						scale = int64(v)
					}
				}
			}
		case mkvTracks:
			b, err := r.read(body, size, 1<<22)
			if err != nil {
				return nil, err
			}
			for _, t := range children(b) {
				if t.id != mkvTrackEntry {
					continue
				}
				var num, kind uint64
				for _, e := range children(t.body) {
					switch e.id {
					case mkvTrackNumber:
						num = uintOf(e.body)
					case mkvTrackType:
						kind = uintOf(e.body)
					}
				}
				tracks = append(tracks, struct{ number, kind uint64 }{num, kind})
			}
		case mkvCues:
			if cues, err = r.read(body, size, 64<<20); err != nil {
				return nil, err
			}
		}
		off = body + size
	}
	if cues == nil && cuesAt >= 0 {
		id, size, err := r.header(cuesAt)
		if err != nil || id != mkvCues || size < 0 {
			return nil, errors.New("the SeekHead's Cues are not there")
		}
		if cues, err = r.read(r.pos, size, 64<<20); err != nil {
			return nil, err
		}
	}
	if cues == nil {
		return nil, errors.New("no Cues")
	}
	// ffprobe numbers the streams in the order of the TrackEntries.
	if stream < 0 || stream >= len(tracks) || tracks[stream].kind != 1 {
		return nil, errors.New("the picture's track is not where ffprobe put it")
	}
	video := tracks[stream].number
	var kf []float64
	for _, p := range children(cues) {
		if p.id != mkvCuePoint {
			continue
		}
		var t uint64
		mine := false
		for _, e := range children(p.body) {
			switch e.id {
			case mkvCueTime:
				t = uintOf(e.body)
			case mkvCueTrackPos:
				for _, c := range children(e.body) {
					if c.id == mkvCueTrack && uintOf(c.body) == video {
						mine = true
					}
				}
			}
		}
		if mine {
			kf = append(kf, float64(int64(t)*scale)/1e9)
		}
	}
	return uniqueSorted(kf), nil
}

// ebml reads element headers and bodies at offsets of a file.
type ebml struct {
	f   *os.File
	pos int64 // after the last header read: its body
}

// header reads the element header at off: its ID and its body's size
// (-1: unknown, the element runs to its parent's end).
func (r *ebml) header(off int64) (id uint64, size int64, err error) {
	br := bufio.NewReaderSize(io.NewSectionReader(r.f, off, 32), 32)
	id, n, err := vint(br, true)
	if err != nil {
		return 0, 0, err
	}
	sz, m, err := vint(br, false)
	if err != nil {
		return 0, 0, err
	}
	r.pos = off + int64(n+m)
	if sz == 1<<(7*m)-1 {
		return id, -1, nil
	}
	return id, int64(sz), nil
}

// read reads size bytes at off, refusing more than limit (a damaged size).
func (r *ebml) read(off, size, limit int64) ([]byte, error) {
	if size < 0 || size > limit {
		return nil, fmt.Errorf("an element of %d bytes", size)
	}
	b := make([]byte, size)
	if _, err := r.f.ReadAt(b, off); err != nil {
		return nil, err
	}
	return b, nil
}

// vint reads an EBML variable-length number: an ID keeps its length
// marker, a size drops it. n is how many bytes it took.
func vint(br io.ByteReader, keepMarker bool) (v uint64, n int, err error) {
	first, err := br.ReadByte()
	if err != nil {
		return 0, 0, err
	}
	n = 1
	for mask := byte(0x80); first&mask == 0; mask >>= 1 {
		n++
		if n > 8 {
			return 0, 0, errors.New("a bad EBML number")
		}
	}
	v = uint64(first)
	if !keepMarker {
		v &= uint64(0xFF >> n)
	}
	for i := 1; i < n; i++ {
		b, err := br.ReadByte()
		if err != nil {
			return 0, 0, err
		}
		v = v<<8 | uint64(b)
	}
	return v, n, nil
}

type element struct {
	id   uint64
	body []byte
}

// children splits an element's body into its child elements; a damaged
// one ends the list.
func children(b []byte) []element {
	var out []element
	for len(b) > 0 {
		br := &byteReader{b: b}
		id, _, err := vint(br, true)
		if err != nil {
			break
		}
		sz, m, err := vint(br, false)
		if err != nil {
			break
		}
		if sz == 1<<(7*m)-1 || br.i+int(sz) > len(b) || int(sz) < 0 {
			break
		}
		out = append(out, element{id: id, body: b[br.i : br.i+int(sz)]})
		b = b[br.i+int(sz):]
	}
	return out
}

// uintOf is an EBML unsigned integer element's value (big-endian, 0-8
// bytes).
func uintOf(b []byte) uint64 {
	if len(b) > 8 {
		return 0
	}
	var pad [8]byte
	copy(pad[8-len(b):], b)
	return binary.BigEndian.Uint64(pad[:])
}

type byteReader struct {
	b []byte
	i int
}

func (r *byteReader) ReadByte() (byte, error) {
	if r.i >= len(r.b) {
		return 0, io.EOF
	}
	r.i++
	return r.b[r.i-1], nil
}
