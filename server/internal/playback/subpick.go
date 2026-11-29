package playback

// The subtitle a play starts with, chosen as Kodi and Jellyfin choose it:
// nothing is asked before playing. The same rules serve every player of
// Movie Night's (Watch, for Jellyfin and library files): the website's, the
// phone app's and the TV's get the same choice from the same answer.
//
//  1. A track the person picked for this title before wins: the very track
//     on the same file, else the track most like it (same language, forced
//     or not, hearing impaired or not) on another file or episode. Off
//     picked stays off.
//  2. Otherwise their subtitle language and mode (Profile → Subtitles):
//     - Off: none.
//     - Forced and foreign audio (the default): a forced track in their
//       language always (signs, a line in another language); the full
//       track when the audio playing is in another language.
//     - Always: the full track.
//     An audio track with no language named is not taken as foreign, as
//     Jellyfin does: most untagged tracks are the film's own language.
//
// Among the tracks that fit, text beats a picture (PGS, VobSub), which has
// to be burnt into the video, a transcode: a picture is chosen only when
// nothing else fits. Then a normal track beats one for the hard of hearing
// (SDH), and a forced one comes last when it is the full track that is
// wanted. The file's own tracks and the files beside it (Bazarr's, Radarr's)
// count alike; one found online comes after them, and the file's order
// settles the rest.

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"movienight/server/internal/media/sidecar"
	"movienight/server/internal/store"
	"movienight/server/internal/subprefs"
)

// SubCandidate is one track a play can start with, as the choice sees it.
type SubCandidate struct {
	Key      string // the file's stream index ("3"), or "o<id>" for one found online
	Language string // in any form sidecar.Language reads; "" when unknown
	Forced   bool
	HI       bool // for the hard of hearing (SDH, CC)
	Picture  bool // needs burning in
	Online   bool
}

// SubMemory is the track the person picked for the title last
// (subtitle_choices): Track "" is Off.
type SubMemory struct {
	File, Track, Language string
	Forced, HI            bool
}

// SubPrefs is the person's subtitle language and mode (subprefs.Off and the rest).
type SubPrefs struct {
	Language string
	Mode     string
}

// PickSubtitle is the key of the track to start with, "" for none. file
// is the file playing (as SubMemory.File names it), audio the language of
// the audio track playing ("" when unknown).
func PickSubtitle(cands []SubCandidate, prefs SubPrefs, audio string, mem *SubMemory, file string) string {
	if mem != nil {
		if mem.Track == "" {
			return ""
		}
		if mem.File == file {
			for _, c := range cands {
				if c.Key == mem.Track {
					return c.Key
				}
			}
		}
		lang := sidecar.Language(mem.Language)
		var like []SubCandidate
		for _, c := range cands {
			if lang != "" && sidecar.Language(c.Language) == lang && c.Forced == mem.Forced {
				like = append(like, c)
			}
		}
		if best := bestSub(like, mem.HI); best != "" {
			return best
		}
		// Nothing like it on this file: the person's settings decide.
	}
	lang := sidecar.Language(prefs.Language)
	if prefs.Mode == subprefs.Off || lang == "" {
		return ""
	}
	var forced, full []SubCandidate
	for _, c := range cands {
		if sidecar.Language(c.Language) != lang {
			continue
		}
		if c.Forced {
			forced = append(forced, c)
		} else {
			full = append(full, c)
		}
	}
	a := sidecar.Language(audio)
	if prefs.Mode == subprefs.Always || (a != "" && a != lang) {
		if best := bestSub(full, false); best != "" {
			return best
		}
	}
	// Forced lines are for every mode but Off (and stand in for a full
	// track the file does not have).
	return bestSub(forced, false)
}

// bestSub is the best of tracks that all fit: text before a picture, then
// the hearing-impaired kind wanted (hi) before the other, the file's own
// before one found online, then the file's order.
func bestSub(cands []SubCandidate, hi bool) string {
	best, bestScore := "", -1
	for _, c := range cands {
		score := 0
		if !c.Picture {
			score += 4
		}
		if c.HI == hi {
			score += 2
		}
		if !c.Online {
			score++
		}
		if score > bestScore { // the first of equals wins: the file's order
			best, bestScore = c.Key, score
		}
	}
	return best
}

// subPrefs is the person's subtitle settings.
func (s *Service) subPrefs(ctx context.Context, u store.User) (SubPrefs, error) {
	prefs, err := s.subs.Get(ctx, u.ID)
	if err != nil {
		return SubPrefs{}, err
	}
	return SubPrefs{Language: deref(prefs.Language), Mode: prefs.Mode}, nil
}

