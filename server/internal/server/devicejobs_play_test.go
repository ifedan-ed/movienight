package server_test

// The play info a Play button asks for, the subtitle settings every player
// reads, and the outside players' routes being gone.

import (
	"testing"

	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv"
)

const filmItem = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// readyToPlay puts film 603 in the library, as Jellyfin's item with its
// file and subtitle tracks.
func readyToPlay(t *testing.T, s *testenv.Server, u *up) {
	t.Helper()
	exec(t, s, `INSERT INTO library_items (jellyfin_id, media_type, tmdb_id, title, synced_at) VALUES ($1, 'movie', 603, 'Movie 603', now())`, filmItem)
	u.set(func(u *up) {
		u.items[filmItem] = map[string]any{"Id": filmItem, "Type": "Movie", "Name": "Movie 603",
			"UserData": map[string]any{"PlaybackPositionTicks": 600_000_000},
			"MediaSources": []any{map[string]any{"Id": "ms1", "Container": "mkv", "DefaultSubtitleStreamIndex": 2,
				"MediaStreams": []any{
					map[string]any{"Type": "Video", "Index": 0},
					map[string]any{"Type": "Subtitle", "Index": 2, "Language": "eng", "DisplayTitle": "English", "IsTextSubtitleStream": true},
					map[string]any{"Type": "Subtitle", "Index": 3, "Language": "eng", "DisplayTitle": "English (file)", "IsExternal": true, "IsTextSubtitleStream": true},
					map[string]any{"Type": "Subtitle", "Index": 4, "Language": "ger", "IsTextSubtitleStream": true},
				}}}}
	})
}

type sessionRow struct {
	Outcome  *string
	Finished bool
}

func row(t *testing.T, s *testenv.Server, sid string) sessionRow {
	t.Helper()
	var r sessionRow
	if err := s.Pool.QueryRow(t.Context(), "SELECT outcome, finished_at IS NOT NULL FROM play_sessions WHERE id = $1", sid).
		Scan(&r.Outcome, &r.Finished); err != nil {
		t.Fatal(err)
	}
	return r
}

func outcome(r sessionRow) string {
	if r.Outcome == nil {
		return ""
	}
	return *r.Outcome
}

// A title only Jellyfin has plays in Movie Night's own player: the play
// info says it is there and names it. in_jellyfin is false and the lists
// are empty whatever the title, so a phone app build from before the
// outside players went opens its own player instead of their sheet.
func TestPlayInfoSendsEveryAppToItsOwnPlayer(t *testing.T) {
	s, u := startUp(t, testbase.BaseEnv(t))
	alice := s.Client("alice", true)
	readyToPlay(t, s, u)
	got := decode[struct {
		Available  bool      `json:"available"`
		InLibrary  bool      `json:"in_library"`
		InJellyfin *bool     `json:"in_jellyfin"`
		Title      *string   `json:"title"`
		Players    *[]string `json:"players"`
		Subtitles  *[]string `json:"subtitles"`
	}](t, want(t, alice.Do(t, "GET", "/api/v1/title/movie/603/play", nil), 200))
	if !got.Available || got.InLibrary || got.Title == nil || *got.Title != "Movie 603" {
		t.Fatalf("%+v", got)
	}
	if got.InJellyfin == nil || *got.InJellyfin || got.Players == nil || len(*got.Players) != 0 || got.Subtitles == nil || len(*got.Subtitles) != 0 {
		t.Fatalf("old app builds' fields: %+v", got)
	}
	// Not in any library.
	if r := want(t, alice.Do(t, "GET", "/api/v1/title/movie/604/play", nil), 200).Map(t); r["available"] != false {
		t.Fatal(r)
	}
}

// The outside players' routes are gone, all of them. An installed app
// build that still calls one gets a 404: its "Finished it?" check ignores
// a failed answer, and its outbox drops a 4xx for good.
func TestOutsidePlayerRoutesAreGone(t *testing.T) {
	s, u := startUp(t, testbase.BaseEnv(t))
	alice := s.Client("alice", true)
	readyToPlay(t, s, u)
	sid := "abcdefghijklmnopqrstuvwx"
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/v1/title/movie/603/play", `{"player":"vlc"}`},
		{"GET", "/api/v1/play/open", ""},
		{"GET", "/api/v1/play/" + sid, ""},
		{"POST", "/api/v1/play/" + sid + "/back", "{}"},
		{"POST", "/api/v1/play/" + sid + "/finish", `{"outcome":"watched"}`},
		{"GET", "/api/v1/me/players", ""},
		{"PUT", "/api/v1/me/players", `{"subtitle_language":"ger"}`},
	} {
		var body any
		if c.body != "" {
			body = c.body
		}
		if r := alice.Do(t, c.method, c.path, body); r.StatusCode != 404 && r.StatusCode != 405 {
			t.Errorf("%s %s: %d %s", c.method, c.path, r.StatusCode, r.Body)
		}
	}
}

// The subtitle language and mode: defaults until chosen, a language cut to
// three letters and lower-cased, an unknown mode refused, and a field left
// out kept.
func TestSubtitleSettings(t *testing.T) {
	s, _ := startUp(t, testbase.BaseEnv(t))
	alice := s.Client("alice", true)
	type prefs struct {
		Language *string `json:"subtitle_language"`
		Mode     string  `json:"subtitle_mode"`
	}
	got := decode[prefs](t, want(t, alice.Do(t, "GET", "/api/v1/me/subtitles", nil), 200))
	if got.Language == nil || *got.Language != "eng" || got.Mode != "foreign" {
		t.Fatalf("defaults %+v", got)
	}
	want(t, alice.Do(t, "PUT", "/api/v1/me/subtitles", `{"subtitle_mode":"sometimes"}`), 422)
	got = decode[prefs](t, want(t, alice.Do(t, "PUT", "/api/v1/me/subtitles", `{"subtitle_language":"GER"}`), 200))
	if *got.Language != "ger" || got.Mode != "foreign" {
		t.Fatalf("language only %+v", got)
	}
	got = decode[prefs](t, want(t, alice.Do(t, "PUT", "/api/v1/me/subtitles", `{"subtitle_mode":"always"}`), 200))
	if *got.Language != "ger" || got.Mode != "always" {
		t.Fatalf("mode only %+v", got)
	}
	// No letters: no preferred language.
	got = decode[prefs](t, want(t, alice.Do(t, "PUT", "/api/v1/me/subtitles", `{"subtitle_language":"12"}`), 200))
	if *got.Language != "" {
		t.Fatalf("no letters %+v", got)
	}
}
