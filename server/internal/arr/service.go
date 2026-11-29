package arr

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"movienight/server/internal/asked"
	"movienight/server/internal/cache"
	"movienight/server/internal/clients"
	"movienight/server/internal/titles"
)

// LiveTTL is how long one title's live read is shared by everyone polling
// it: the title page's button polls every 5 to 8 seconds while a download
// runs, so one read per title per window serves every open page.
const LiveTTL = 5 * time.Second

// LiveKeep is how long a live read is kept to show when Radarr or Sonarr
// stops answering: the button keeps its last known state.
const LiveKeep = 10 * time.Minute

// TVDBFunc gives a show's TheTVDB id from its TMDB id (TMDB's external
// ids); 0 when TMDB doesn't know one. Sonarr adds shows by TVDB id only.
type TVDBFunc func(ctx context.Context, tmdbID int) (int, error)

// Service adds requested titles to Radarr and Sonarr and says how far
// every title is.
type Service struct {
	Map     *Map
	clients *clients.Set
	cache   *cache.Cache
	tvdb    TVDBFunc
	log     *slog.Logger
	// EpisodesWait and EpisodesPoll are the constants (tests shorten them).
	EpisodesWait, EpisodesPoll time.Duration
}

// New makes the service. Its clients are read per call (tests swap them).
func New(m *Map, cl *clients.Set, c *cache.Cache, tvdb TVDBFunc, log *slog.Logger) *Service {
	return &Service{Map: m, clients: cl, cache: c, tvdb: tvdb, log: log, EpisodesWait: EpisodesWait, EpisodesPoll: EpisodesPoll}
}

// Ready reports whether titles of this kind can be requested: films need
// Radarr, shows Sonarr.
func (s *Service) Ready(media string) bool {
	if media == "tv" {
		return s.clients.Sonarr.Enabled()
	}
	return s.clients.Radarr.Enabled()
}

// Added is what a request did.
type Added struct {
	// Already: Radarr or Sonarr already wanted everything asked for;
	// nothing was changed.
	Already bool
	// Episodes are the asked episodes Sonarr did not want yet and now
	// does (those it wanted or had already are left out): what the
	// request row keeps, so asking again for an episode is no new request.
	Episodes [][2]int
	// Media is the title's status after the request, as written to the map.
	Media Media
}

// EpisodesWait bounds how long a request for single episodes of a show
// Sonarr has just added waits for Sonarr to list the show's episodes (its
// refresh after the add, usually two or three seconds): their ids are
// needed to monitor them. EpisodesPoll is how often it looks meanwhile.
const (
	EpisodesWait = 20 * time.Second
	EpisodesPoll = 500 * time.Millisecond
)

// Add asks Radarr for a film or Sonarr for a show (what of it: ask), and
// searches for it at once. A title they have already is not added twice: a
// film they stopped wanting is wanted again, a show gets the asked seasons
// and episodes monitored. The title's map entry is updated at once, and its
// live reads forgotten, so every card and the title and season pages show
// the request now.
func (s *Service) Add(ctx context.Context, media string, tmdbID int, ask asked.Ask) (Added, error) {
	var out Added
	var err error
	if media == "tv" {
		out, err = s.addShow(ctx, tmdbID, ask)
	} else {
		out, err = s.addMovie(ctx, tmdbID)
	}
	if err != nil {
		return out, err
	}
	key := titles.Key(media, tmdbID)
	s.Map.Put(ctx, key, out.Media)
	forget := []string{liveKey(key)}
	if media == "tv" {
		seen := map[int]bool{}
		for _, e := range ask.Episodes {
			if !seen[e[0]] {
				seen[e[0]] = true
				forget = append(forget, episodesKey(key, e[0]))
			}
		}
		for _, n := range ask.Seasons {
			if !seen[n] {
				seen[n] = true
				forget = append(forget, episodesKey(key, n))
			}
		}
		if ask.Whole() {
			// Every season's episode statuses changed; they are few (one
			// key per season page read in the last LiveKeep).
			for n := range out.Media.Seasons {
				forget = append(forget, episodesKey(key, n))
			}
		}
	}
	for _, k := range forget {
		s.cache.Forget(ctx, k)
	}
	return out, nil
}

