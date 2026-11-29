package home

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"

	"movienight/server/internal/arr"
	"movienight/server/internal/cache"
	"movienight/server/internal/clients"
	"movienight/server/internal/homecfg"
	"movienight/server/internal/jfsync"
	"movienight/server/internal/rw/schema"
	"movienight/server/internal/scrobble"
	"movienight/server/internal/store"
	"movienight/server/internal/titles"
	"movienight/server/internal/upnext"
	"movienight/server/internal/users"
	"movienight/server/internal/userstate"
)

// ---------------------------------------------------------------------------
// Up next
// ---------------------------------------------------------------------------
//
// Up next is these sources merged into one row, one card per title, the
// newest activity first:
//
//   - Movie Night's own records, for everyone: what was started and not
//     finished (watch_progress, kept by Play here, the Jellyfin plugin and
//     Kodi) and the next episode, in Movie Night's own libraries, of a show
//     whose furthest watched episode is behind the person (history, from
//     every source: plays here, Trakt, Jellyfin's plays);
//   - Jellyfin's "Continue watching" and "Next up", when the person linked
//     Jellyfin;
//   - the next episode of every show the person is watching, from TMDB, in
//     a library or not, as the worker worked it out (internal/upnext; Home
//     asks TMDB nothing). One in a library plays; one nobody has yet is
//     shown with Sonarr's status for its season so it can be requested. One out since the
//     person last watched the show is marked new, and its air date counts
//     as activity, so a new episode comes to the front.
//
// The same title from both (a film played through Jellyfin with the plugin
// installed is in each) is one card: the newer activity wins, Jellyfin's on
// a tie (its card carries the Jellyfin item). The worker's next episode is
// folded in after (foldStored): it names and marks the card of the same
// episode, and stands for the show only where nothing playable does.

// Jellyfin's two lists are cached for continueTTL under cache.ContinueKey
// (two calls to another server on every Home view would be slow); everything
// that changes what the person watched forgets it (see there). Movie
// Night's own half is one indexed query, read fresh on every view, so a
// play stopped or a watch marked shows at once.
const continueTTL = 60 * time.Second

// ownMinResume is how far into a film or episode (seconds) a play must
// have got to count as started, or ownMinShare of its length when that is
// less (a clip of a few minutes): opening one by mistake and closing it
// again does not put it in Up next.
const (
	ownMinResume = 60
	ownMinShare  = 0.05
)

// nextUpWindow is how recently a show must have been watched for its next
// episode to be offered (upnext.Window: the worker and Home agree on what
// "watching" is).
const nextUpWindow = upnext.Window

type continueData struct {
	Resume []clients.JSON `json:"resume"`
	Next   []clients.JSON `json:"next"`
}

// upNext is one candidate card and what it is ordered and merged by.
type upNext struct {
	item schema.UpNextItem
	// at is the person's newest activity with it (zero: not known; those go
	// last, in the order they came).
	at time.Time
	// own: from Movie Night's own records, whose stored names are the
	// player's; the title cache's name and runtime are used when known.
	own bool
	// position is how far into it the person is (seconds; own only), for
	// the progress bar when the player named no length.
	position int
	// show is the TMDB id of a Jellyfin Next up episode's show, dated by the
	// show's newest watch here (Jellyfin does not say when it was watched).
	show int
	// resume: something in progress (a position here, Jellyfin's Continue
	// watching), which the worker's next episode never replaces.
	resume bool
	// named: the episode's name is in the subtitle already.
	named bool
}

// dedupeKey is what makes two candidates the same card: the title, else (a
// Jellyfin item no TMDB id was found for) the Jellyfin show or item.
func (c upNext) dedupeKey() string {
	switch {
	case c.item.Key != nil:
		return *c.item.Key
	case c.item.SeriesItem != nil:
		return "jf:" + *c.item.SeriesItem
	case c.item.JellyfinID != nil:
		return "jf:" + *c.item.JellyfinID
	}
	return ""
}

