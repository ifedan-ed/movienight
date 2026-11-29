package title

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"

	"movienight/server/internal/agerating"
	"movienight/server/internal/arr"
	"movienight/server/internal/clients"
	"movienight/server/internal/rw"
	"movienight/server/internal/rw/schema"
	"movienight/server/internal/scrobble"
	"movienight/server/internal/store"
	"movienight/server/internal/titles"
	"movienight/server/internal/tmdbcache"
	"movienight/server/internal/userstate"
)

// ongoing are TMDB's statuses of a show still being made.
var ongoing = map[string]bool{"Returning Series": true, "In Production": true, "Planned": true, "Pilot": true}

// live is the title's Radarr/Sonarr status read now (arr.Service.Live);
// ok false when neither has it.
func (t *Title) live(ctx context.Context, media string, id int) (arr.Media, bool) {
	return t.d.Arr.Live(ctx, media, id)
}

// withArr folds the live status and the title's latest request into the
// state the request button reads.
func (t *Title) withArr(ctx context.Context, st schema.TitleState, md arr.Media, found bool, media string, id int) (schema.TitleState, error) {
	// The live read wins over the shared map's (up to a couple of minutes
	// old); "neither has it" too, once that kind can be requested here.
	if found || t.d.Arr.Ready(media) {
		var status *string
		if md.Status != "" {
			s := md.Status
			status = &s
		}
		st.Request = userstate.RequestWord(st.InLibrary, status)
		st.Progress = md.Progress
	}
	at, err := t.d.Q.LatestRequestAt(ctx, store.LatestRequestAtParams{MediaType: media, TmdbID: int32(id)})
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	iso := rw.ISOTime(at)
	st.RequestedAt = &iso
	return st, nil
}

// liveState is a title's state with Radarr's or Sonarr's live read: the
// polling button's answer.
func (t *Title) liveState(ctx context.Context, u store.User, media string, id int) (schema.TitleState, error) {
	st, err := t.d.State.LoadKeys(ctx, u, []userstate.Key{{Media: media, ID: id}})
	if err != nil {
		return schema.TitleState{}, err
	}
	md, found := t.live(ctx, media, id)
	state, err := t.withArr(ctx, st.Of(media, id), md, found, media, id)
	if err != nil {
		return state, err
	}
	return state, t.kidAsked(ctx, u, media, id, &state)
}

// kidAsked marks a title a kid asked for and a parent hasn't answered yet:
// its request reads "approval" until then.
func (t *Title) kidAsked(ctx context.Context, u store.User, media string, id int, st *schema.TitleState) error {
	if !u.IsKid || st.Request != nil || st.InLibrary {
		return nil
	}
	_, waiting, err := t.d.Profiles.Asked(ctx, u, media, id)
	if waiting {
		s := approvalState
		st.Request = &s
	}
	return err
}

// seasonStatus is a season's own status (Sonarr's counts for it), nil when
// nothing of it is asked for or here.
func seasonStatus(md arr.Media, n int) *string {
	if s := md.Season(n); s != "" {
		return &s
	}
	return nil
}

// approvalState is TitleState.request for a kid's request waiting for a
// parent.
const approvalState = "approval"

func sp(m map[string]any, k string) *string {
	if s, ok := m[k].(string); ok && s != "" {
		return &s
	}
	return nil
}

func ip(m map[string]any, k string) *int {
	if f, ok := m[k].(float64); ok {
		n := int(f)
		return &n
	}
	return nil
}