func (s *Service) addMovie(ctx context.Context, tmdbID int) (Added, error) {
	r := s.clients.Radarr
	have, err := r.MovieByTMDB(ctx, tmdbID)
	if err != nil {
		return Added{}, err
	}
	if have == nil {
		added, err := r.AddMovie(ctx, tmdbID)
		if err != nil {
			return Added{}, err
		}
		id, _ := added["id"].(float64)
		return Added{Media: Media{ID: int(id), Status: Requested}}, nil
	}
	movie := movieOf(have)
	if movie.HasFile || movie.Monitored {
		return Added{Already: true, Media: MovieMedia(movie, nil)}, nil
	}
	if err := r.Monitor(ctx, have); err != nil {
		return Added{}, err
	}
	movie.Monitored = true
	return Added{Media: MovieMedia(movie, nil)}, nil
}

// addShow adds the show to Sonarr, or changes the one it has: the asked
// seasons monitored (a whole-show ask: every season but the specials) and
// searched for, then the asked single episodes monitored and searched for.
//
// How the kinds of ask merge, all in Sonarr's own flags:
//   - an episode of a season Sonarr wants already is monitored already: it
//     asks for nothing new (Already, and not kept as a request);
//   - an episode Sonarr has the file of is not asked for again either;
//   - a season or whole-show ask after some of its episodes were asked for
//     monitors the season, which takes in the rest of its episodes;
//   - a show added for single episodes only has nothing else monitored
//     (Sonarr's "none"), so nothing more of it downloads by itself.
func (s *Service) addShow(ctx context.Context, tmdbID int, ask asked.Ask) (Added, error) {
	seasonAsked := map[int]bool{}
	for _, n := range ask.Seasons {
		seasonAsked[n] = true
	}
	whole := ask.Whole()
	// None asked: every season but the specials.
	monitor := func(n int) bool { return seasonAsked[n] || (whole && n > 0) }
	seasonsAsked := whole || len(ask.Seasons) > 0
	tvdb, err := s.tvdb(ctx, tmdbID)
	if err != nil {
		return Added{}, err
	}
	if tvdb == 0 {
		return Added{}, &clients.ArrError{Service: "Sonarr", Status: http.StatusUnprocessableEntity,
			Msg: "can't add this show: TMDB has no TheTVDB id for it, and Sonarr finds shows by that"}
	}
	sn := s.clients.Sonarr
	have, err := sn.SeriesByTVDB(ctx, tvdb)
	if err != nil {
		return Added{}, err
	}
	var id int
	changed := false
	if have == nil {
		added, err := sn.AddSeries(ctx, tvdb, monitor, seasonsAsked)
		if err != nil {
			return Added{}, err
		}
		f, _ := added["id"].(float64)
		id, changed = int(f), true
	} else {
		f, _ := have["id"].(float64)
		id = int(f)
		if seasonsAsked {
			newly, err := sn.MonitorSeasons(ctx, have, monitor)
			if err != nil {
				return Added{}, err
			}
			changed = newly != nil
		}
	}
	var newEps [][2]int
	if len(ask.Episodes) > 0 {
		newEps, err = s.monitorEpisodes(ctx, id, ask.Episodes, have == nil)
		if err != nil {
			return Added{}, err
		}
		if len(newEps) > 0 {
			// Sonarr grabs nothing for a show it doesn't monitor (one its
			// "none" left unmonitored, or one unmonitored by hand): turned
			// on, every season left as it was. Nothing is sent when it is.
			raw := have
			if raw == nil {
				if raw, err = sn.SeriesByTVDB(ctx, tvdb); err != nil {
					return Added{}, err
				}
			}
			if raw != nil {
				if _, err := sn.MonitorSeasons(ctx, raw, func(int) bool { return false }); err != nil {
					return Added{}, err
				}
			}
		}
	}
	already := !changed && len(newEps) == 0
	// The status after it: read back, as Sonarr now counts the seasons.
	// A failed read is not a failed request (it was made): the map then
	// says "requested" until the next pull.
	if series, err := sn.Series(ctx, id); err == nil && series != nil {
		return Added{Already: already, Episodes: newEps, Media: SeriesMedia(*series, nil)}, nil
	} else if err != nil {
		s.log.WarnContext(ctx, "reading the show back from Sonarr failed", "err", err)
	}
	return Added{Already: already, Episodes: newEps, Media: Media{ID: id, Status: Requested}}, nil
}

