// Package subprefs is a person's subtitle settings: their language and when
// subtitles show by themselves. Every player of Movie Night's reads them
// when a play starts (playback.PickSubtitle: the website's, the phone
// app's and the TV's), and Download subtitles searches in the language
// first. GET/PUT /me/subtitles (rw/profile) show and change them.
package subprefs

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"movienight/server/internal/apierr"
	"movienight/server/internal/rw/schema"
	"movienight/server/internal/settings"
)

// The settings keys, as saved since the Python app, so an install's
// choices carry over.
const (
	LangKey = "subtitle_language"
	ModeKey = "subtitle_mode"
)

// The modes, as Kodi's and Jellyfin's settings say it:
//   - Off: never by themselves, only a track picked for the title;
//   - Foreign: forced ones (signs, a foreign line) always, and the full
//     track when the audio is in another language (the default);
//   - Always: always.
const (
	Off     = "off"
	Foreign = "foreign"
	Always  = "always"
)

// Modes are the modes in the order Profile lists them.
var Modes = []string{Off, Foreign, Always}

// DefaultLanguage is the language until the person picks one (ISO 639-2).
const DefaultLanguage = "eng"

// Prefs is the person's subtitle settings (schema.SubtitlePrefs).
type Prefs = schema.SubtitlePrefs

// Service reads and saves them.
type Service struct{ s *settings.Service }

// New makes the service.
func New(s *settings.Service) *Service { return &Service{s: s} }

// Get is the person's settings, the defaults for what they never chose.
func (p *Service) Get(ctx context.Context, userID int32) (Prefs, error) {
	lang := DefaultLanguage
	if _, err := p.s.User(ctx, userID, LangKey, &lang); err != nil {
		return Prefs{}, err
	}
	mode := Foreign
	if _, err := p.s.User(ctx, userID, ModeKey, &mode); err != nil {
		return Prefs{}, err
	}
	if !slices.Contains(Modes, mode) {
		// Only Save writes it, and Save checks it: another value is a
		// broken row, said as an error rather than read as the default.
		return Prefs{}, fmt.Errorf("user %d: unknown subtitle mode %q", userID, mode)
	}
	return Prefs{Language: &lang, Mode: mode}, nil
}

// Save keeps what is given (nil leaves a setting as it is) and returns the
// settings as Get does. A language is up to three letters, lower-cased; one
// with no letters means no preferred language.
func (p *Service) Save(ctx context.Context, userID int32, language, mode *string) (Prefs, error) {
	if mode != nil && !slices.Contains(Modes, *mode) {
		return Prefs{}, apierr.New(http.StatusUnprocessableEntity, "Subtitles: off, foreign or always")
	}
	if language != nil {
		l := strings.ToLower(strings.TrimSpace(*language))
		// Cut by characters: a byte cut could split a letter in two.
		if r := []rune(l); len(r) > 3 {
			l = string(r[:3])
		}
		if strings.IndexFunc(l, func(r rune) bool { return !unicode.IsLetter(r) }) >= 0 {
			l = ""
		}
		if err := p.s.SetUser(ctx, userID, LangKey, l); err != nil {
			return Prefs{}, err
		}
	}
	if mode != nil {
		if err := p.s.SetUser(ctx, userID, ModeKey, *mode); err != nil {
			return Prefs{}, err
		}
	}
	return p.Get(ctx, userID)
}
