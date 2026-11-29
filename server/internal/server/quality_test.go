package server_test

// The player's Quality menu on a library film: the presets offered for
// the file, a switch mid-film to 720p (the same play, a transcode whose
// segments are 1280x720), presets refused when not on the list, a preset
// the file already fits in, and what happens when every transcode slot is
// taken.

import (
	"os"
	execpkg "os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"movienight/server/internal/media/mediatest"
	"movienight/server/internal/testenv"
)

type qualityWatch struct {
	libWatch
	Qualities []struct {
		ID      string `json:"id"`
		Height  int    `json:"height"`
		Bitrate int    `json:"bitrate"`
	} `json:"qualities"`
	Quality     string `json:"quality"`
	QualityBusy bool   `json:"quality_busy"`
}

func (w qualityWatch) ids() []string {
	var out []string
	for _, q := range w.Qualities {
		out = append(out, q.ID)
	}
	return out
}

func watchQ(t *testing.T, c *testenv.Client, path, extra string) qualityWatch {
	t.Helper()
	return decode[qualityWatch](t, want(t, c.Do(t, "POST", path, "{"+chromeCaps+extra+"}"), 200))
}

// segmentSize is the picture size of an HLS stream's segment n, read by
// ffprobe from the init segment and the segment joined.
func segmentSize(t *testing.T, c *testenv.Client, url string, n string) string {
	t.Helper()
	base := strings.TrimSuffix(url, "main.m3u8")
	_, init := get(t, c, base+"hls/init.mp4")
	_, seg := get(t, c, base+"hls/"+n+".m4s")
	joined := filepath.Join(t.TempDir(), "seg.mp4")
	if err := os.WriteFile(joined, append(init, seg...), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := execpkg.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height",
		"-of", "csv=s=x:p=0", joined).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func TestLibraryQuality(t *testing.T) {
	f := startLibrariesWith(t, libSetup{big: true})
	alice := f.s.Client("alice", true)

	// 1080p at a low bitrate: 1080p would only copy it, so 720p and 480p
	// are offered; at Original it is a remux at its own size.
	w := watchQ(t, alice, "/api/v1/title/movie/606/watch", "")
	if w.Mode != "hls" || w.Quality != "" || !slices.Equal(w.ids(), []string{"720p", "480p"}) || w.Qualities[0].Height != 720 ||
		w.Qualities[0].Bitrate != 4_128_000 {
		t.Fatalf("original %+v", w)
	}
	if got := segmentSize(t, alice, w.URL, "0"); got != "1920x1080" {
		t.Fatalf("original segment %s", got)
	}

	// 720p mid-film: the same play on a fresh ticket, and the new stream's
	// segments are 1280x720.
	w2 := watchQ(t, alice, "/api/v1/title/movie/606/watch", `,"quality":"720p","replace":"`+w.Ticket+`"`)
	if w2.PlayID != w.PlayID || w2.Ticket == w.Ticket || w2.Quality != "720p" || w2.Mode != "hls" {
		t.Fatalf("720p %+v", w2)
	}
	if got := segmentSize(t, alice, w2.URL, "2"); got != "1280x720" {
		t.Fatalf("720p segment %s", got)
	}
	// Back to Original: full size again.
	w3 := watchQ(t, alice, "/api/v1/title/movie/606/watch", `,"replace":"`+w2.Ticket+`"`)
	if w3.Quality != "" || w3.PlayID != w.PlayID {
		t.Fatalf("back to original %+v", w3)
	}
	if got := segmentSize(t, alice, w3.URL, "1"); got != "1920x1080" {
		t.Fatalf("original again %s", got)
	}

	// Only the list's presets.
	for _, bad := range []string{`"721p"`, `"4000k"`, `""`, `720`} {
		if r := alice.Do(t, "POST", "/api/v1/title/movie/606/watch", "{"+chromeCaps+`,"quality":`+bad+"}"); r.StatusCode != 422 {
			t.Errorf("quality %s: %d %s", bad, r.StatusCode, r.Body)
		}
	}

	// A small MP4 offers nothing, and a preset remembered on the device
	// plays it as it is.
	small := watchQ(t, alice, "/api/v1/title/movie/603/watch", `,"quality":"480p"`)
	if small.Mode != "direct" || small.Quality != "" || len(small.Qualities) != 0 || small.QualityBusy {
		t.Fatalf("small film %+v", small)
	}
}

// With every transcode slot taken: a new play with a lower quality
// remembered starts at the file's own quality and says so; switching to a
// lower quality mid-film is refused in words and the play goes on as it
// was; a play that is itself a transcode may still change its tracks
// (stopping it frees its own slot).
func TestLibraryQualityWhenTheTranscodesAreTaken(t *testing.T) {
	// The wrapper keeps every ffmpeg run alive after its work, as a long
	// film's transcode would be, so the one slot stays taken.
	wrapper := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nffmpeg \"$@\" || exit $?\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := startLibrariesWith(t, libSetup{big: true, media: testenv.MediaOptions{FFmpeg: wrapper, MaxTranscodes: 1}})
	alice, bob := f.s.Client("alice", true), f.s.Client("bob", true)

	// Alice's HEVC film takes the only slot.
	busy := watchQ(t, alice, "/api/v1/title/movie/605/watch", "")
	get(t, alice, strings.TrimSuffix(busy.URL, "main.m3u8")+"hls/0.m4s")

	w := watchQ(t, bob, "/api/v1/title/movie/606/watch", `,"quality":"480p"`)
	if !w.QualityBusy || w.Quality != "" || w.Mode != "hls" {
		t.Fatalf("a new play at 480p with no slot %+v", w)
	}
	r := bob.Do(t, "POST", "/api/v1/title/movie/606/watch", "{"+chromeCaps+`,"quality":"720p","replace":"`+w.Ticket+`"}`)
	if r.StatusCode != 503 || !strings.Contains(r.Body, "A lower quality has to be converted") {
		t.Fatalf("a switch with no slot: %d %s", r.StatusCode, r.Body)
	}
	// Bob's stream was left as it was: its segments still come.
	get(t, bob, strings.TrimSuffix(w.URL, "main.m3u8")+"hls/1.m4s")

	// Alice's own transcode changes its audio track in its own slot.
	w2 := watchQ(t, alice, "/api/v1/title/movie/605/watch", `,"audio":`+strconv.Itoa(mediatest.HEVCAudioDE)+`,"replace":"`+busy.Ticket+`"`)
	if w2.PlayID != busy.PlayID {
		t.Fatalf("audio switch %+v", w2)
	}
	get(t, alice, strings.TrimSuffix(w2.URL, "main.m3u8")+"hls/0.m4s")
}
