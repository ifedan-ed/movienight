package plan

import (
	"testing"

	"movienight/server/internal/media/probe"
	"movienight/server/internal/media/quality"
)

func file(container string, streams ...probe.Stream) *probe.Probe {
	return &probe.Probe{Container: container, Duration: 60, Streams: streams}
}

func video(i int, codec string) probe.Stream {
	return probe.Stream{Index: i, Type: "video", Codec: codec, PixFmt: "yuv420p", BitDepth: 8}
}

func audio(i int, codec string, ch int) probe.Stream {
	return probe.Stream{Index: i, Type: "audio", Codec: codec, Channels: ch}
}

// chrome is what desktop Chrome on Linux reports: no HEVC, no AC-3.
var chrome = Caps{DirectContainers: []string{"mp4", "webm"}, DirectVideo: []string{"h264", "vp9", "vp8", "av1"},
	DirectAudio: []string{"aac", "mp3", "opus", "flac"}, HLSVideo: []string{"h264", "vp9", "av1"},
	HLSAudio: []string{"aac", "mp3", "opus", "flac"}, AudioChannels: 2}

// safari plays HEVC and AC-3.
var safari = Caps{DirectContainers: []string{"mp4"}, DirectVideo: []string{"h264", "hevc"},
	DirectAudio: []string{"aac", "mp3", "ac3", "eac3", "alac", "flac"}, HLSVideo: []string{"h264", "hevc"},
	HLSAudio: []string{"aac", "mp3", "ac3", "eac3", "flac"}, AudioChannels: 2}

// app is the phone app's mpv (mobile/src/lib/player/logic.ts CAPS): every
// container and codec in the vocabulary, MKV, DTS and TrueHD included.
var app = Caps{DirectContainers: []string{"mp4", "webm", "mkv"}, DirectVideo: []string{"h264", "hevc", "av1", "vp9", "vp8"},
	DirectAudio: []string{"aac", "mp3", "opus", "flac", "ac3", "eac3", "vorbis", "alac", "dts", "truehd"},
	HLSVideo:    []string{"h264", "hevc", "av1", "vp9", "vp8"}, HLSAudio: []string{"aac", "mp3", "opus", "flac", "ac3", "eac3", "vorbis", "alac"}}

// tv is the Android TV app on a TV with no receiver (tv-android
// player/Caps.kt, as the emulator reports it): MKV as a file, but no AC-3,
// E-AC-3, DTS or TrueHD, which it neither decodes nor passes through.
var tv = Caps{DirectContainers: []string{"mp4", "webm", "mkv"}, DirectVideo: []string{"h264", "hevc", "av1", "vp9", "vp8"},
	DirectAudio: []string{"aac", "mp3", "opus", "flac", "vorbis"}, HLSVideo: []string{"h264", "hevc", "av1", "vp9", "vp8"},
	HLSAudio: []string{"aac", "mp3", "opus", "flac", "vorbis"}, AudioChannels: 2}

func ip(n int) *int { return &n }

