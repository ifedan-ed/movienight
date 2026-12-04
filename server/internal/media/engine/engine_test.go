package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"movienight/server/internal/media/mediatest"
	"movienight/server/internal/media/plan"
	"movienight/server/internal/media/probe"
	"movienight/server/internal/media/quality"
)

// These tests run the real ffmpeg on clips it made itself
// (package mediatest).

func newEngine(t *testing.T, maxTranscodes int) *Engine {
	t.Helper()
	mediatest.FFmpeg(t)
	e, err := New(Config{Prober: probe.Runner{}, CacheDir: t.TempDir(), MaxTranscodes: maxTranscodes,
		HW: HW{Kind: "none"}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e
}

// firstPTS is the first video and audio timestamps of an fMP4 segment
// (joined to its init segment), and the stream codecs, read by ffprobe.
func segmentInfo(t *testing.T, initPath, segPath string) (video float64, codecs string) {
	t.Helper()
	joined := filepath.Join(t.TempDir(), "seg.mp4")
	a, err := os.ReadFile(initPath)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(segPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(joined, append(a, b...), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "packet=pts_time",
		"-read_intervals", "%+#1", "-of", "csv=p=0", joined).Output()
	if err != nil {
		t.Fatal(err)
	}
	video, _ = strconv.ParseFloat(strings.TrimSpace(strings.Split(string(out), "\n")[0]), 64)
	out, err = exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name,channels", "-of", "csv=p=0", joined).Output()
	if err != nil {
		t.Fatal(err)
	}
	return video, strings.Join(strings.Fields(strings.ReplaceAll(string(out), "\n", " ")), " ")
}

func TestRemuxSegmentsAndSeek(t *testing.T) {
	e := newEngine(t, 1)
	file := filepath.Join(t.TempDir(), "film.mkv")
	mediatest.H264MKV(t, file)
	ctx := context.Background()
	r := Request{File: file, Plan: plan.Plan{Mode: plan.Remux, Audio: 1, AudioCopy: true, Burn: -1}, Play: "p1"}

	list, err := e.Playlist(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	last := Segments(20) - 1
	if !strings.Contains(string(list), fmt.Sprintf("hls/%d.m4s", last)) || strings.Contains(string(list), fmt.Sprintf("hls/%d.m4s", last+1)) ||
		!strings.Contains(string(list), `#EXT-X-MAP:URI="hls/init.mp4"`) {
		t.Fatalf("a 20 s file is %d segments:\n%s", last+1, list)
	}
	init, err := e.Init(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	seg, err := e.Segment(ctx, r, 0)
	if err != nil {
		t.Fatal(err)
	}
	if pts, codecs := segmentInfo(t, init, seg); pts > 0.2 || codecs != "h264 aac,1" {
		t.Fatalf("segment 0: pts %v codecs %q", pts, codecs)
	}
	// A remux copies the picture: ffmpeg is far ahead at once, so the last
	// segment is already there or about to be. The clip has a keyframe
	// every two seconds, so every segment starts on its grid mark.
	segLast, err := e.Segment(ctx, r, last)
	if err != nil {
		t.Fatal(err)
	}
	want := float64(last * plan.SegmentSeconds)
	if pts, _ := segmentInfo(t, init, segLast); pts < want-0.1 || pts > want+0.1 {
		t.Fatalf("segment %d starts at %v, want %v", last, pts, want)
	}
	if _, err := e.Segment(ctx, r, last+1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("past the end: %v", err)
	}
	// Remuxes are not counted against the transcode limit.
	if st := e.Status(); st.Transcodes != 0 || st.Jobs != 1 {
		t.Fatalf("status %+v", st)
	}
}

// A run started at a later segment (a resume, a seek) must carry the
// file's own time in its fragments, not in an empty edit at the start of
// the init segment: Safari applies that edit on top of where the player
// puts the fragment, so a resume buffered at twice its time and never
// played. ffprobe applies the edit too, so the boxes are read here.
func TestLaterRunHasNoEmptyEdit(t *testing.T) {
	mediatest.FFmpeg(t)
	file := filepath.Join(t.TempDir(), "film.mkv")
	mediatest.H264MKV(t, file)
	pr, err := probe.Runner{}.Run(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	args := hlsArgs(file, pr, plan.Plan{Mode: plan.Remux, Audio: 1, AudioCopy: true, Burn: -1}, 2, 12.001, dir, HW{Kind: "none"})
	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
	init, err := os.ReadFile(filepath.Join(dir, "init.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	for _, edit := range edits(init) {
		if edit == -1 {
			t.Fatal("init segment starts with an empty edit")
		}
	}
	seg, err := os.ReadFile(filepath.Join(dir, "p0.m4s"))
	if err != nil {
		t.Fatal(err)
	}
	if d := firstDecodeTime(seg); d == 0 {
		t.Fatal("the run's first piece starts at zero, not at the file's time")
	}
}

// edits is the media_time of every entry of every edit list (elst) box in
// b; -1 is an empty edit.
func edits(b []byte) []int64 {
	var out []int64
	for i := 0; ; i++ {
		j := strings.Index(string(b[i:]), "elst")
		if j < 0 || i+j+12 > len(b) {
			return out
		}
		i += j
		version := b[i+4]
		n := int(be(b[i+8 : i+12]))
		p := i + 12
		for range n {
			if version == 1 {
				out = append(out, int64(be(b[p+8:p+16])))
				p += 20
			} else {
				out = append(out, int64(int32(be(b[p+4:p+8]))))
				p += 12
			}
		}
	}
}

// firstDecodeTime is the baseMediaDecodeTime of the first tfdt box in b.
func firstDecodeTime(b []byte) uint64 {
	i := strings.Index(string(b), "tfdt")
	if i < 0 {
		return 0
	}
	if b[i+4] == 1 {
		return be(b[i+8 : i+16])
	}
	return be(b[i+8 : i+12])
}

// be reads a big-endian unsigned number.
func be(b []byte) uint64 {
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v
}

func TestTranscodeSeekRestartsAndLimit(t *testing.T) {
	e := newEngine(t, 1)
	// ffmpeg here is over in a second; the wrapper keeps each run alive
	// afterwards, as a real film's transcode would be, so the limit is
	// tested without a race. A kill ends the wrapper too (its process group).
	wrapper := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nffmpeg \"$@\" || exit $?\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.cfg.FFmpeg = wrapper
	file := filepath.Join(t.TempDir(), "film.mkv")
	mediatest.HEVCWithTracks(t, file)
	ctx := context.Background()
	// The German 5.1 track, mixed down to stereo AAC; the picture H.264.
	r := Request{File: file, Plan: plan.Plan{Mode: plan.Transcode, Audio: mediatest.HEVCAudioDE, Channels: 2, Burn: -1}, Play: "p1"}
	init, err := e.Init(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	// The init segment is complete when it is handed out, never the empty
	// file ffmpeg creates first (a browser can't start from that).
	if st, err := os.Stat(init); err != nil || st.Size() < 500 {
		t.Fatalf("init segment %v %v", st, err)
	}
	seg, err := e.Segment(ctx, r, 0)
	if err != nil {
		t.Fatal(err)
	}
	if pts, codecs := segmentInfo(t, init, seg); pts > 0.2 || codecs != "h264 aac,2" {
		t.Fatalf("segment 0: pts %v codecs %q", pts, codecs)
	}
	if st := e.Status(); st.Transcodes != 1 {
		t.Fatalf("a running transcode is not counted: %+v", st)
	}

	// A second play's transcode is refused while the only slot is taken.
	other := r
	other.Play = "p2"
	if _, err := e.Segment(ctx, other, 0); !errors.Is(err, ErrBusy) {
		t.Fatalf("over the limit: %v", err)
	}

	// Seeking to the last segment restarts ffmpeg there: its first
	// timestamp is that segment's start, exactly (a keyframe is forced on
	// every boundary). The clip is shorter than a real seek's distance
	// (lookahead), so the distance is lowered for it.
	e.lookahead = 1
	last := Segments(20) - 1
	segLast, err := e.Segment(ctx, r, last)
	if err != nil {
		t.Fatal(err)
	}
	init, _ = e.Init(ctx, r)
	want := float64(last * plan.SegmentSeconds)
	if pts, _ := segmentInfo(t, init, segLast); pts < want-0.01 || pts > want+0.2 {
		t.Fatalf("segment %d after a seek starts at %v, want %v", last, pts, want)
	}

	// Stopping the play ends ffmpeg, frees the slot and removes the folder.
	dir := filepath.Dir(segLast)
	if n := e.Stop("p1"); n != 1 {
		t.Fatalf("stopped %d jobs", n)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the play's folder is still there: %v", err)
	}
	if st := e.Status(); st.Transcodes != 0 || st.Jobs != 0 {
		t.Fatalf("after stop: %+v", st)
	}
	if _, err := e.Segment(ctx, other, 0); err != nil {
		t.Fatalf("the freed slot was not given to the next play: %v", err)
	}
}

// Burning in a picture subtitle is checked on its arguments: ffmpeg can
// only make picture subtitles from pictures, so a test file with one cannot
// be made here.
func TestBurnInArgs(t *testing.T) {
	p := &probe.Probe{Duration: 60, Streams: []probe.Stream{{Index: 0, Type: "video", Codec: "h264", Height: 1080},
		{Index: 1, Type: "audio", Codec: "aac", Channels: 2}, {Index: 2, Type: "subtitle", Codec: "hdmv_pgs_subtitle"}}}
	args := strings.Join(hlsArgs("/media/f.mkv", p, plan.Plan{Mode: plan.Transcode, Audio: 1, AudioCopy: true, Burn: 2}, 0, 0, "/tmp/j", HW{Kind: "none"}), " ")
	if !strings.Contains(args, "[0:2]scale[sub];[0:0][sub]overlay=eof_action=pass,format=yuv420p[v]") || !strings.Contains(args, "-map [v]") ||
		!strings.Contains(args, "-sn") {
		t.Fatalf("burn-in args %s", args)
	}
}

func TestIdlePlayEnds(t *testing.T) {
	e := newEngine(t, 1)
	e.cfg.IdleAfter = 300 * time.Millisecond
	file := filepath.Join(t.TempDir(), "film.mkv")
	mediatest.H264MKV(t, file)
	r := Request{File: file, Plan: plan.Plan{Mode: plan.Remux, Audio: 1, AudioCopy: true, Burn: -1}, Play: "idle"}
	seg, err := e.Segment(context.Background(), r, 0)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for e.Status().Jobs > 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if e.Status().Jobs != 0 {
		t.Fatal("an idle play was kept")
	}
	if _, err := os.Stat(filepath.Dir(seg)); !os.IsNotExist(err) {
		t.Fatal("an idle play's folder was kept")
	}
}

func TestSubtitlesAndFonts(t *testing.T) {
	e := newEngine(t, 1)
	dir := t.TempDir()
	file := filepath.Join(dir, "Film.mkv")
	mediatest.HEVCWithTracks(t, file)
	ext := mediatest.Sidecar(t, file, "en")
	ctx := context.Background()

	vtt, err := e.Subtitle(ctx, file, mediatest.HEVCSubSRT, "vtt")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(vtt); !strings.HasPrefix(string(b), "WEBVTT") || !strings.Contains(string(b), "Hello there") {
		t.Fatalf("SRT as WebVTT:\n%s", b)
	}
	ass, err := e.Subtitle(ctx, file, mediatest.HEVCSubASS, "ass")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(ass); !strings.Contains(string(b), "Styled line") || !strings.Contains(string(b), "[V4+ Styles]") {
		t.Fatalf("ASS kept as ASS:\n%s", b)
	}
	if _, err := e.Subtitle(ctx, file, mediatest.HEVCSubSRT, "ass"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an SRT asked for as ASS: %v", err)
	}
	if _, err := e.Subtitle(ctx, file, mediatest.HEVCAudioEN, "vtt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an audio stream asked for as a subtitle: %v", err)
	}

	body, err := e.External(ctx, file, filepath.Base(ext), "vtt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(body), "WEBVTT") || !strings.Contains(string(body), "A longer line") {
		t.Fatalf("external SRT as WebVTT:\n%s", body)
	}
	// Only the video's own subtitle files are reachable.
	if _, err := e.External(ctx, file, "../etc/passwd", "vtt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a name outside the video's subtitles: %v", err)
	}

	font, mime, err := e.Attachment(ctx, file, mediatest.HEVCFont)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(font); string(b) != "not really a font, but bytes all the same" || mime != "font/ttf" {
		t.Fatalf("font %q %q", b, mime)
	}
}

func TestPlaylistLengths(t *testing.T) {
	if Segments(18) != 9 || Segments(18.5) != 10 || Segments(0.5) != 1 || Segments(18.04) != 9 {
		t.Fatal("segment counts")
	}
	list := string(PlaylistOf(gridStarts(13), 13))
	if !strings.Contains(list, "#EXTINF:1.000,\nhls/6.m4s") || !strings.HasSuffix(list, "#EXT-X-ENDLIST\n") ||
		!strings.Contains(list, "#EXTINF:2.000,\nhls/5.m4s") || !strings.Contains(list, "#EXT-X-TARGETDURATION:2\n") {
		t.Fatalf("playlist:\n%s", list)
	}
}

func TestArgsChooseTheEncoder(t *testing.T) {
	p := &probe.Probe{Duration: 60, Streams: []probe.Stream{{Index: 0, Type: "video", Codec: "hevc", Height: 2160,
		Transfer: "smpte2084"}, {Index: 1, Type: "audio", Codec: "truehd", Channels: 8}}}
	pl := plan.Plan{Mode: plan.Transcode, Audio: 1, Channels: 6, Burn: -1, ToneMap: true}
	for _, c := range []struct {
		hw   HW
		want []string
	}{
		{HW{Kind: "none"}, []string{"libx264 -preset veryfast -x264-params subme=0", "format=yuv420p", "tonemap=tonemap=hable", "scale=-2:1080", "-ac 6", "-ss 30",
			"-maxrate 10000k -bufsize 20000k", "-b:a 384k"}},
		{HW{Kind: "vaapi", Device: "/dev/dri/renderD128"}, []string{"h264_vaapi", "vaapi=hw:/dev/dri/renderD128", "hwupload"}},
		{HW{Kind: "qsv", Device: "/dev/dri/renderD128"}, []string{"h264_qsv", "qsv=hw@va", "extra_hw_frames"}},
		{HW{Kind: "nvenc"}, []string{"h264_nvenc", "-forced-idr 1", "format=yuv420p"}},
	} {
		args := strings.Join(hlsArgs("/media/f.mkv", p, pl, 5, 30, "/tmp/j", c.hw), " ")
		for _, w := range c.want {
			if !strings.Contains(args, w) {
				t.Errorf("%s: %q missing from %s", c.hw.Kind, w, args)
			}
		}
	}
	// A remux copies the picture and tags HEVC as hvc1.
	args := strings.Join(hlsArgs("/media/f.mkv", p, plan.Plan{Mode: plan.Remux, Audio: 1, Channels: 2, Burn: -1}, 0, 0, "/tmp/j", HW{Kind: "none"}), " ")
	if !strings.Contains(args, "-c:v copy -tag:v hvc1") || strings.Contains(args, "-ss") || strings.Contains(args, "libx264") {
		t.Errorf("remux args %s", args)
	}
}

// The throttle pauses ffmpeg ten minutes ahead of the player and lets it
// go again at six, with nothing in between flapping.
func TestPaceKeepsTenMinutesAhead(t *testing.T) {
	if pauseAhead*plan.SegmentSeconds != 600 || resumeAhead*plan.SegmentSeconds != 360 {
		t.Fatalf("pause at %d s, resume at %d s", pauseAhead*plan.SegmentSeconds, resumeAhead*plan.SegmentSeconds)
	}
	for _, c := range []struct {
		paused bool
		ahead  int
		want   paceAction
	}{
		{false, -3, keepRun}, // the player waits on ffmpeg
		{false, pauseAhead - 1, keepRun},
		{false, pauseAhead, pauseRun},
		{true, pauseAhead, keepRun},
		{true, resumeAhead, keepRun},
		{true, resumeAhead - 1, resumeRun},
		{false, resumeAhead - 1, keepRun},
	} {
		if got := pace(c.paused, c.ahead); got != c.want {
			t.Errorf("paused %v ahead %d: %v, want %v", c.paused, c.ahead, got, c.want)
		}
	}
}

// A player with a long buffer asks for segment after segment as fast as
// they come, far ahead of what it shows. That is one run, never a seek:
// ffmpeg is not restarted on the way.
func TestReadingAheadIsNotASeek(t *testing.T) {
	e := newEngine(t, 1)
	file := filepath.Join(t.TempDir(), "long.mkv")
	// Two minutes: 20 segments, made in well under a second.
	out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=10:duration=120",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "10", "-an", file).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	ctx := context.Background()
	r := Request{File: file, Plan: plan.Plan{Mode: plan.Remux, Audio: -1, Burn: -1}, Play: "ahead"}
	if _, err := e.Init(ctx, r); err != nil {
		t.Fatal(err)
	}
	j := e.jobs[jobKey(r.Play, r.Plan)]
	j.mu.Lock()
	first := j.run
	j.mu.Unlock()
	for n := range 20 {
		if _, err := e.Segment(ctx, r, n); err != nil {
			t.Fatalf("segment %d: %v", n, err)
		}
	}
	j.mu.Lock()
	same := j.run == first
	j.mu.Unlock()
	if !same {
		t.Fatal("reading ahead restarted ffmpeg")
	}
}

// A Quality preset sizes the picture into its box, caps the bitrate at its
// own, and encodes the sound at its AAC bitrate; Original's transcode
// keeps a 4K film to 1080p by the same rule.
func TestQualityArgs(t *testing.T) {
	p := &probe.Probe{Duration: 60, Streams: []probe.Stream{{Index: 0, Type: "video", Codec: "h264", Width: 1920, Height: 800},
		{Index: 1, Type: "audio", Codec: "dts", Channels: 6}}}
	for _, c := range []struct {
		quality string
		hw      HW
		want    []string
		not     []string
	}{
		{"720p", HW{Kind: "none"}, []string{"scale=1280:534,format=yuv420p", "-crf 23 -maxrate 4000k -bufsize 8000k", "-ac 2 -b:a 128k"}, nil},
		{"480p", HW{Kind: "none"}, []string{"scale=854:356,format=yuv420p", "-maxrate 1500k -bufsize 3000k", "-ac 2 -b:a 96k"}, nil},
		// 1920x800 fits 1080p's box: no scale, only the lower ceiling.
		{"1080p", HW{Kind: "none"}, []string{"[0:0]null,format=yuv420p[v]", "-maxrate 8000k -bufsize 16000k", "-b:a 192k"}, []string{"scale="}},
		{"720p", HW{Kind: "nvenc"}, []string{"h264_nvenc", "-maxrate 4000k -bufsize 8000k"}, nil},
		// VAAPI and QSV keep constant quality at Original; a cap needs a
		// bitrate control of their own.
		{"720p", HW{Kind: "vaapi", Device: "/dev/dri/renderD128"}, []string{"-rc_mode VBR -b:v 4000k -maxrate 4000k"}, []string{"CQP"}},
		{"720p", HW{Kind: "qsv", Device: "/dev/dri/renderD128"}, []string{"-b:v 4000k -maxrate 4000k"}, []string{"global_quality"}},
	} {
		pl := plan.Plan{Mode: plan.Transcode, Audio: 1, Channels: 2, Burn: -1, Quality: c.quality}
		args := strings.Join(hlsArgs("/media/f.mkv", p, pl, 0, 0, "/tmp/j", c.hw), " ")
		for _, w := range c.want {
			if !strings.Contains(args, w) {
				t.Errorf("%s %s: %q missing from %s", c.quality, c.hw.Kind, w, args)
			}
		}
		for _, n := range c.not {
			if strings.Contains(args, n) {
				t.Errorf("%s %s: %q in %s", c.quality, c.hw.Kind, n, args)
			}
		}
	}
	// Original: CQP on VAAPI, as before.
	args := strings.Join(hlsArgs("/media/f.mkv", p, plan.Plan{Mode: plan.Transcode, Audio: 1, Channels: 2, Burn: -1}, 0, 0, "/tmp/j",
		HW{Kind: "vaapi", Device: "/dev/dri/renderD128"}), " ")
	if !strings.Contains(args, "-rc_mode CQP") || strings.Contains(args, "scale=") {
		t.Errorf("original vaapi args %s", args)
	}
	// A 4K scope film at Original fits 1080p by its width.
	wide := &probe.Probe{Duration: 60, Streams: []probe.Stream{{Index: 0, Type: "video", Codec: "hevc", Width: 3840, Height: 1600}}}
	if args := strings.Join(hlsArgs("/m/f.mkv", wide, plan.Plan{Mode: plan.Transcode, Audio: -1, Burn: -1}, 0, 0, "/tmp/j", HW{Kind: "none"}), " "); !strings.Contains(args, "scale=1920:800,") {
		t.Errorf("4K scope args %s", args)
	}
}

// size is a segment's picture size, read by ffprobe (joined to its init).
func size(t *testing.T, initPath, segPath string) string {
	t.Helper()
	joined := filepath.Join(t.TempDir(), "seg.mp4")
	a, _ := os.ReadFile(initPath)
	b, _ := os.ReadFile(segPath)
	if err := os.WriteFile(joined, append(a, b...), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height",
		"-of", "csv=s=x:p=0", joined).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// A 1080p file played at 720p: the real ffmpeg makes 1280x720 segments,
// and the same play at Original (a remux) is another job in another
// folder, so the two sizes never share a segment.
func TestQualityMakesSmallerSegmentsInTheirOwnFolder(t *testing.T) {
	e := newEngine(t, 2)
	file := filepath.Join(t.TempDir(), "film.mkv")
	mediatest.H264MKV1080(t, file)
	ctx := context.Background()
	if _, ok := quality.Lookup("720p"); !ok {
		t.Fatal("no 720p preset")
	}
	small := Request{File: file, Plan: plan.Plan{Mode: plan.Transcode, Audio: 1, Channels: 2, Burn: -1, Quality: "720p"}, Play: "q1"}
	orig := Request{File: file, Plan: plan.Plan{Mode: plan.Remux, Audio: 1, AudioCopy: true, Burn: -1}, Play: "q1"}

	init, err := e.Init(ctx, small)
	if err != nil {
		t.Fatal(err)
	}
	seg, err := e.Segment(ctx, small, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := size(t, init, seg); got != "1280x720" {
		t.Fatalf("a 720p segment is %s", got)
	}
	if _, codecs := segmentInfo(t, init, seg); codecs != "h264 aac,2" {
		t.Fatalf("720p codecs %q", codecs)
	}

	oInit, err := e.Init(ctx, orig)
	if err != nil {
		t.Fatal(err)
	}
	oSeg, err := e.Segment(ctx, orig, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := size(t, oInit, oSeg); got != "1920x1080" {
		t.Fatalf("the original's segment is %s", got)
	}
	if filepath.Dir(seg) == filepath.Dir(oSeg) {
		t.Fatalf("both qualities write into %s", filepath.Dir(seg))
	}
	if st := e.Status(); st.Jobs != 2 || st.Transcodes > 1 {
		t.Fatalf("status %+v", st)
	}
	// Ending the play (a switch of quality does this first) removes both.
	if n := e.Stop("q1"); n != 2 {
		t.Fatalf("stopped %d jobs", n)
	}
}

// A resumed play's first run starts at the resume point (Request.At, from
// the ticket) when the player asks for the init segment before any
// segment: it is not converted from 0:00 first and then again at the
// resume point (seen live 2026-12-01: ffmpeg started at segment 0, then 3 s
// later at 104).
func TestInitStartsAtTheResumePoint(t *testing.T) {
	e := newEngine(t, 1)
	file := filepath.Join(t.TempDir(), "film.mkv")
	mediatest.H264MKV(t, file)
	ctx := context.Background()
	// 13 s is in segment 6 (12 s to 14 s).
	r := Request{File: file, Plan: plan.Plan{Mode: plan.Remux, Audio: 1, AudioCopy: true, Burn: -1}, Play: "p-resume", At: 13}

	if _, err := e.Playlist(ctx, r); err != nil {
		t.Fatal(err)
	}
	init, err := e.Init(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	seg6, err := e.Segment(ctx, r, 6)
	if err != nil {
		t.Fatal(err)
	}
	if pts, _ := segmentInfo(t, init, seg6); pts < 11.9 || pts > 12.1 {
		t.Fatalf("segment 6 starts at %v, want 12", pts)
	}
	if _, err := e.Segment(ctx, r, 7); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(init)
	for _, n := range []string{"0.m4s", "5.m4s"} {
		if exists(filepath.Join(dir, n)) {
			t.Fatalf("%s was made: the run started before the resume point", n)
		}
	}
	// Start over after all: the segment asked for wins.
	seg0, err := e.Segment(ctx, r, 0)
	if err != nil {
		t.Fatal(err)
	}
	if pts, _ := segmentInfo(t, init, seg0); pts > 0.2 {
		t.Fatalf("segment 0 starts at %v", pts)
	}
}

func TestSegmentAt(t *testing.T) {
	starts := []float64{0, 6, 12, 18}
	for _, c := range []struct {
		t    float64
		want int
	}{{0, 0}, {5.9, 0}, {6, 1}, {13, 2}, {18, 3}, {500, 3}, {-1, 0}} {
		if got := segmentAt(starts, c.t); got != c.want {
			t.Errorf("segmentAt(%v) = %d, want %d", c.t, got, c.want)
		}
	}
	if segmentAt(nil, 10) != 0 {
		t.Error("no segments: 0")
	}
}

// Prepare starts a play's ffmpeg before the player asks for anything (the
// API calls it with the watch answer), at the segment holding the expected
// start: the first segment is then on disk by the time the player's request
// comes, and is served without another run. Preparing again, or the
// player's own requests, leave that run alone; a transcode with no free
// slot is refused and leaves no job behind.
func TestPrepareStartsTheRunBeforeThePlayer(t *testing.T) {
	e := newEngine(t, 1)
	// The wrapper keeps the run alive after its work, as a long film's
	// transcode would be, so its slot stays taken (as in
	// TestTranscodeSeekRestartsAndLimit).
	wrapper := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nffmpeg \"$@\" || exit $?\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.cfg.FFmpeg = wrapper
	file := filepath.Join(t.TempDir(), "film.mkv")
	mediatest.H264MKV(t, file)
	ctx := context.Background()
	// 9 s is in segment 4 (8 s to 10 s).
	r := Request{File: file, Plan: plan.Plan{Mode: plan.Transcode, Audio: 1, Channels: 2, Burn: -1}, Play: "early", At: 9}
	if err := e.Prepare(ctx, r); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	j := e.jobs[jobKey(r.Play, r.Plan)]
	e.mu.Unlock()
	if j == nil {
		t.Fatal("no job prepared")
	}
	j.mu.Lock()
	first := j.run
	j.mu.Unlock()
	if first == nil || first.start != 4 {
		t.Fatalf("prepared run %+v", first)
	}
	// No request yet, and the segment appears all the same.
	deadline := time.Now().Add(30 * time.Second)
	for !exists(filepath.Join(j.dir, "4.m4s")) {
		if time.Now().After(deadline) {
			t.Fatal("the prepared run made no segment")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := e.Prepare(ctx, r); err != nil {
		t.Fatal(err)
	}
	init, err := e.Init(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	seg, err := e.Segment(ctx, r, 4)
	if err != nil {
		t.Fatal(err)
	}
	if pts, _ := segmentInfo(t, init, seg); pts < 7.99 || pts > 8.2 {
		t.Fatalf("segment 4 starts at %v, want 8", pts)
	}
	j.mu.Lock()
	same := j.run == first
	j.mu.Unlock()
	if !same {
		t.Fatal("the player's requests started another run")
	}

	// The only transcode slot is this play's.
	other := r
	other.Play = "second"
	if err := e.Prepare(ctx, other); !errors.Is(err, ErrBusy) {
		t.Fatalf("over the limit: %v", err)
	}
	if st := e.Status(); st.Jobs != 1 || st.Transcodes != 1 {
		t.Fatalf("after a refused prepare: %+v", st)
	}
}
