package engine

import (
	"context"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"movienight/server/internal/media/mediatest"
	"movienight/server/internal/media/plan"
	"movienight/server/internal/media/probe"
)

// longGOPKeyframes are the keyframes of longGOP's film, in seconds: gaps
// from half a second to 10.4 s, as in a Blu-ray remux (The Martian has
// 10.4 s gaps), so six-second segments can't be cut evenly.
var longGOPKeyframes = []float64{0, 7.3, 9.8, 20.2, 20.7, 21.9, 23.1, 30.4, 30.9, 34.9, 35.4, 36.8, 47.0, 57.4, 58.6,
	62.6, 63.8, 74.2, 74.7, 75.9, 79.9, 80.4}

// longGOP writes a 90 s H.264 Matroska film with keyframes only at
// longGOPKeyframes, and AC-3 sound (converted to AAC for HLS, as DTS is in
// a real film). 24000/1001 fps, as a film's.
func longGOP(t *testing.T) string {
	t.Helper()
	mediatest.FFmpeg(t)
	file := filepath.Join(t.TempDir(), "longgop.mkv")
	var at []string
	for _, k := range longGOPKeyframes {
		at = append(at, strconv.FormatFloat(k, 'f', -1, 64))
	}
	out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=24000/1001:duration=90",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=90",
		"-c:v", "libx264", "-preset", "ultrafast", "-x264-params", "keyint=600:min-keyint=1:scenecut=0",
		"-force_key_frames", strings.Join(at, ","), "-c:a", "ac3", "-ac", "2", file).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return file
}

// ffprobeKeyframes is every keyframe of the picture, read by ffprobe
// packet by packet (the slow way, for checking).
func ffprobeKeyframes(t *testing.T, file string) []float64 {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "packet=pts_time,flags",
		"-of", "csv=p=0", file).Output()
	if err != nil {
		t.Fatal(err)
	}
	var kf []float64
	for _, l := range strings.Split(string(out), "\n") {
		ts, flags, ok := strings.Cut(l, ",")
		if ok && strings.HasPrefix(flags, "K") {
			v, _ := strconv.ParseFloat(ts, 64)
			kf = append(kf, v)
		}
	}
	return uniqueSorted(kf)
}

// videoSpan is where a segment's picture begins and ends (the first
// frame's time; the last frame's time plus its length) and how many frames
// it holds, read by ffprobe from the segment joined to its init.
func videoSpan(t *testing.T, initPath, segPath string) (start, end float64, frames int) {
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
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries",
		"packet=pts_time,duration_time", "-of", "csv=p=0", joined).Output()
	if err != nil {
		t.Fatal(err)
	}
	start, end = math.Inf(1), math.Inf(-1)
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		p, d, _ := strings.Cut(l, ",")
		pts, err1 := strconv.ParseFloat(p, 64)
		dur, err2 := strconv.ParseFloat(d, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		start, end = math.Min(start, pts), math.Max(end, pts+dur)
		frames++
	}
	return start, end, frames
}

