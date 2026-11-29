// Package quality is the player's Quality menu: a short fixed list of
// presets (1080p at 8 Mbps, 720p at 4 Mbps, 480p at 1.5 Mbps) below the
// film's own picture, as Jellyfin's and Kodi's quality choice offers. A
// preset is a ceiling: the server shrinks the film on the fly to fit it
// (a transcode), so a phone on mobile data reads a fraction of a
// high-bitrate file's bytes.
//
// The list is the whole vocabulary. The browser names a preset by its id,
// the API and the media service both look it up here, and no size or
// bitrate is ever taken from a request: whatever reaches ffmpeg or
// Jellyfin is one of these rows. "Original" is no preset at all (the empty
// id): the file as the plan would send it anyway.
package quality

// Preset is one row of the Quality menu.
type Preset struct {
	// ID is what the player sends and the plan carries ("720p"); empty is
	// Original.
	ID string
	// Width and Height bound the picture: it is scaled down, keeping its
	// shape, until it fits in this box (a 2.40:1 film at 720p is 1280x534).
	Width, Height int
	// VideoBitrate caps the picture, in bits per second: ffmpeg's -maxrate
	// over x264's usual quality, so a quiet scene still uses less.
	VideoBitrate int
	// AudioBitrate is the AAC audio's bitrate for stereo, in bits per
	// second. A capped play always encodes its audio: a FLAC or AC-3 track
	// copied as it is could take a third of the budget.
	AudioBitrate int
	// Surround keeps a 5.1 track as AAC 5.1 (at SurroundBitrate) when the
	// browser's output has six channels; otherwise the sound is stereo.
	Surround bool
}

// SurroundBitrate is AAC 5.1's bitrate in a capped play, the same as an
// uncapped transcode's (engine/ffargs.go).
const SurroundBitrate = 384_000

// Presets are every row below Original, largest first. The ids are also
// the enum of the watch request (rw/schema.WatchIn.Quality), which a test
// keeps in step with this list.
var Presets = []Preset{
	{ID: "1080p", Width: 1920, Height: 1080, VideoBitrate: 8_000_000, AudioBitrate: 192_000, Surround: true},
	{ID: "720p", Width: 1280, Height: 720, VideoBitrate: 4_000_000, AudioBitrate: 128_000},
	// The data saver: stereo at 96 kbps, which AAC keeps clear for speech.
	{ID: "480p", Width: 854, Height: 480, VideoBitrate: 1_500_000, AudioBitrate: 96_000},
}

// Original is the file's own quality: no ceiling.
var Original = Preset{}

// Capped reports whether p is a preset rather than Original.
func (p Preset) Capped() bool { return p.ID != "" }

// Bitrate is the whole stream's ceiling, picture and stereo sound, in bits
// per second: what Jellyfin's MaxStreamingBitrate means.
func (p Preset) Bitrate() int { return p.VideoBitrate + p.AudioBitrate }

// Lookup finds a preset by its id; "" is Original. ok is false for any
// other value, which callers refuse.
func Lookup(id string) (Preset, bool) {
	if id == "" {
		return Original, true
	}
	for _, p := range Presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// IDs are the presets' ids, in the menu's order.
func IDs() []string {
	out := make([]string, len(Presets))
	for i, p := range Presets {
		out[i] = p.ID
	}
	return out
}

// Source is what is known of a file's picture: its size in pixels and its
// bitrate in bits per second (the whole file's when the picture's own is
// not known; 0 when neither is).
type Source struct {
	Width, Height int
	Bitrate       int64
}

// Shrinks reports whether p makes src smaller: a picture larger than its
// box, or a bitrate above its ceiling. A preset that would only copy the
// film at the same size and a lower bitrate than it already has is no
// choice at all, so it is not offered, and a request for it plays the file
// as it is (Decide then leaves the plan uncapped).
func (p Preset) Shrinks(src Source) bool {
	if !p.Capped() {
		return false
	}
	if src.Width > p.Width || src.Height > p.Height {
		return true
	}
	return src.Bitrate > int64(p.Bitrate())
}

// Offer is the presets the menu shows for src: those that shrink it. A
// file already at 480p and 1 Mbps has none, and the menu shows no Quality
// heading at all.
func Offer(src Source) []Preset {
	out := []Preset{}
	for _, p := range Presets {
		if p.Shrinks(src) {
			out = append(out, p)
		}
	}
	return out
}

// Fit is the size a width x height picture is scaled to so it fits in a
// boxW x boxH box, keeping its shape, with both sides even (H.264 in
// 4:2:0 needs that). A picture that already fits keeps its size, and so
// does one whose size is not known (0).
func Fit(width, height, boxW, boxH int) (int, int) {
	if width <= 0 || height <= 0 || (width <= boxW && height <= boxH) {
		return width, height
	}
	// The side that overflows most sets the scale; the other follows it,
	// rounded to the nearest even number.
	w, h := boxW, height*boxW/width
	if height*boxW > boxH*width {
		w, h = width*boxH/height, boxH
	}
	even := func(n int) int { return max(2, (n+1)&^1) }
	return min(even(w), boxW&^1), min(even(h), boxH&^1)
}