// monitorEpisodes monitors the asked episodes Sonarr neither wants nor has
// yet, and searches for them, in one call each; it returns those episodes.
// fresh: the show was added just now, so its episodes may not be listed
// yet, and are waited for (EpisodesWait). An asked episode Sonarr doesn't
// list (TMDB and TheTVDB number it differently) fails the request, naming
// it, before anything is monitored: the person can ask for the season.
func (s *Service) monitorEpisodes(ctx context.Context, seriesID int, want [][2]int, fresh bool) ([][2]int, error) {
	sn := s.clients.Sonarr
	wait := time.Duration(0)
	if fresh {
		wait = s.EpisodesWait
	}
	deadline := time.Now().Add(wait)
	var byNumber map[[2]int]clients.SonarrEpisode
	var missing [][2]int
	for {
		eps, err := sn.Episodes(ctx, seriesID, -1)
		if err != nil {
			return nil, err
		}
		byNumber = make(map[[2]int]clients.SonarrEpisode, len(eps))
		for _, e := range eps {
			byNumber[[2]int{e.SeasonNumber, e.EpisodeNumber}] = e
		}
		missing = missing[:0]
		for _, a := range want {
			if _, ok := byNumber[a]; !ok {
				missing = append(missing, a)
			}
		}
		// A show Sonarr has had for a while lists what it ever will; one
		// added a moment ago is waited for while it lists nothing or not
		// all that was asked.
		if len(missing) == 0 || (!fresh && len(eps) > 0) || time.Now().Add(s.EpisodesPoll).After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(s.EpisodesPoll):
		}
	}
	if len(missing) > 0 {
		names := make([]string, len(missing))
		for i, m := range missing {
			names[i] = fmt.Sprintf("S%02dE%02d", m[0], m[1])
		}
		msg := "doesn't list " + strings.Join(names, ", ") + " of this show; ask for the season instead"
		if len(byNumber) == 0 {
			msg = "is still reading this show's episodes; ask again in a minute"
		}
		return nil, &clients.ArrError{Service: "Sonarr", Status: http.StatusUnprocessableEntity, Msg: msg}
	}
	var ids []int
	var newly [][2]int
	for _, a := range want {
		e := byNumber[a]
		if e.Monitored || e.HasFile {
			continue // wanted or here already: nothing new
		}
		ids = append(ids, e.ID)
		newly = append(newly, a)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if err := sn.MonitorEpisodes(ctx, ids); err != nil {
		return nil, err
	}
	if err := sn.SearchEpisodes(ctx, ids); err != nil {
		return newly, err
	}
	return newly, nil
}

// movieOf reads the fields Movie Night uses from Radarr's raw movie.
func movieOf(raw clients.JSON) clients.RadarrMovie {
	id, _ := raw["id"].(float64)
	tmdb, _ := raw["tmdbId"].(float64)
	hasFile, _ := raw["hasFile"].(bool)
	monitored, _ := raw["monitored"].(bool)
	return clients.RadarrMovie{ID: int(id), TMDBID: int(tmdb), HasFile: hasFile, Monitored: monitored}
}

func liveKey(key string) string { return "arr-live:" + key }

// episodesKey is one season's episode statuses' live read.
func episodesKey(key string, season int) string { return fmt.Sprintf("arr-eps:%s:%d", key, season) }