// subMemory is the person's last pick for the title, nil when none.
func (s *Service) subMemory(ctx context.Context, u store.User, media string, tmdbID int) (*SubMemory, error) {
	r, err := s.q.SubtitleChoiceGet(ctx, store.SubtitleChoiceGetParams{UserID: u.ID, MediaType: media, TmdbID: int32(tmdbID)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &SubMemory{File: r.File, Track: r.Track, Language: r.Language, Forced: r.Forced, HI: r.HearingImpaired}, nil
}

// RememberSubtitle keeps a pick for the title: the track (SubCandidate.Key,
// "" for off) on file, and what it was, for the next file or episode.
func (s *Service) RememberSubtitle(ctx context.Context, u store.User, media string, tmdbID int, file string, c SubCandidate) error {
	return s.q.SubtitleChoiceSet(ctx, store.SubtitleChoiceSetParams{UserID: u.ID, MediaType: media, TmdbID: int32(tmdbID),
		File: file, Track: c.Key, Language: sidecar.Language(c.Language), Forced: c.Forced, HearingImpaired: c.HI})
}

// chooseSubtitle reads the person's settings and last pick and applies
// PickSubtitle.
func (s *Service) chooseSubtitle(ctx context.Context, u store.User, media string, tmdbID int, file string,
	cands []SubCandidate, audio string) (string, error) {
	prefs, err := s.subPrefs(ctx, u)
	if err != nil {
		return "", err
	}
	mem, err := s.subMemory(ctx, u, media, tmdbID)
	if err != nil {
		return "", err
	}
	return PickSubtitle(cands, prefs, audio, mem, file), nil
}

// trackKey is a file track's key (its stream index).
func trackKey(index int) string { return strconv.Itoa(index) }

// keyIndex reads a file track's key back; ok false for an online one.
func keyIndex(key string) (int, bool) {
	n, err := strconv.Atoi(key)
	return n, err == nil
}

// ---------------------------------------------------------------------------
// Labels
// ---------------------------------------------------------------------------

// labelNoise are the words a track's title carries that the label says
// otherwise (the flags) or not at all (the format, Jellyfin's "Default"
// and "External").
var labelNoise = map[string]bool{"forced": true, "foreign": true, "sdh": true, "cc": true, "hi": true, "hearing": true,
	"impaired": true, "default": true, "external": true, "full": true, "subrip": true, "srt": true, "ass": true,
	"ssa": true, "pgs": true, "pgssub": true, "hdmv_pgs_subtitle": true, "sup": true, "vobsub": true,
	"dvd_subtitle": true, "dvdsub": true, "dvb_subtitle": true, "webvtt": true, "vtt": true, "mov_text": true,
	"text": true, "und": true, "undefined": true, "unknown": true}

// subFlags reads the flags a track's title states in words: "English
// [Forced]", "English SDH".
func subFlags(title string) (forced, hi bool) {
	for _, w := range labelWords(title) {
		switch strings.ToLower(w) {
		case "forced", "foreign":
			forced = true
		case "sdh", "cc", "hi":
			hi = true
		}
	}
	t := strings.ToLower(title)
	return forced, hi || strings.Contains(t, "hearing impaired")
}

func labelWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '-' || r == '[' || r == ']' || r == '(' || r == ')' || r == '.' || r == ',' || r == '|' || r == '/'
	})
}

// subLabel is a subtitle's name in the menus: its language, what its own
// title adds ("Commentary", "Signs"), and Forced or SDH; never the format.
// n is its place among the file's subtitles, for "Track n" when nothing
// else names it.
func subLabel(language, title string, forced, hi bool, n int) string {
	var parts []string
	name := sidecar.Name(language)
	if name != "" {
		parts = append(parts, name)
	}
	lang := sidecar.Language(language)
	var rest []string
	for _, w := range labelWords(title) {
		lw := strings.ToLower(w)
		if labelNoise[lw] || (lang != "" && sidecar.Language(w) == lang) {
			continue
		}
		rest = append(rest, w)
	}
	if len(rest) > 0 {
		parts = append(parts, strings.Join(rest, " "))
	}
	if len(parts) == 0 {
		parts = append(parts, "Track "+strconv.Itoa(n))
	}
	if forced {
		parts = append(parts, "Forced")
	}
	if hi {
		parts = append(parts, "SDH")
	}
	return strings.Join(parts, " · ")
}

// distinctLabels numbers labels that would read the same ("English",
// "English 2"), so every entry in a menu can be told apart.
func distinctLabels(labels []string) []string {
	seen := map[string]int{}
	out := make([]string, len(labels))
	for i, l := range labels {
		seen[l]++
		if seen[l] > 1 {
			out[i] = l + " " + strconv.Itoa(seen[l])
		} else {
			out[i] = l
		}
	}
	return out
}