// continueRow is the Up next row's items (no cap: every one, as Jellyfin's
// own lists have none). Jellyfin failing leaves its half out (logged; a
// deliberate degrade: Home still loads, with Movie Night's own half).
func (r *routes) continueRow(ctx context.Context, u *store.User, tab string) ([]schema.UpNextItem, error) {
	media := homecfg.TabMedia(tab)
	jf, err := r.jellyfinUpNext(ctx, u, media)
	if err != nil {
		return nil, err
	}
	var shows []int32
	for _, c := range jf {
		if c.show != 0 {
			shows = append(shows, int32(c.show))
		}
	}
	// "Out by today" is the person's today: an episode airing on the 12th
	// is up next once it is the 12th where they are.
	loc := users.Location(*u, r.d.Cfg.Location)
	rows, err := r.d.Q.UpNextOwn(ctx, store.UpNextOwnParams{UserID: u.ID, Media: media,
		Since: time.Now().Add(-nextUpWindow), Shows: nonNil(shows), MinS: ownMinResume, MinShare: ownMinShare,
		DoneShare: scrobble.DoneShare, Today: time.Now().In(loc).Format("2006-01-02")})
	if err != nil {
		return nil, err
	}
	own, stored, watchedAt := ownUpNext(rows, loc)
	for i := range jf {
		if jf[i].at.IsZero() && jf[i].show != 0 {
			jf[i].at = watchedAt[jf[i].show]
		}
	}
	return r.finishUpNext(ctx, u, foldStored(mergeUpNext(jf, own), stored))
}

// nonNil is xs, or an empty array: pgx sends a nil slice as NULL.
func nonNil(xs []int32) []int32 {
	if xs == nil {
		return []int32{}
	}
	return xs
}

// mergeUpNext is the row's order: newest activity first, one card per
// title. first's candidates win a tie (they come first in a stable sort).
func mergeUpNext(first, second []upNext) []upNext {
	all := append(append([]upNext{}, first...), second...)
	sort.SliceStable(all, func(i, j int) bool { return all[i].at.After(all[j].at) })
	out := all[:0]
	seen := map[string]bool{}
	for _, c := range all {
		k := c.dedupeKey()
		if k != "" && seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, c)
	}
	return out
}

// foldStored puts the worker's next episodes (stored, one per show) into
// the merged row, then orders it again (newest activity first; a stored
// episode's activity can be its air date). For each show:
//
//   - no card yet: the stored episode is the card (to play, or to request);
//   - a card of the same episode: it gets the stored name when it had none,
//     the new mark and the air date, and the later of the two activities;
//   - a card in progress: it stays (what the person is in the middle of);
//   - a card of another next episode (a library's, Jellyfin's Next up):
//     the stored one replaces it only when it is playable too. A library
//     can lack an episode, or number a show differently from TMDB; a card
//     that plays is not swapped for one that only asks for a download.
func foldStored(merged, stored []upNext) []upNext {
	at := map[string]int{}
	for i, c := range merged {
		if k := c.dedupeKey(); k != "" {
			at[k] = i
		}
	}
	for _, st := range stored {
		i, ok := at[st.dedupeKey()]
		if !ok {
			at[st.dedupeKey()] = len(merged)
			merged = append(merged, st)
			continue
		}
		c := &merged[i]
		same := c.item.Season != nil && c.item.Episode != nil &&
			*c.item.Season == *st.item.Season && *c.item.Episode == *st.item.Episode
		switch {
		case same:
			if !c.named && st.named {
				c.item.Subtitle, c.named = st.item.Subtitle, true
			}
			c.item.New, c.item.AirDate, c.item.Still = st.item.New, st.item.AirDate, st.item.Still
			if st.at.After(c.at) {
				c.at = st.at
			}
		case c.resume:
			// In progress: it stays as it is.
		case st.item.Playable:
			*c = st
		}
	}
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].at.After(merged[j].at) })
	return merged
}

// episodeLine is an episode card's second line: "S1 · E2", with the
// episode's name when known.
func episodeLine(season, episode *int, name *string) *string {
	sn, en := "?", "?"
	if season != nil {
		sn = strconv.Itoa(*season)
	}
	if episode != nil {
		en = strconv.Itoa(*episode)
	}
	line := fmt.Sprintf("S%s · E%s", sn, en)
	if name != nil && *name != "" {
		line += " – " + *name
	}
	return &line
}

func intOf32(p *int32) *int {
	if p == nil {
		return nil
	}
	n := int(*p)
	return &n
}

