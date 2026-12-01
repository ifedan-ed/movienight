package engine

import (
	"context"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"movienight/server/internal/media/probe"
)

// The moov reader's keyframes are ffprobe's, packet for packet, in every
// shape of MP4 ffmpeg writes: B-frames (ctts, and an edit list starting the
// track at its first frame's offset), negative composition offsets
// (ctts version 1), a picture that starts late (an empty edit), QuickTime,
// and fragmented files (samples in moof boxes; one with B-frames, an empty
// moov and no mfra at the end).
func TestMP4Keyframes(t *testing.T) {
	src := longGOP(t)
	dir := t.TempDir()
	for _, c := range []struct {
		name string
		args []string
	}{
		{"bframes.mp4", []string{"-i", src, "-c:v", "libx264", "-preset", "veryfast", "-bf", "3", "-x264-params",
			"keyint=600:min-keyint=1:scenecut=0", "-force_key_frames", "7.3,9.8,20.2,30.4,47,57.4,63.8,74.2", "-c:a", "aac"}},
		{"copy.mov", []string{"-i", src, "-c:v", "copy", "-c:a", "aac"}},
		{"late.mp4", []string{"-itsoffset", "1.5", "-i", src, "-i", src, "-map", "0:v", "-map", "1:a", "-c:v", "copy", "-c:a", "aac"}},
		{"negative-cts.mp4", []string{"-i", src, "-c:v", "libx264", "-preset", "veryfast", "-bf", "2", "-x264-params",
			"keyint=600:min-keyint=1:scenecut=0", "-force_key_frames", "7.3,20.2,47", "-c:a", "aac", "-movflags", "+negative_cts_offsets"}},
		{"fragmented.mp4", []string{"-i", src, "-c:v", "copy", "-c:a", "aac", "-movflags", "+frag_keyframe"}},
		{"fragmented-bframes.mp4", []string{"-i", src, "-c:v", "libx264", "-preset", "veryfast", "-bf", "3", "-x264-params",
			"keyint=600:min-keyint=1:scenecut=0", "-force_key_frames", "7.3,20.2,47", "-c:a", "aac",
			"-movflags", "+frag_keyframe+empty_moov+default_base_moof+skip_trailer"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			file := filepath.Join(dir, c.name)
			if out, err := exec.Command("ffmpeg", append(append([]string{"-v", "error"}, c.args...), file)...).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			want := ffprobeKeyframes(t, file)
			got, err := mp4Keyframes(file, 0)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(want) {
				t.Fatalf("moov %v\nffprobe %v", got, want)
			}
			for i := range want {
				if math.Abs(got[i]-want[i]) > 0.0005 {
					t.Fatalf("moov %v\nffprobe %v", got, want)
				}
			}
			// And through the cache, read from the moov, not by ffprobe.
			pr, err := probe.Runner{}.Run(context.Background(), file)
			if err != nil {
				t.Fatal(err)
			}
			kc := newKeyframeCache(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
			if _, src, err := kc.read(context.Background(), file, pr); err != nil || src != "moov" {
				t.Fatalf("read by %q: %v", src, err)
			}
		})
	}
}

// The read-ahead at start keeps the list of every film that isn't
// Matroska, and passes over the kept ones on the next start.
func TestWarmKeyframes(t *testing.T) {
	src := longGOP(t)
	root := t.TempDir()
	for _, name := range []string{"A/film.mp4", "B/film.avi", ".hidden/x.mp4"} {
		file := filepath.Join(root, name)
		_ = os.MkdirAll(filepath.Dir(file), 0o755)
		if out, err := exec.Command("ffmpeg", "-v", "error", "-i", src, "-c:v", "copy", "-bsf:v", "h264_mp4toannexb", "-c:a", "mp3", file).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	mkv := filepath.Join(root, "C", "film.mkv")
	_ = os.MkdirAll(filepath.Dir(mkv), 0o755)
	if err := os.Link(src, mkv); err != nil {
		t.Fatal(err)
	}
	e := newEngine(t, 1)
	e.cfg.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	e.WarmKeyframes(context.Background(), []string{root})
	for name, want := range map[string]bool{"A/film.mp4": true, "B/film.avi": true, ".hidden/x.mp4": false, "C/film.mkv": false} {
		if got := e.keyframes.has(filepath.Join(root, name)); got != want {
			t.Errorf("%s kept: %v", name, got)
		}
	}
}