func TestDecide(t *testing.T) {
	pgs := probe.Stream{Index: 3, Type: "subtitle", Codec: "hdmv_pgs_subtitle"}
	srt := probe.Stream{Index: 4, Type: "subtitle", Codec: "subrip"}
	hdr := video(0, "hevc")
	hdr.Transfer, hdr.PixFmt, hdr.BitDepth = "smpte2084", "yuv420p10le", 10
	hi10 := video(0, "h264")
	hi10.PixFmt, hi10.BitDepth = "yuv420p10le", 10
	second := audio(2, "aac", 2)
	second.Default = true

	cases := []struct {
		name        string
		p           *probe.Probe
		c           Caps
		audio, burn *int
		want        Plan
	}{
		{"h264 aac mp4 plays as it is", file("mp4", video(0, "h264"), audio(1, "aac", 2)), chrome, nil, nil,
			Plan{Mode: Direct, Audio: 1, Burn: -1}},
		{"a webm plays as it is", file("webm", video(0, "vp9"), audio(1, "opus", 2)), chrome, nil, nil,
			Plan{Mode: Direct, Audio: 1, Burn: -1}},
		{"no audio at all", file("mp4", video(0, "h264")), chrome, nil, nil, Plan{Mode: Direct, Audio: -1, Burn: -1}},
		{"h264 in mkv is remuxed with the audio copied", file("mkv", video(0, "h264"), audio(1, "aac", 2)), chrome, nil, nil,
			Plan{Mode: Remux, Audio: 1, AudioCopy: true, Burn: -1}},
		{"ac3 in mp4 for chrome: picture copied, sound made AAC", file("mp4", video(0, "h264"), audio(1, "ac3", 6)), chrome, nil, nil,
			Plan{Mode: Remux, Audio: 1, Channels: 2, Burn: -1}},
		{"ac3 for safari is kept", file("mkv", video(0, "hevc"), audio(1, "ac3", 6)), safari, nil, nil,
			Plan{Mode: Remux, Audio: 1, AudioCopy: true, Burn: -1}},
		{"hevc for chrome is transcoded", file("mkv", video(0, "hevc"), audio(1, "aac", 2)), chrome, nil, nil,
			Plan{Mode: Transcode, Audio: 1, AudioCopy: true, Burn: -1}},
		{"hevc mp4 plays as it is in safari", file("mp4", video(0, "hevc"), audio(1, "aac", 2)), safari, nil, nil,
			Plan{Mode: Direct, Audio: 1, Burn: -1}},
		{"another audio track is never direct", file("mp4", video(0, "h264"), audio(1, "aac", 2), audio(2, "aac", 2)), chrome, ip(2), nil,
			Plan{Mode: Remux, Audio: 2, AudioCopy: true, Burn: -1}},
		{"the default flag picks the track", file("mp4", video(0, "h264"), audio(1, "aac", 2), second), chrome, nil, nil,
			Plan{Mode: Direct, Audio: 2, Burn: -1}},
		{"a burnt-in picture subtitle is a transcode", file("mkv", video(0, "h264"), audio(1, "aac", 2), pgs), chrome, nil, ip(3),
			Plan{Mode: Transcode, Audio: 1, AudioCopy: true, Burn: 3}},
		{"HDR is tone-mapped when transcoded", file("mkv", hdr, audio(1, "eac3", 6)), chrome, nil, nil,
			Plan{Mode: Transcode, Audio: 1, Channels: 2, Burn: -1, ToneMap: true}},
		{"surround stays surround on a surround output", file("mkv", video(0, "hevc"), audio(1, "dts", 6)),
			func() Caps { c := chrome; c.AudioChannels = 8; return c }(), nil, nil,
			Plan{Mode: Transcode, Audio: 1, Channels: 6, Burn: -1}},
		{"10-bit h264 is transcoded", file("mkv", hi10, audio(1, "aac", 2)), chrome, nil, nil,
			Plan{Mode: Transcode, Audio: 1, AudioCopy: true, Burn: -1}},
		{"an old codec is transcoded", file("avi", video(0, "mpeg4"), audio(1, "mp3", 2)), chrome, nil, nil,
			Plan{Mode: Transcode, Audio: 1, AudioCopy: true, Burn: -1}},
		// The phone app plays an MKV as it is (mpv seeks in it by the file's
		// own index, exactly), DTS and TrueHD too; a browser never lists mkv.
		{"the app plays hevc dts mkv as it is", file("mkv", video(0, "hevc"), audio(1, "dts", 6)), app, nil, nil,
			Plan{Mode: Direct, Audio: 1, Burn: -1}},
		{"the app plays h264 truehd mkv as it is", file("mkv", video(0, "h264"), audio(1, "truehd", 8)), app, nil, nil,
			Plan{Mode: Direct, Audio: 1, Burn: -1}},
		{"dts in mp4 is still not direct", file("mp4", video(0, "h264"), audio(1, "dts", 6)), app, nil, nil,
			Plan{Mode: Remux, Audio: 1, Channels: 2, Burn: -1}},
		// The TV plays an MKV as the file when it takes everything in it;
		// a sound it can't take, or a picture subtitle to burn in, still
		// goes through the media service.
		{"the tv plays h264 flac mkv as it is, text subtitles and all",
			file("mkv", video(0, "h264"), audio(1, "flac", 2), audio(2, "eac3", 6), srt), tv, nil, nil,
			Plan{Mode: Direct, Audio: 1, Burn: -1}},
		{"dts the tv can't take is converted, the picture copied", file("mkv", video(0, "h264"), audio(1, "dts", 6)), tv, nil, nil,
			Plan{Mode: Remux, Audio: 1, Channels: 2, Burn: -1}},
		{"truehd the tv can't take is converted", file("mkv", video(0, "hevc"), audio(1, "truehd", 8)), tv, nil, nil,
			Plan{Mode: Remux, Audio: 1, Channels: 2, Burn: -1}},
		{"another track the tv can't play comes in hls", file("mkv", video(0, "h264"), audio(1, "aac", 2), audio(2, "eac3", 6)), tv, ip(2), nil,
			Plan{Mode: Remux, Audio: 2, Channels: 2, Burn: -1}},
		{"a picture subtitle for the tv is burnt in", file("mkv", video(0, "h264"), audio(1, "aac", 2), pgs), tv, nil, ip(3),
			Plan{Mode: Transcode, Audio: 1, AudioCopy: true, Burn: 3}},
		{"a picture subtitle not asked for leaves the mkv as it is", file("mkv", video(0, "h264"), audio(1, "aac", 2), pgs), tv, nil, nil,
			Plan{Mode: Direct, Audio: 1, Burn: -1}},
		{"10-bit h264 in mkv is never sent to the tv as it is", file("mkv", hi10, audio(1, "aac", 2)), tv, nil, nil,
			Plan{Mode: Transcode, Audio: 1, AudioCopy: true, Burn: -1}},
		{"a tv that sent no file containers gets hls", file("mkv", video(0, "h264"), audio(1, "aac", 2)),
			func() Caps { c := tv; c.DirectContainers = []string{}; return c }(), nil, nil,
			Plan{Mode: Remux, Audio: 1, AudioCopy: true, Burn: -1}},
		{"a text subtitle never forces a transcode", file("mp4", video(0, "h264"), audio(1, "aac", 2), srt), chrome, nil, nil,
			Plan{Mode: Direct, Audio: 1, Burn: -1}},
	}
	for _, c := range cases {
		got, err := Decide(c.p, c.c, c.audio, c.burn, quality.Original)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestDecideRefuses(t *testing.T) {
	p := file("mkv", video(0, "h264"), audio(1, "aac", 2), probe.Stream{Index: 2, Type: "subtitle", Codec: "subrip"})
	if _, err := Decide(p, chrome, ip(5), nil, quality.Original); err != ErrNoAudio {
		t.Errorf("missing audio track: %v", err)
	}
	if _, err := Decide(p, chrome, nil, ip(2), quality.Original); err != ErrNoSubtitle {
		t.Errorf("burning a text subtitle: %v", err)
	}
}

func TestStringParse(t *testing.T) {
	for _, p := range []Plan{
		{Mode: Direct, Audio: 1, Burn: -1},
		{Mode: Remux, Audio: 2, AudioCopy: true, Burn: -1},
		{Mode: Transcode, Audio: 1, Channels: 6, Burn: 4, ToneMap: true},
		{Mode: Transcode, Audio: -1, Burn: -1},
		{Mode: Transcode, Audio: 1, Channels: 2, Burn: -1, Quality: "720p"},
	} {
		got, err := Parse(p.String())
		if err != nil || got != p {
			t.Errorf("%+v: round trip gave %+v, %v", p, got, err)
		}
	}
	// A quality only from the fixed list, and only on a transcode: a
	// ticket never carries a size or a bitrate of its own.
	for _, bad := range []string{"", "m=x", "m=remux&b=3", "m=remux&a=x", "m=remux&zz=1", "m=transcode&ch=40", "%zz",
		"m=transcode&q=721p", "m=transcode&q=1500k", "m=remux&q=720p", "m=direct&q=480p"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// big is a 1080p H.264/AAC MP4 at 12 Mbps: Chrome plays it as it is.
func big() *probe.Probe {
	v := video(0, "h264")
	v.Width, v.Height = 1920, 1080
	p := file("mp4", v, audio(1, "aac", 2))
	p.BitRate = 12_000_000
	return p
}

func preset(t *testing.T, id string) quality.Preset {
	t.Helper()
	q, ok := quality.Lookup(id)
	if !ok {
		t.Fatalf("no preset %q", id)
	}
	return q
}

// A Quality preset that shrinks the file makes a transcode at that
// preset, whatever the browser could have played as it is, with the sound
// encoded too (stereo unless the preset keeps surround).
func TestDecideWithAQuality(t *testing.T) {
	surround := chrome
	surround.AudioChannels = 6
	ac3 := file("mkv", func() probe.Stream { v := video(0, "h264"); v.Width, v.Height = 1920, 1080; return v }(), audio(1, "ac3", 6))
	ac3.BitRate = 20_000_000 // a Blu-ray remux: 1080p alone would not shrink it
	hdr := video(0, "hevc")
	hdr.Width, hdr.Height, hdr.Transfer = 3840, 2160, "smpte2084"
	cases := []struct {
		name string
		p    *probe.Probe
		c    Caps
		q    string
		want Plan
	}{
		{"a file that plays as it is is shrunk to 720p", big(), chrome, "720p",
			Plan{Mode: Transcode, Audio: 1, Channels: 2, Burn: -1, Quality: "720p"}},
		{"1080p at 12 Mbps is shrunk to 8 Mbps at the same size", big(), chrome, "1080p",
			Plan{Mode: Transcode, Audio: 1, Channels: 2, Burn: -1, Quality: "1080p"}},
		{"720p mixes 5.1 down to stereo", ac3, surround, "720p",
			Plan{Mode: Transcode, Audio: 1, Channels: 2, Burn: -1, Quality: "720p"}},
		{"1080p keeps 5.1 on a surround output", ac3, surround, "1080p",
			Plan{Mode: Transcode, Audio: 1, Channels: 6, Burn: -1, Quality: "1080p"}},
		{"HDR shrunk is still tone-mapped", file("mkv", hdr, audio(1, "eac3", 6)), chrome, "480p",
			Plan{Mode: Transcode, Audio: 1, Channels: 2, Burn: -1, ToneMap: true, Quality: "480p"}},
		// The remembered preset of a smaller file: it plays as at Original.
		{"1080p of a 1080p file of unknown bitrate changes nothing", file("mkv", ac3.Streams...), chrome, "1080p",
			Plan{Mode: Remux, Audio: 1, Channels: 2, Burn: -1}},
		{"a file under the preset plays as it is", file("mp4", video(0, "h264"), audio(1, "aac", 2)), chrome, "480p",
			Plan{Mode: Direct, Audio: 1, Burn: -1}},
	}
	for _, c := range cases {
		got, err := Decide(c.p, c.c, nil, nil, preset(t, c.q))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
		if _, err := Parse(got.String()); err != nil {
			t.Errorf("%s: the plan doesn't travel: %v", c.name, err)
		}
	}
}