// ownUpNext turns UpNextOwn's rows into candidates: the progress and
// library ones, the worker's next episodes ('u', for foldStored), and the
// time of each listed show's newest watch (for Jellyfin's Next up). loc is
// the person's zone (a new episode's air date is activity from the start
// of that day there).
func ownUpNext(rows []store.UpNextOwnRow, loc *time.Location) (own, stored []upNext, watchedAt map[int]time.Time) {
	watchedAt = map[int]time.Time{}
	for _, row := range rows {
		media := "movie"
		if row.MediaType == "episode" {
			media = "tv"
		}
		k := titles.Key(media, int(row.TmdbID))
		e := schema.UpNextItem{Key: &k, Title: row.Title, Playable: true}
		c := upNext{at: row.At, own: true, position: int(row.PositionS)}
		switch row.Kind {
		case "p":
			c.resume = true
			if row.DurationS != nil && *row.DurationS > 0 {
				e.Progress = int(math.Round(100 * float64(row.PositionS) / float64(*row.DurationS)))
				if m := int(math.Round(float64(*row.DurationS) / 60)); m > 0 {
					e.RuntimeMin = &m
				}
			}
			if media == "tv" {
				e.Season, e.Episode = intOf32(row.Season), intOf32(row.Episode)
				e.Subtitle = episodeLine(e.Season, e.Episode, row.EpisodeTitle)
				c.named = row.EpisodeTitle != nil && *row.EpisodeTitle != ""
			}
		case "n":
			watchedAt[int(row.TmdbID)] = row.At
			if row.Season == nil || row.Episode == nil {
				continue // listed only for its time
			}
			e.Season, e.Episode = intOf32(row.Season), intOf32(row.Episode)
			e.Subtitle = episodeLine(e.Season, e.Episode, nil)
		case "u":
			e.Season, e.Episode = intOf32(row.Season), intOf32(row.Episode)
			e.Subtitle = episodeLine(e.Season, e.Episode, row.EpisodeTitle)
			c.named = row.EpisodeTitle != nil
			e.Playable, e.New, e.AirDate, e.Still, e.JellyfinID = row.Playable, row.IsNew, row.AirDate, row.StillPath, row.JellyfinID
			if row.IsNew && row.AirDate != nil {
				if d, err := time.ParseInLocation("2006-01-02", *row.AirDate, loc); err == nil && d.After(c.at) {
					c.at = d
				}
			}
			c.item = e
			stored = append(stored, c)
			continue
		default:
			continue
		}
		c.item = e
		own = append(own, c)
	}
	return own, stored, watchedAt
}

// requestState is a not-playable card's request status: Sonarr's for the
// episode's season (not the whole show's: a show with its first seasons
// here and the new one not asked for can be requested again). Requested,
// downloading (with how far, the show's queue), or Sonarr has the season
// (the library shows the episode by its next scan). A season partly here
// and not wanted is "can be requested": the episode is not one of the
// parts it has (it is not in a library), so the card offers its season.
func requestState(md arr.Media, season int) (*string, *schema.Progress) {
	word := func(s string) *string { return &s }
	switch md.Season(season) {
	case arr.Requested:
		return word(arr.Requested), nil
	case arr.Downloading:
		return word(arr.Downloading), md.Progress
	case arr.Available:
		return word(arr.Available), nil
	}
	return nil, nil
}

