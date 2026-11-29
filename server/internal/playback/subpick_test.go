package playback

import (
	"testing"

	"movienight/server/internal/media/probe"
)

func TestPickSubtitle(t *testing.T) {
	eng := SubPrefs{Language: "eng", Mode: "foreign"}
	full := SubCandidate{Key: "3", Language: "eng"}
	sdh := SubCandidate{Key: "4", Language: "en", HI: true}
	forced := SubCandidate{Key: "5", Language: "eng", Forced: true}
	pic := SubCandidate{Key: "6", Language: "eng", Picture: true}
	picForced := SubCandidate{Key: "7", Language: "eng", Forced: true, Picture: true}
	fre := SubCandidate{Key: "8", Language: "fre"}
	online := SubCandidate{Key: "o1", Language: "en", Online: true}
	for _, c := range []struct {
		name  string
		cands []SubCandidate
		prefs SubPrefs
		audio string
		mem   *SubMemory
		want  string
	}{
		{"own language audio: none", []SubCandidate{full, sdh}, eng, "eng", nil, ""},
		{"own language audio: the forced track", []SubCandidate{full, forced}, eng, "eng", nil, "5"},
		{"audio named in another form is still the same language", []SubCandidate{full, forced}, eng, "en", nil, "5"},
		{"untagged audio is not foreign", []SubCandidate{full}, eng, "", nil, ""},
		{"foreign audio: the full track over SDH and forced", []SubCandidate{forced, sdh, full}, eng, "jpn", nil, "3"},
		{"foreign audio: SDH when it is the only full one", []SubCandidate{forced, sdh}, eng, "jpn", nil, "4"},
		{"foreign audio, only forced: forced", []SubCandidate{forced, fre}, eng, "jpn", nil, "5"},
		{"text before a picture", []SubCandidate{pic, sdh}, eng, "jpn", nil, "4"},
		{"a picture only when nothing else fits", []SubCandidate{pic, fre}, eng, "jpn", nil, "6"},
		{"a forced picture for own-language audio", []SubCandidate{full, picForced}, eng, "eng", nil, "7"},
		{"the file's own before one found online", []SubCandidate{online, full}, eng, "jpn", nil, "3"},
		{"one found online when the file has none", []SubCandidate{online, fre}, eng, "jpn", nil, "o1"},
		{"always: the full track with own-language audio", []SubCandidate{forced, full}, SubPrefs{"eng", "always"}, "eng", nil, "3"},
		{"off: not even forced", []SubCandidate{forced, full}, SubPrefs{"eng", "off"}, "jpn", nil, ""},
		{"no language: none", []SubCandidate{forced, full}, SubPrefs{"", "always"}, "jpn", nil, ""},
		{"another language's tracks never", []SubCandidate{fre}, SubPrefs{"eng", "always"}, "jpn", nil, ""},
		{"a pick on this file wins", []SubCandidate{full, fre}, eng, "jpn", &SubMemory{File: "f", Track: "8"}, "8"},
		{"Off picked stays off", []SubCandidate{full, forced}, eng, "jpn", &SubMemory{File: "x", Track: ""}, ""},
		{"a pick on another file: the track most like it", []SubCandidate{full, sdh, forced},
			eng, "eng", &SubMemory{File: "x", Track: "9", Language: "eng", HI: true}, "4"},
		{"a pick of an online track, on another file: the file's like one", []SubCandidate{full, fre},
			SubPrefs{"eng", "off"}, "eng", &SubMemory{File: "x", Track: "o4", Language: "fre"}, "8"},
		{"a pick whose track is gone on this file: the one like it", []SubCandidate{full, fre},
			eng, "eng", &SubMemory{File: "f", Track: "o4", Language: "en"}, "3"},
		{"nothing like the pick: the settings decide", []SubCandidate{full, forced},
			eng, "eng", &SubMemory{File: "x", Track: "2", Language: "ger"}, "5"},
	} {
		if got := PickSubtitle(c.cands, c.prefs, c.audio, c.mem, "f"); got != c.want {
			t.Errorf("%s: picked %q, want %q", c.name, got, c.want)
		}
	}
}

func TestSubLabel(t *testing.T) {
	for _, c := range []struct {
		lang, title string
		forced, hi  bool
		want        string
	}{
		{"eng", "", false, false, "English"},
		{"ger", "Deutsch", false, false, "German · Deutsch"},
		{"eng", "English [Forced]", true, false, "English · Forced"},
		{"eng", "SDH", false, true, "English · SDH"},
		{"en", "English - SUBRIP - External", false, false, "English"},
		{"fre", "Commentary", false, false, "French · Commentary"},
		{"", "Und - PGSSUB", false, false, "Track 2"},
		{"", "Signs", true, false, "Signs · Forced"},
	} {
		if got := subLabel(c.lang, c.title, c.forced, c.hi, 2); got != c.want {
			t.Errorf("subLabel(%q, %q) = %q, want %q", c.lang, c.title, got, c.want)
		}
	}
	if f, h := subFlags("English [Forced]"); !f || h {
		t.Error("the title's Forced is not read")
	}
	if _, h := subFlags("English (Hearing Impaired)"); !h {
		t.Error("hearing impaired is not read")
	}
	got := distinctLabels([]string{"English", "French", "English"})
	if got[0] != "English" || got[2] != "English 2" {
		t.Errorf("distinct labels %v", got)
	}
}

// Two commentary tracks in one language read the same; the menu numbers
// the second, as it does subtitles.
func TestAudioTracksThatReadTheSameAreNumbered(t *testing.T) {
	p := &probe.Probe{Streams: []probe.Stream{
		{Index: 1, Type: "audio", Codec: "aac", Language: "eng", Channels: 2},
		{Index: 2, Type: "audio", Codec: "aac", Language: "eng", Title: "Commentary", Channels: 2},
		{Index: 3, Type: "audio", Codec: "aac", Language: "eng", Title: "Commentary", Channels: 2},
	}}
	audio, _ := libraryTracks(p, "/lib", "tk")
	if len(audio) != 3 || audio[0].Label != "English" || audio[1].Label != "English · Commentary" || audio[2].Label != "English · Commentary 2" {
		t.Fatalf("%+v", audio)
	}
}