func TestRemuxStartsFollowTheKeyframes(t *testing.T) {
	starts := remuxStarts(longGOPKeyframes, 0, 90)
	// The keyframe nearest each two-second mark (plan.SegmentSeconds): 7.3
	// for 4 to 8, 9.8 for 10 to 14, 20.2 for 16 to 20, 21.9 for 22, 23.1
	// for 24 and 26, 30.4 for 28 and 30 (30.9 for 32 is too close to it),
	// 34.9 for 34 (35.4 for 36 too close), 36.8 for 38 and 40, 47.0 for 42
	// to 52, 57.4 for 54 to 58 (a tie at 58 keeps the earlier), 58.6 for
	// 60, 62.6 for 62, 63.8 for 64 to 68, 74.2 for 70 to 74, 75.9 for 76,
	// 79.9 for 78 and 80; 80.4 for 82 on is too close to 79.9. 0 for 2 is
	// the first start already.
	want := []float64{0, 7.3, 9.8, 20.2, 21.9, 23.1, 30.4, 34.9, 36.8, 47.0, 57.4, 58.6, 62.6, 63.8, 74.2, 75.9, 79.9}
	if len(starts) != len(want) {
		t.Fatalf("starts %v, want %v", starts, want)
	}
	for i := range want {
		if math.Abs(starts[i]-want[i]) > 1e-9 {
			t.Fatalf("starts %v, want %v", starts, want)
		}
	}
	// A start time is taken off: the segments' clock starts at zero.
	shifted := remuxStarts([]float64{1.5, 7.5, 13.5}, 1.5, 20)
	if len(shifted) != 3 || shifted[1] != 6 || shifted[2] != 12 {
		t.Fatalf("shifted %v", shifted)
	}
	// Never two starts within minSegment, nor one just before the end.
	close := remuxStarts([]float64{0, 5.9, 6.2, 11.9, 12.4, 19.6}, 0, 20)
	if len(close) != 3 || close[1] != 5.9 || close[2] != 11.9 {
		t.Fatalf("close %v", close)
	}
	if segmentOf(want, 7.299, 0.005) != 1 || segmentOf(want, 7.29, 0.005) != 0 || segmentOf(want, 100, 0) != len(want)-1 {
		t.Fatal("segmentOf")
	}
}

func TestPlaylistOfListsTheTrueLengths(t *testing.T) {
	starts := []float64{0, 7.3, 9.8, 20.2}
	list := string(PlaylistOf(starts, 26.65))
	for _, w := range []string{"#EXT-X-TARGETDURATION:11\n", "#EXTINF:7.300,\nhls/0.m4s", "#EXTINF:2.500,\nhls/1.m4s",
		"#EXTINF:10.400,\nhls/2.m4s", "#EXTINF:6.450,\nhls/3.m4s\n#EXT-X-ENDLIST\n"} {
		if !strings.Contains(list, w) {
			t.Fatalf("%q missing from\n%s", w, list)
		}
	}
	// The lengths add up to every start, to the millisecond.
	var sum float64
	re := regexp.MustCompile(`#EXTINF:([0-9.]+),`)
	for i, m := range re.FindAllStringSubmatch(list, -1) {
		if i < len(starts) && math.Abs(sum-starts[i]) > 0.0005 {
			t.Fatalf("segment %d starts at %v by the lengths, %v by the keyframes", i, sum, starts[i])
		}
		v, _ := strconv.ParseFloat(m[1], 64)
		sum += v
	}
}

// The Cues of a Matroska file name every keyframe of the picture, as
// ffprobe finds them reading the whole file; ffprobe's own way (seeking to
// every mark) finds keyframes only, one near each mark.
func TestKeyframesFromTheIndex(t *testing.T) {
	file := longGOP(t)
	all := ffprobeKeyframes(t, file)
	cues, err := matroskaKeyframes(file, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(cues) != len(all) || len(all) != len(longGOPKeyframes) {
		t.Fatalf("cues %v, ffprobe %v", cues, all)
	}
	for i := range all {
		if math.Abs(cues[i]-all[i]) > 0.0005 {
			t.Fatalf("cues %v, ffprobe %v", cues, all)
		}
	}
	pr, err := probe.Runner{}.Run(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}
	seeks, err := newKeyframeCache(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil))).probeKeyframes(context.Background(), file, 0, pr.StartTime, pr.Duration)
	if err != nil {
		t.Fatal(err)
	}
	if len(seeks) < 8 {
		t.Fatalf("ffprobe's seeks found %v", seeks)
	}
	for _, k := range seeks {
		found := false
		for _, a := range all {
			found = found || math.Abs(a-k) < 0.0005
		}
		if !found {
			t.Fatalf("%v is no keyframe (%v)", k, all)
		}
	}
	// An MP4 has no Cues: ffprobe's seeks, through the engine's cache,
	// which keeps the list on disk for the next start of the service.
	mp4 := filepath.Join(t.TempDir(), "film.mp4")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-i", file, "-c:v", "copy", "-c:a", "aac", mp4).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	mp, err := probe.Runner{}.Run(context.Background(), mp4)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	kf, err := newKeyframeCache(dir, slog.New(slog.NewTextHandler(io.Discard, nil))).get(context.Background(), mp4, mp)
	if err != nil || len(kf) < 8 {
		t.Fatalf("mp4 keyframes %v %v", kf, err)
	}
	saved, _ := filepath.Glob(filepath.Join(dir, keyframesDir, "*.json"))
	if len(saved) != 1 {
		t.Fatalf("kept on disk: %v", saved)
	}
	again, err := newKeyframeCache(dir, slog.New(slog.NewTextHandler(io.Discard, nil))).get(context.Background(), mp4, mp)
	if err != nil || len(again) != len(kf) {
		t.Fatalf("from disk %v %v", again, err)
	}
}

