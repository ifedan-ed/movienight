package playback

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"movienight/server/internal/apierr"
	"movienight/server/internal/jsonx"
	"movienight/server/internal/store"
)

// Info is what a Play button needs before it opens one of Movie Night's
// players: whether the title plays at all, and which episode (a show's
// next one when none is named).
type Info struct {
	Available bool
	// InLibrary: Movie Night's own library has it (the player plays that
	// copy); otherwise Jellyfin's is played.
	InLibrary bool
	Title     *string
	Season    *int
	Episode   *int
}

var errJellyfinDown = apierr.New(http.StatusBadGateway, "Jellyfin didn't answer — try again")

// libraryUser is whose Jellyfin view to read: the person's own, else the
// install owner's.
func (s *Service) libraryUser(u store.User) string {
	if u.JellyfinUserID != nil && *u.JellyfinUserID != "" {
		return *u.JellyfinUserID
	}
	return s.cfg.JellyfinUserID
}

// libraryItem is the Jellyfin item of a title in the library ("" when not).
func (s *Service) libraryItem(ctx context.Context, media string, tmdbID int) (string, error) {
	id, err := s.q.LibraryItemFor(ctx, store.LibraryItemForParams{MediaType: media, TmdbID: ptr32(tmdbID)})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func ptr32(n int) *int32 { v := int32(n); return &v }

// NextEpisode is the episode to play next: after the last one ticked, or
// S1E1; ok false when the person is caught up with what has aired (or TMDB
// does not know the show).
func (s *Service) NextEpisode(ctx context.Context, userID int32, showID int) (season, episode int, ok bool, err error) {
	d, err := s.clients.TMDB.Basic(ctx, "tv", showID)
	if err != nil || d == nil {
		return 0, 0, false, err
	}
	counts := map[int]int{}
	first := 0
	for _, se := range jsonx.List(d, "seasons") {
		n, _ := jsonx.Int(se, "season_number")
		if n <= 0 {
			continue
		}
		c, _ := jsonx.Int(se, "episode_count")
		counts[n] = c
		if first == 0 || n < first {
			first = n
		}
	}
	if len(counts) == 0 {
		return 0, 0, false, nil
	}
	last := jsonx.Child(d, "last_episode_to_air")
	ls, _ := jsonx.Int(last, "season_number")
	le, _ := jsonx.Int(last, "episode_number")
	watched, err := s.q.PlayWatchedEpisodes(ctx, store.PlayWatchedEpisodesParams{UserID: userID, TmdbID: ptr32(showID)})
	if err != nil {
		return 0, 0, false, err
	}
	sn, en := first, 1
	if len(watched) > 0 {
		ms, me := 0, 0
		for _, w := range watched {
			if int(w.Season) > ms || (int(w.Season) == ms && int(w.Episode) > me) {
				ms, me = int(w.Season), int(w.Episode)
			}
		}
		if me+1 <= counts[ms] {
			sn, en = ms, me+1
		} else {
			sn, en = ms+1, 1
		}
		for {
			c, exists := counts[sn]
			if !exists || c != 0 {
				break
			}
			sn++
		}
	}
	if _, exists := counts[sn]; !exists || sn > ls || (sn == ls && en > le) {
		return 0, 0, false, nil
	}
	return sn, en, true, nil
}

// findItem is the Jellyfin item to play: the film, or the show's episode
// (the next one when none is named).
func (s *Service) findItem(ctx context.Context, u store.User, media string, tmdbID int, season, episode *int) (string, error) {
	if media == "movie" {
		return s.libraryItem(ctx, "movie", tmdbID)
	}
	if season == nil || episode == nil {
		sn, en, ok, err := s.NextEpisode(ctx, u.ID, tmdbID)
		if err != nil || !ok {
			return "", err
		}
		season, episode = &sn, &en
	}
	series, err := s.libraryItem(ctx, "tv", tmdbID)
	uid := s.libraryUser(u)
	if err != nil || series == "" || uid == "" {
		return "", err
	}
	eps, err := s.clients.Jellyfin.Episodes(ctx, series, uid, *season)
	if err != nil {
		return "", errJellyfinDown
	}
	for _, it := range eps {
		sn, ok1 := jsonx.Int(it, "ParentIndexNumber")
		en, ok2 := jsonx.Int(it, "IndexNumber")
		if ok1 && ok2 && sn == *season && en == *episode && jsonx.Str(it, "LocationType") != "Virtual" {
			return jsonx.Str(it, "Id"), nil
		}
	}
	return "", nil
}

// PlayInfo is what a Play button needs for a title: the library's copy is
// played when there is one, else Jellyfin's.
func (s *Service) PlayInfo(ctx context.Context, u store.User, media string, tmdbID int, season, episode *int) (Info, error) {
	file, err := s.libraryFile(ctx, u, media, tmdbID, season, episode)
	if err != nil {
		return Info{}, err
	}
	itemID := ""
	if s.cfg.JellyfinEnabled() {
		if itemID, err = s.findItem(ctx, u, media, tmdbID, season, episode); err != nil {
			return Info{}, err
		}
	}
	out := Info{Available: itemID != "" || file != nil, InLibrary: file != nil}
	if file != nil {
		if file.Season != nil {
			out.Season, out.Episode = file.Season, file.Episode
		}
		return out, nil
	}
	if itemID == "" {
		return out, nil
	}
	// Only Jellyfin has it: its item names the episode (the next one when
	// none was asked for) and the title.
	uid := s.libraryUser(u)
	if uid == "" {
		return out, nil
	}
	item, err := s.clients.Jellyfin.Item(ctx, uid, itemID, "ProviderIds")
	if err != nil {
		return Info{}, errJellyfinDown
	}
	name := jsonx.Str(item, "Name")
	if jsonx.Str(item, "Type") == "Episode" {
		sn, _ := jsonx.Int(item, "ParentIndexNumber")
		en, _ := jsonx.Int(item, "IndexNumber")
		t := fmt.Sprintf("%s · S%02dE%02d · %s", jsonx.Str(item, "SeriesName"), sn, en, name)
		out.Title, out.Season, out.Episode = &t, &sn, &en
	} else if item != nil {
		out.Title = &name
	}
	return out, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func i32(n *int) *int32 {
	if n == nil {
		return nil
	}
	v := int32(*n)
	return &v
}
