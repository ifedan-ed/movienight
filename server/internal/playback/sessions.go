// Package playback is Movie Night's own players: the website's, the phone
// app's and the TV app's (browser.go, library.go). A play starts with the
// watch API, reports where it got to (Jellyfin hears it too, for a title
// played from Jellyfin), and records the watch itself when the film or
// episode is over. The subtitle a play starts with is chosen here as well
// (subpick.go).
//
// Each play has a row in play_sessions: what is playing, for whom, and
// whether its watch was recorded (once per play).
package playback

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"movienight/server/internal/cache"
	"movienight/server/internal/clients"
	"movienight/server/internal/config"
	"movienight/server/internal/crypto"
	"movienight/server/internal/history"
	"movienight/server/internal/jfplay"
	"movienight/server/internal/libraries"
	"movienight/server/internal/store"
	"movienight/server/internal/subprefs"
	"movienight/server/internal/subtitles"
	"movienight/server/internal/ticket"
	"movienight/server/internal/titles"
)

// Service is the playback side.
type Service struct {
	cfg     *config.Config
	q       *store.Queries
	clients *clients.Set
	keys    *crypto.Keys
	titles  *titles.Service
	cache   *cache.Cache
	subs    *subprefs.Service
	history *history.Service
	jf      *jfplay.Client
	tickets *ticket.Signer
	library *libraries.Service
	online  *subtitles.Service
	log     *slog.Logger
	now     func() time.Time
}

// Deps is what playback builds on: the shared title cache and answer
// cache, the person's subtitle settings (package subprefs, also behind
// /me/subtitles) and their history (package history, also behind "Mark
// watched"), so a play's watch is recorded exactly as one marked by hand;
// Movie Night's own libraries (package libraries, played through the media
// service), Jellyfin's playback calls for a title only Jellyfin has
// (package jfplay), the stream tickets the proxy checks (package ticket),
// and the subtitles found online for a file (package subtitles), among
// which a play's first subtitle is chosen.
type Deps struct {
	Titles   *titles.Service
	Cache    *cache.Cache
	SubPrefs *subprefs.Service
	History  *history.Service
	JFPlay   *jfplay.Client
	Tickets  *ticket.Signer
	Library  *libraries.Service
	Online   *subtitles.Service
}

// New makes the service.
func New(cfg *config.Config, pool *pgxpool.Pool, cl *clients.Set, keys *crypto.Keys, d Deps, log *slog.Logger) *Service {
	return &Service{cfg: cfg, q: store.New(pool), clients: cl, keys: keys, titles: d.Titles, cache: d.Cache,
		subs: d.SubPrefs, history: d.History, jf: d.JFPlay, tickets: d.Tickets, library: d.Library, online: d.Online, log: log, now: time.Now}
}

func (s *Service) mediaOf(ps store.PlaySession) string {
	if ps.MediaType == "movie" {
		return "movie"
	}
	return "tv"
}

// recordWatch closes a play as watched: the watch goes into the history
// (a film also leaves the watchlist) and is marked played in the person's
// Jellyfin. Once per play: the close is one conditional UPDATE, so of two
// stops at once (a double tap, two tabs) only one records the watch, and a
// play closed already changes nothing.
func (s *Service) recordWatch(ctx context.Context, u store.User, id string) error {
	now := s.now().UTC()
	outcome := "watched"
	ps, err := s.q.PlaySessionFinish(ctx, store.PlaySessionFinishParams{ID: id, UserID: u.ID, FinishedAt: &now, Outcome: &outcome})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // closed before (or gone): once only
	}
	if err != nil {
		return err
	}
	media := s.mediaOf(ps)
	title := ps.Title
	if ps.TmdbID != nil {
		meta, err := s.titles.One(ctx, media, int(*ps.TmdbID))
		if err != nil {
			return err
		}
		if meta != nil && meta.Title != "" {
			title = meta.Title
		}
	}
	mark := history.Mark{Media: media, Title: title, When: now, Season: intp(ps.Season), Episode: intp(ps.Episode),
		Source: "player"}
	if ps.TmdbID != nil {
		mark.TMDBID = int(*ps.TmdbID)
	}
	if ps.Episode != nil {
		// The session's title is "Show · S01E02 · Episode name".
		parts := strings.Split(ps.Title, " · ")
		mark.EpisodeTitle = &parts[len(parts)-1]
	}
	// Recorded as any watch marked here (a film also leaves the watchlist).
	if _, err := s.history.MarkWatched(ctx, u.ID, mark); err != nil {
		return err
	}
	if u.JellyfinUserID != nil && ps.JellyfinItemID != "" {
		// The watch is recorded here either way; Jellyfin's played mark is a
		// courtesy (its Next Up), so its failure is logged, not returned. A
		// play from Movie Night's own library has no Jellyfin item.
		if err := s.clients.Jellyfin.MarkPlayed(ctx, *u.JellyfinUserID, ps.JellyfinItemID, now); err != nil {
			s.log.WarnContext(ctx, "marking a finished play played in Jellyfin failed", "user", u.ID, "err", err)
		}
		s.cache.Forget(ctx, cache.ContinueKey(u.ID))
	}
	return nil
}

func intp(n *int32) *int {
	if n == nil {
		return nil
	}
	v := int(*n)
	return &v
}