// The defect this fixes, as it happened: a play read from a run started at
// the beginning, paused past IdleAfter (its job ended), and asked for the
// next segment on resuming, which a new run made. Every segment of both
// runs must begin where the playlist says and where the one before it
// ended, and hold the same frames as the same segment made by the other
// run; before, the resumed run's next segment began up to a keyframe gap
// earlier than the last one read ended, and the players were handed seconds
// of film again with earlier times (the subtitles ran ahead of the
// picture).
func TestASegmentIsTheSameWhicheverRunMadeIt(t *testing.T) {
	e := newEngine(t, 1)
	e.cfg.IdleAfter = 400 * time.Millisecond
	file := longGOP(t)
	ctx := context.Background()
	// The sound converted to AAC, as a DTS film's is for an iPhone.
	r := Request{File: file, Plan: plan.Plan{Mode: plan.Remux, Audio: 1, Channels: 2, Burn: -1}, Play: "paused"}
	list, err := e.Playlist(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	_, starts, _, err := e.layout(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	// The gaps between keyframes (up to 10.4 s) make segments past 10 s.
	if !strings.Contains(string(list), "#EXT-X-TARGETDURATION:11\n") || strings.Count(string(list), ".m4s") != len(starts) {
		t.Fatalf("playlist for %v:\n%s", starts, list)
	}

	type span struct {
		start, end float64
		frames     int
	}
	read := func(n int) span {
		t.Helper()
		init, err := e.Init(ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		seg, err := e.Segment(ctx, r, n)
		if err != nil {
			t.Fatalf("segment %d: %v", n, err)
		}
		s, en, f := videoSpan(t, init, seg)
		return span{s, en, f}
	}
	// The first run, from the beginning: every segment.
	first := make([]span, len(starts))
	for n := range starts {
		first[n] = read(n)
	}
	// Each begins at its start in the playlist (a run from the very start
	// is a few milliseconds later: ffmpeg makes room for the AAC encoder's
	// priming) and ends where the next begins.
	for n, s := range first {
		if d := s.start - starts[n]; d < -0.001 || d > 0.03 {
			t.Errorf("first run: segment %d begins at %.3f, the playlist says %.3f", n, s.start, starts[n])
		}
		if n > 0 && math.Abs(first[n-1].end-s.start) > 0.002 {
			t.Errorf("first run: segment %d ends at %.3f, %d begins at %.3f", n-1, first[n-1].end, n, s.start)
		}
	}

	// Paused past IdleAfter: the job ends with its folder.
	deadline := time.Now().Add(10 * time.Second)
	for e.Status().Jobs > 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if e.Status().Jobs != 0 {
		t.Fatal("the idle play was kept")
	}
	// Resumed: segment 4 on, from a new run started there.
	for n := 4; n < len(starts); n++ {
		got := read(n)
		if got.frames != first[n].frames || math.Abs(got.start-first[n].start) > 0.03 || math.Abs(got.end-first[n].end) > 0.03 {
			t.Errorf("segment %d: first run %+v, resumed run %+v", n, first[n], got)
		}
	}
	// The resumed segment follows the one read before the pause.
	if d := read(4).start - first[3].end; math.Abs(d) > 0.03 {
		t.Errorf("after the pause the film goes %+.3f s from where it was", d)
	}
}