func objs(v any) []map[string]any {
	arr, _ := v.([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, x := range arr {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func names(v any, key string) []string {
	out := []string{}
	for _, m := range objs(v) {
		if s, _ := m[key].(string); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func providers(d clients.JSON, region string) schema.Providers {
	out := schema.Providers{Stream: []schema.StreamProvider{}, Rent: []schema.StreamProvider{}, Buy: []schema.StreamProvider{}}
	wp, _ := d["watch/providers"].(map[string]any)
	res, _ := wp["results"].(map[string]any)
	r, _ := res[region].(map[string]any)
	if r == nil {
		return out
	}
	pick := func(kind string) []schema.StreamProvider {
		list := objs(r[kind])
		prio := func(m map[string]any) float64 {
			if f, ok := m["display_priority"].(float64); ok && f != 0 {
				return f
			}
			return 99
		}
		sort.SliceStable(list, func(i, j int) bool { return prio(list[i]) < prio(list[j]) })
		ps := make([]schema.StreamProvider, 0, len(list))
		for _, p := range list {
			ps = append(ps, schema.StreamProvider{ID: ip(p, "provider_id"), Name: sp(p, "provider_name"), Logo: sp(p, "logo_path")})
		}
		return ps
	}
	out.Stream, out.Rent, out.Buy, out.Link = pick("flatrate"), pick("rent"), pick("buy"), sp(r, "link")
	return out
}

// trailer is the best YouTube video: an official trailer, then any
// trailer, then a teaser, then any video.
func trailer(d clients.JSON) *string {
	vids, _ := d["videos"].(map[string]any)
	var yt []map[string]any
	for _, v := range objs(vids["results"]) {
		if v["site"] == "YouTube" && sp(v, "key") != nil {
			yt = append(yt, v)
		}
	}
	rank := func(v map[string]any) int {
		n := 0
		if o, _ := v["official"].(bool); !o {
			n += 2
		}
		if v["type"] != "Trailer" {
			n++
		}
		return n
	}
	sort.SliceStable(yt, func(i, j int) bool { return rank(yt[i]) < rank(yt[j]) })
	url := func(v map[string]any) *string {
		u := "https://www.youtube.com/watch?v=" + v["key"].(string)
		return &u
	}
	for _, kind := range []string{"Trailer", "Teaser"} {
		for _, v := range yt {
			if v["type"] == kind {
				return url(v)
			}
		}
	}
	if len(yt) > 0 {
		return url(yt[0])
	}
	return nil
}

func episodeRef(v any) *schema.EpisodeRef {
	e, _ := v.(map[string]any)
	if len(e) == 0 {
		return nil
	}
	return &schema.EpisodeRef{Season: ip(e, "season_number"), Episode: ip(e, "episode_number"), Name: sp(e, "name"), AirDate: sp(e, "air_date")}
}

// community is everyone's ratings and comments of a title on this install,
// newest first, all of them, with the average and count.
func (t *Title) community(ctx context.Context, userID int32, media string, id int) (*schema.Community, error) {
	rows, err := t.d.Q.Community(ctx, store.CommunityParams{MediaType: media, TmdbID: int32(id)})
	if err != nil {
		return nil, err
	}
	out := &schema.Community{Others: []schema.RatingEntry{}}
	total := 0
	for _, r := range rows {
		name := r.Username
		if r.DisplayName != nil && *r.DisplayName != "" {
			name = *r.DisplayName
		}
		e := schema.RatingEntry{Name: name, Rating: int(r.Rating), Review: r.Review, RatedAt: rw.ISOTime(r.RatedAt), Mine: r.UserID == userID}
		total += int(r.Rating)
		out.Count++
		if e.Mine {
			out.Mine = &e
		} else {
			out.Others = append(out.Others, e)
		}
	}
	if out.Count > 0 {
		avg := math.Round(float64(total)/float64(out.Count)*10) / 10
		out.Average = &avg
	}
	return out, nil
}

func (t *Title) resume(ctx context.Context, userID int32, media string, id int) (*schema.Resume, error) {
	r, err := t.d.Q.ResumeFor(ctx, store.ResumeForParams{UserID: userID, Media: media, MovieKey: titles.Key("movie", id), TmdbID: int32(id)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := &schema.Resume{Season: i32(r.Season), Episode: i32(r.Episode), EpisodeTitle: r.EpisodeTitle,
		PositionS: int(r.PositionS), DurationS: i32(r.DurationS), State: scrobble.ReadState(r.State, r.UpdatedAt, time.Now()),
		Client: r.Client, Device: r.Device,
		UpdatedAt: rw.ISOTime(r.UpdatedAt)}
	if r.DurationS != nil && *r.DurationS > 0 {
		p := int(math.Round(100 * float64(r.PositionS) / float64(*r.DurationS)))
		out.Percent = &p
	}
	return out, nil
}

func i32(p *int32) *int {
	if p == nil {
		return nil
	}
	n := int(*p)
	return &n
}

// memberships: the person's own hand-made lists and whether the title is
// in each (curated lists are fixed, so they are not offered). The same
// query lists.Service.Memberships runs (db/queries/lists_lists.sql).
func (t *Title) memberships(ctx context.Context, userID int32, media string, id int) ([]schema.ListMembership, error) {
	rows, err := t.d.Q.Memberships(ctx, store.MembershipsParams{Media: media, TmdbID: int32(id), UserID: &userID})
	if err != nil {
		return nil, err
	}
	out := make([]schema.ListMembership, 0, len(rows))
	for _, r := range rows {
		out = append(out, schema.ListMembership{ID: r.ID, Name: r.Name, InList: r.InList, Source: r.Source})
	}
	return out, nil
}

// remember writes a title page's metadata to the title cache when that
// changes something (never seen, only list-sourced, or a day old): the
// Python wrote it on every view.
func (t *Title) remember(ctx context.Context, m *titles.Meta) {
	have, err := t.d.Q.TitleFreshness(ctx, []string{m.Key})
	if err == nil && len(have) == 1 && have[0].Detailed && time.Since(have[0].FetchedAt) < titles.ListStale {
		return
	}
	if err := t.d.Titles.Upsert(ctx, []*titles.Meta{m}, true); err != nil {
		// The page has its data; a cache write that fails is logged only.
		t.d.Log.WarnContext(ctx, "title cache write failed", "err", err)
	}
}

// errTMDB marks TMDB trouble for the page's 502.
var errTMDB = errors.New("TMDB")

// build is a title's whole page; nil when TMDB has no such title.
func (t *Title) build(ctx context.Context, u store.User, media string, id int) (*schema.TitleDetail, error) {
	var d clients.JSON
	var info arr.Media
	var found bool
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		var err error
		d, err = tmdbcache.Details(gctx, t.d.Cache, t.d.Clients.TMDB, media, id)
		if err != nil {
			return fmt.Errorf("%w: %v", errTMDB, err)
		}
		return nil
	})
	g.Go(func() error { info, found = t.live(gctx, media, id); return nil })
	if err := g.Wait(); err != nil {
		return nil, err
	}
	if d == nil {
		return nil, nil
	}
	meta := titles.Normalize(d, media)
	if meta == nil {
		return nil, nil
	}
	t.remember(ctx, meta)
	region := t.d.Cfg.WatchRegion
	credits, _ := d["credits"].(map[string]any)
	cast := []schema.CastMember{}
	// Everyone TMDB lists, in its order (no cut: the pages scroll the cast).
	for _, c := range objs(credits["cast"]) {
		cast = append(cast, schema.CastMember{ID: ip(c, "id"), Name: sp(c, "name"), Character: sp(c, "character"), Photo: sp(c, "profile_path")})
	}
	directors, writers := []string{}, []string{}
	seenD, seenW := map[string]bool{}, map[string]bool{}
	for _, c := range objs(credits["crew"]) {
		n, _ := c["name"].(string)
		if c["job"] == "Director" && !seenD[n] {
			seenD[n] = true
			directors = append(directors, n)
		}
		if c["department"] == "Writing" && !seenW[n] {
			seenW[n] = true
			writers = append(writers, n)
		}
	}
	seasons := []schema.Season{}
	if media == "tv" {
		directors = names(d["created_by"], "name")
		watched, err := t.history.EpisodeWatches(ctx, u.ID, t.d.Zone(u), id)
		if err != nil {
			return nil, err
		}
		perSeason := map[int]int{}
		for k := range watched {
			perSeason[k[0]]++
		}
		for _, s := range objs(d["seasons"]) {
			n := ip(s, "season_number")
			if n == nil {
				continue
			}
			seasons = append(seasons, schema.Season{Number: *n, Name: sp(s, "name"), Episodes: ip(s, "episode_count"),
				AirDate: sp(s, "air_date"), Poster: sp(s, "poster_path"), Status: seasonStatus(info, *n),
				Watched: perSeason[*n]})
		}
		// Specials last, as Jellyfin and Wako show them.
		sort.SliceStable(seasons, func(i, j int) bool {
			a, b := seasons[i].Number, seasons[j].Number
			if (a == 0) != (b == 0) {
				return b == 0
			}
			return a < b
		})
	}
	st, err := t.d.State.LoadKeys(ctx, u, []userstate.Key{{Media: media, ID: id}})
	if err != nil {
		return nil, err
	}
	state, err := t.withArr(ctx, st.Of(media, id), info, found, media, id)
	if err != nil {
		return nil, err
	}
	if err := t.kidAsked(ctx, u, media, id, &state); err != nil {
		return nil, err
	}
	label := "Directed by"
	if media == "tv" {
		label = "Created by"
	}
	statusText := sp(d, "status")
	out := &schema.TitleDetail{
		Key: meta.Key, MediaType: schema.MediaType(media), TMDBID: id, Title: meta.Title, OriginalTitle: meta.OriginalTitle,
		Year: meta.Year, ReleaseDate: meta.ReleaseDate, Poster: meta.PosterPath, Backdrop: meta.BackdropPath,
		Overview: meta.Overview, Genres: nonNil(meta.Genres), Runtime: meta.Runtime, Vote: meta.Vote(), VoteCount: meta.VoteCount,
		IMDbID: meta.IMDbID, Tagline: sp(d, "tagline"), StatusText: statusText,
		Ongoing:       media == "tv" && statusText != nil && ongoing[*statusText],
		Certification: agerating.Cert(d, media, region), Directors: directors, DirectorLabel: label, Writers: writers,
		Cast: cast, Studios: names(d["production_companies"], "name"), Networks: names(d["networks"], "name"),
		Languages: languages(d), Trailer: trailer(d), Providers: providers(d, region), Seasons: seasons,
		NumberOfSeasons: ip(d, "number_of_seasons"), NumberOfEpisodes: ip(d, "number_of_episodes"),
		LastEpisode: episodeRef(d["last_episode_to_air"]), NextEpisode: episodeRef(d["next_episode_to_air"]),
		TMDBURL: fmt.Sprintf("https://www.themoviedb.org/%s/%d", media, id), JellyfinURL: state.JellyfinURL, State: state,
	}
	if meta.IMDbID != nil {
		u := "https://www.imdb.com/title/" + *meta.IMDbID + "/"
		out.IMDbURL = &u
	}
	if c, _ := d["belongs_to_collection"].(map[string]any); c != nil {
		out.Collection = &schema.Collection{ID: ip(c, "id"), Name: sp(c, "name"), Poster: sp(c, "poster_path"), Backdrop: sp(c, "backdrop_path")}
	}
	if out.Scores, err = t.keptScores(ctx, media, id); err != nil {
		return nil, err
	}
	if out.Community, err = t.community(ctx, u.ID, media, id); err != nil {
		return nil, err
	}
	if out.Watches, err = t.history.TitleWatches(ctx, u.ID, t.d.Zone(u), media, id); err != nil {
		return nil, err
	}
	if out.Lists, err = t.memberships(ctx, u.ID, media, id); err != nil {
		return nil, err
	}
	if out.Resume, err = t.resume(ctx, u.ID, media, id); err != nil {
		return nil, err
	}
	return out, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func languages(d clients.JSON) []string {
	out := []string{}
	for _, l := range objs(d["spoken_languages"]) {
		if n := sp(l, "english_name"); n != nil {
			out = append(out, *n)
		} else if n := sp(l, "name"); n != nil {
			out = append(out, *n)
		}
	}
	return out
}
