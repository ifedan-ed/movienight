package quality

import (
	"slices"
	"testing"
)

// The menu is a short fixed list, largest first, each smaller in size and
// in bitrate than the one above it.
func TestPresetsAreOrderedAndDistinct(t *testing.T) {
	if !slices.Equal(IDs(), []string{"1080p", "720p", "480p"}) {
		t.Fatalf("ids %v", IDs())
	}
	for i := 1; i < len(Presets); i++ {
		a, b := Presets[i-1], Presets[i]
		if b.Height >= a.Height || b.Width >= a.Width || b.VideoBitrate >= a.VideoBitrate || b.AudioBitrate > a.AudioBitrate {
			t.Errorf("%s is not below %s", b.ID, a.ID)
		}
		if b.Width%2 != 0 || b.Height%2 != 0 {
			t.Errorf("%s has an odd side", b.ID)
		}
	}
	if q, _ := Lookup("480p"); q.Surround || q.Bitrate() != 1_596_000 {
		t.Errorf("the data saver is %+v", q)
	}
}

// Only the list's ids are presets; anything else is refused, never read
// as a size or a bitrate.
func TestLookup(t *testing.T) {
	if q, ok := Lookup(""); !ok || q.Capped() {
		t.Fatal("empty is Original")
	}
	if q, ok := Lookup("720p"); !ok || q.Height != 720 || q.VideoBitrate != 4_000_000 {
		t.Fatalf("720p is %+v", q)
	}
	for _, bad := range []string{"720", "720P", "1440p", "4000k", " 720p", "original"} {
		if _, ok := Lookup(bad); ok {
			t.Errorf("%q was taken", bad)
		}
	}
}

// Offered: only the presets that make the file smaller, in size or in
// bitrate.
func TestOffer(t *testing.T) {
	ids := func(src Source) []string {
		var out []string
		for _, p := range Offer(src) {
			out = append(out, p.ID)
		}
		return out
	}
	for _, c := range []struct {
		name string
		src  Source
		want []string
	}{
		{"a 4K remux", Source{3840, 2160, 60_000_000}, []string{"1080p", "720p", "480p"}},
		{"1080p at 20 Mbps", Source{1920, 1080, 20_000_000}, []string{"1080p", "720p", "480p"}},
		{"1080p at 6 Mbps: 1080p would only copy it", Source{1920, 1080, 6_000_000}, []string{"720p", "480p"}},
		{"1080p, bitrate unknown", Source{1920, 1080, 0}, []string{"720p", "480p"}},
		{"a scope film 1920x800", Source{1920, 800, 5_000_000}, []string{"720p", "480p"}},
		{"720p at 3 Mbps", Source{1280, 720, 3_000_000}, []string{"480p"}},
		{"480p at 1 Mbps: nothing to offer", Source{854, 480, 1_000_000}, nil},
		{"a DVD at 6 Mbps: shrunk in bitrate alone by 720p", Source{720, 480, 6_000_000}, []string{"720p", "480p"}},
	} {
		if got := ids(c.src); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if Original.Shrinks(Source{3840, 2160, 60_000_000}) {
		t.Error("Original shrinks nothing")
	}
}

// Fit keeps the picture's shape in the box, with even sides.
func TestFit(t *testing.T) {
	for _, c := range []struct {
		w, h, bw, bh, ww, wh int
	}{
		{3840, 2160, 1920, 1080, 1920, 1080},
		{1920, 1080, 1280, 720, 1280, 720},
		{1920, 800, 1280, 720, 1280, 534}, // 2.40:1: the width is the limit
		{1440, 1080, 1280, 720, 960, 720}, // 4:3: the height is the limit
		{1920, 1080, 854, 480, 854, 480},  // 853.3 rounds to the box's even width
		{3840, 1600, 1920, 1080, 1920, 800},
		{1280, 720, 1920, 1080, 1280, 720}, // already inside: kept
		{0, 2160, 1920, 1080, 0, 2160},     // unknown width: kept for the caller
	} {
		if w, h := Fit(c.w, c.h, c.bw, c.bh); w != c.ww || h != c.wh {
			t.Errorf("%dx%d in %dx%d: %dx%d, want %dx%d", c.w, c.h, c.bw, c.bh, w, h, c.ww, c.wh)
		}
	}
}