// Live is one title's status read from Radarr or Sonarr now (shared by
// everyone asking for LiveTTL), with its downloads; ok false when neither
// has it, or that kind can't be requested here. A show is found by the
// Sonarr id the map knows (Sonarr can't be asked by TMDB id). What is read
// is written back to the map. Trouble with no kept copy is logged and reads
// as the map's entry: the page shows rather than failing.
func (s *Service) Live(ctx context.Context, media string, tmdbID int) (Media, bool) {
	if !s.Ready(media) {
		return Media{}, false
	}
	key := titles.Key(media, tmdbID)
	type answer struct {
		Media Media `json:"m"`
		Found bool  `json:"f"`
	}
	got, stale, err := cache.CachedOrCopy(ctx, s.cache, liveKey(key), cache.Options{TTL: LiveTTL, Keep: LiveKeep},
		func(ctx context.Context) (answer, error) {
			md, found, err := s.read(ctx, media, tmdbID, key)
			return answer{md, found}, err
		})
	if err != nil {
		s.log.WarnContext(ctx, "live title status failed", "err", err)
		md, ok := s.Map.Get(ctx, []string{key})[key]
		return md, ok
	}
	if !stale && got.Found {
		s.Map.Put(ctx, key, got.Media)
	}
	return got.Media, got.Found
}

func (s *Service) read(ctx context.Context, media string, tmdbID int, key string) (Media, bool, error) {
	if media == "tv" {
		known, ok := s.Map.Get(ctx, []string{key})[key]
		if !ok || known.ID == 0 {
			return Media{}, false, nil
		}
		sn := s.clients.Sonarr
		series, err := sn.Series(ctx, known.ID)
		if err != nil || series == nil {
			return Media{}, false, err
		}
		queue, err := sn.QueueFor(ctx, series.ID)
		if err != nil {
			return Media{}, false, err
		}
		return SeriesMedia(*series, queue), true, nil
	}
	r := s.clients.Radarr
	raw, err := r.MovieByTMDB(ctx, tmdbID)
	if err != nil || raw == nil {
		return Media{}, false, err
	}
	movie := movieOf(raw)
	var queue []clients.QueueItem
	if !movie.HasFile {
		if queue, err = r.QueueFor(ctx, movie.ID); err != nil {
			return Media{}, false, err
		}
	}
	return MovieMedia(movie, queue), true, nil
}

// SeasonEpisodes is each episode's status in one season of a show, read
// from Sonarr now (shared by everyone asking for LiveTTL, and its last
// answer kept LiveKeep to show while Sonarr is away): available when Sonarr
// has its file, downloading while it is in the queue, requested while
// Sonarr wants it; an episode with none is left out. ok false when Sonarr
// isn't set up here or doesn't have the show. Keyed by TMDB's episode
// number (Sonarr's, which agree for nearly every show). Trouble with no
// kept copy is logged and reads as nothing known: the season page shows.
func (s *Service) SeasonEpisodes(ctx context.Context, tmdbID, season int) (map[int]string, bool) {
	if !s.Ready("tv") {
		return nil, false
	}
	key := titles.Key("tv", tmdbID)
	known, ok := s.Map.Get(ctx, []string{key})[key]
	if !ok || known.ID == 0 {
		return nil, false
	}
	type answer struct {
		Episodes map[int]string `json:"e"`
		Found    bool           `json:"f"`
	}
	got, _, err := cache.CachedOrCopy(ctx, s.cache, episodesKey(key, season), cache.Options{TTL: LiveTTL, Keep: LiveKeep},
		func(ctx context.Context) (answer, error) {
			sn := s.clients.Sonarr
			eps, err := sn.Episodes(ctx, known.ID, season)
			if err != nil {
				return answer{}, err
			}
			queue, err := sn.QueueFor(ctx, known.ID)
			if err != nil {
				return answer{}, err
			}
			return answer{Episodes: EpisodeStatuses(eps, queue), Found: true}, nil
		})
	if err != nil {
		s.log.WarnContext(ctx, "live episode status failed", "err", err)
		return nil, false
	}
	return got.Episodes, got.Found
}

// Message is an ArrError as the person sees it ("Radarr: ..."), and the
// HTTP status it is answered with: theirs for a refusal (a 4xx), 502 when
// they failed or didn't answer.
func Message(err *clients.ArrError) (int, string) {
	status := http.StatusBadRequest
	if err.Status >= 500 {
		status = http.StatusBadGateway
	} else if err.Status == http.StatusUnprocessableEntity || err.Status == http.StatusNotFound {
		status = http.StatusUnprocessableEntity
	}
	return status, err.Error()
}