// jellyfinUpNext is the person's Jellyfin "Continue watching" then "Next
// up", one per show, as candidates; none when they have not linked
// Jellyfin, or when Jellyfin fails (logged).
func (r *routes) jellyfinUpNext(ctx context.Context, u *store.User, media string) ([]upNext, error) {
	if u.JellyfinUserID == nil || *u.JellyfinUserID == "" {
		return nil, nil
	}
	jfUser := *u.JellyfinUserID
	got, err := cache.Cached(ctx, r.d.Cache, cache.ContinueKey(u.ID), cache.Options{TTL: continueTTL},
		func(ctx context.Context) (continueData, error) {
			resume, err := r.d.Clients.Jellyfin.Resume(ctx, jfUser)
			if err != nil {
				return continueData{}, err
			}
			next, err := r.d.Clients.Jellyfin.NextUp(ctx, jfUser)
			return continueData{Resume: resume, Next: next}, err
		})
	if err != nil {
		r.d.Log.WarnContext(ctx, "Jellyfin's Up next couldn't be read; only Movie Night's own is shown", "err", err)
		return nil, nil
	}
	all := append(append([]clients.JSON{}, got.Resume...), got.Next...)
	resumed := len(got.Resume)
	var seriesIDs []string
	for _, it := range all {
		if s, _ := it["SeriesId"].(string); s != "" {
			seriesIDs = append(seriesIDs, s)
		}
	}
	series := map[string]int{}
	if len(seriesIDs) > 0 {
		rows, err := r.d.Q.SeriesTMDBIDs(ctx, seriesIDs)
		if err != nil {
			return nil, err
		}
		for _, s := range rows {
			series[s.JellyfinID] = int(s.TmdbID)
		}
	}
	str := func(m clients.JSON, k string) *string {
		if s, ok := m[k].(string); ok && s != "" {
			return &s
		}
		return nil
	}
	intOf := func(m clients.JSON, k string) *int {
		if f, ok := m[k].(float64); ok {
			n := int(f)
			return &n
		}
		return nil
	}
	var out []upNext
	seen := map[string]bool{}
	for i, it := range all {
		kind, _ := it["Type"].(string)
		c := upNext{item: schema.UpNextItem{JellyfinID: str(it, "Id"), ImageItem: str(it, "Id"), SeriesItem: str(it, "SeriesId"),
			Playable: true}, resume: i < resumed}
		e := &c.item
		switch kind {
		case "Movie":
			if media == "tv" {
				continue
			}
			ids, _ := it["ProviderIds"].(map[string]any)
			if t, _ := ids["Tmdb"].(string); t != "" {
				if n, err := strconv.Atoi(t); err == nil && n > 0 {
					k := titles.Key("movie", n)
					e.Key = &k
				}
			}
			e.Title, _ = it["Name"].(string)
		case "Episode":
			if media == "movie" {
				continue
			}
			sid, _ := it["SeriesId"].(string)
			if seen[sid] {
				continue // one per show: the one in progress, else the next
			}
			seen[sid] = true
			if tid, ok := series[sid]; ok {
				k := titles.Key("tv", tid)
				e.Key = &k
				c.show = tid
			}
			e.Title, _ = it["SeriesName"].(string)
			e.Season, e.Episode = intOf(it, "ParentIndexNumber"), intOf(it, "IndexNumber")
			e.Subtitle = episodeLine(e.Season, e.Episode, str(it, "Name"))
			c.named = str(it, "Name") != nil
		default:
			continue
		}
		if ud, ok := it["UserData"].(map[string]any); ok {
			if p, ok := ud["PlayedPercentage"].(float64); ok {
				e.Progress = int(math.Round(p))
			}
			if s, _ := ud["LastPlayedDate"].(string); s != "" {
				c.at, _ = jfsync.ParseTime(s)
			}
		}
		if ticks, ok := it["RunTimeTicks"].(float64); ok {
			if m := int(math.Round(ticks / 600_000_000)); m > 0 {
				e.RuntimeMin = &m
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// finishUpNext fills in the cards from the title cache (kind, id, images,
// and for Movie Night's own the title's name and runtime), gives a card
// that is not playable Sonarr's status (requestState) and, on a kid
// profile, keeps only titles within its age limit (userstate.State.Allowed,
// the rule every other card follows; a card without a title, or a title not
// rated, is left out).
func (r *routes) finishUpNext(ctx context.Context, u *store.User, cands []upNext) ([]schema.UpNextItem, error) {
	var keys []string
	var toRequest []userstate.Key
	for _, c := range cands {
		if c.item.Key != nil {
			keys = append(keys, *c.item.Key)
			if k, ok := userstate.KeyOf(*c.item.Key); ok && !c.item.Playable {
				toRequest = append(toRequest, k)
			}
		}
	}
	metas, err := r.d.Titles.Ensure(ctx, keys, len(keys))
	if err != nil {
		return nil, err
	}
	allowed := func(media string, id int) bool { return true }
	var status map[userstate.Key]arr.Media
	if u.IsKid {
		st, err := r.d.State.Load(ctx, *u, keys)
		if err != nil {
			return nil, err
		}
		allowed, status = st.Allowed, st.Arr
	} else if len(toRequest) > 0 {
		// Only the shared Radarr/Sonarr map (Valkey), not the whole title
		// state: the one thing these cards show.
		status = r.d.State.ArrFor(ctx, toRequest)
	}
	out := []schema.UpNextItem{}
	for _, c := range cands {
		e := c.item
		if e.Key == nil {
			if u.IsKid {
				continue
			}
			out = append(out, e)
			continue
		}
		m, id, _ := titles.Split(*e.Key)
		if !allowed(m, id) {
			continue
		}
		mt := schema.MediaType(m)
		e.MediaType, e.TMDBID = &mt, &id
		if !e.Playable && e.Season != nil {
			e.Request, e.Download = requestState(status[userstate.Key{Media: m, ID: id}], *e.Season)
		}
		if meta := metas[*e.Key]; meta != nil {
			e.Backdrop, e.Poster = meta.BackdropPath, meta.PosterPath
			if c.own && meta.Title != "" {
				e.Title = meta.Title
			}
			// A film whose player named no length: the title's runtime.
			if c.own && m == "movie" && e.RuntimeMin == nil && meta.Runtime != nil && *meta.Runtime > 0 {
				rt := *meta.Runtime
				e.RuntimeMin = &rt
				if e.Progress == 0 && c.position > 0 {
					e.Progress = min(100, int(math.Round(100*float64(c.position)/float64(rt*60))))
				}
			}
		}
		out = append(out, e)
	}
	return out, nil
}
