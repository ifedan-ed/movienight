package title

import (
	"context"
	"net/http"
	"slices"

	"movienight/server/internal/asked"
	"movienight/server/internal/profiles"
	"movienight/server/internal/rw"
	"movienight/server/internal/rw/schema"
	"movienight/server/internal/store"
)

// Requests of single episodes, beside the whole-title and season requests
// of the /request route: reading the body into an ask, a kid's ask waiting
// for a grown-up, and each episode's request status on the season page.

// requestAsk is the request body as an ask. A film asks for nothing more
// (its body is ignored, as it always was). Of a show, an asked episode of
// an asked season is dropped: the season takes it in.
func requestAsk(media string, in *schema.RequestIn) (asked.Ask, error) {
	var ask asked.Ask
	if media != "tv" || in == nil {
		return ask, nil
	}
	for _, n := range in.Seasons {
		// Huma cannot bound an array's items by tag; checked here.
		if n < 0 || n > 2147483647 {
			return ask, rw.Err(http.StatusUnprocessableEntity, "Seasons: Input should be greater than or equal to 0.")
		}
	}
	ask.Seasons = in.Seasons
	for _, e := range in.Episodes {
		if !slices.Contains(ask.Seasons, e.Season) {
			ask.Episodes = append(ask.Episodes, [2]int{e.Season, e.Episode})
		}
	}
	ask.Episodes = asked.Norm(ask.Episodes)
	return ask, nil
}

// kidRequest is a kid's request: it waits for a grown-up (or is refused when
// the profile's requests are off), and nothing is sent yet. Episodes Sonarr
// wants or has already are left out of what waits, and an ask left with
// nothing (only such episodes) is "already", as a grown-up's would be.
func (t *Title) kidRequest(ctx context.Context, u store.User, media string, id int, ask asked.Ask) (*rw.Body[schema.RequestOut], error) {
	already := false
	shown := ask.Episodes // what the answer reports on: all that was asked
	if len(ask.Episodes) > 0 {
		var keep [][2]int
		for _, season := range asked.Seasons(ask.Episodes) {
			// Sonarr's word only: an episode the kid asked for already
			// is merged into the waiting request (AddApproval), no harm.
			have, _ := t.d.Arr.SeasonEpisodes(ctx, id, season)
			for _, e := range ask.Episodes {
				if e[0] == season && have[e[1]] == "" {
					keep = append(keep, e)
				}
			}
		}
		ask.Episodes = keep
		// Every asked episode is wanted already: nothing waits. (Kept
		// as it is, the ask would now read as the whole show.)
		already = len(keep) == 0 && len(ask.Seasons) == 0
	}
	if !already {
		if err := t.d.Profiles.Ask(ctx, u, media, id, ask); err != nil {
			return nil, t.d.Fail(ctx, err)
		}
	}
	st, err := t.liveState(ctx, u, media, id)
	if err != nil {
		return nil, t.d.Fail(ctx, err)
	}
	out := schema.RequestOut{Ok: true, Already: already, State: st}
	out.Episodes = t.askedEpisodes(ctx, u, id, shown, false)
	return rw.Out(out), nil
}

// askedEpisodes is each asked episode's status after a request, as the
// season page would show it now; dry_run for all of them under DRY_RUN
// (nothing was sent, so Sonarr says nothing of them). Nil when no episode
// was asked for.
func (t *Title) askedEpisodes(ctx context.Context, u store.User, id int, eps [][2]int, dryRun bool) []schema.EpisodeRequest {
	if len(eps) == 0 {
		return nil
	}
	out := make([]schema.EpisodeRequest, 0, len(eps))
	bySeason := map[int]seasonStatuses{}
	for _, e := range eps {
		r := schema.EpisodeRequest{Season: e[0], Episode: e[1]}
		var s string
		if dryRun {
			s = "dry_run"
		} else {
			st, ok := bySeason[e[0]]
			if !ok {
				st = t.episodeStatuses(ctx, u, id, e[0])
				bySeason[e[0]] = st
			}
			s = st.of(e[1])
		}
		if s != "" {
			r.Request = &s
		}
		out = append(out, r)
	}
	return out
}

// seasonStatuses is the request status of a season's episodes: Sonarr's
// word for each, and whether a kid's waiting request covers every episode
// of the season (the whole show, or this season, asked for).
type seasonStatuses struct {
	sonarr  map[int]string
	waiting map[int]bool
	allWait bool
}

// of is one episode's status; "" when nothing of it is asked for. Sonarr's
// word wins: what Sonarr has or wants waits on nobody.
func (s seasonStatuses) of(episode int) string {
	if w := s.sonarr[episode]; w != "" {
		return w
	}
	if s.allWait || s.waiting[episode] {
		return approvalState
	}
	return ""
}

// episodeStatuses is one season's statuses: Sonarr's
// (arr.Service.SeasonEpisodes) and, on a kid's profile, what the kid asked
// for that a grown-up hasn't answered.
func (t *Title) episodeStatuses(ctx context.Context, u store.User, id, season int) seasonStatuses {
	var out seasonStatuses
	out.sonarr, _ = t.d.Arr.SeasonEpisodes(ctx, id, season)
	if !u.IsKid {
		return out
	}
	ask, waiting, err := t.d.Profiles.Asked(ctx, u, "tv", id)
	if err != nil {
		t.d.Log.WarnContext(ctx, "reading a kid's waiting request failed", "err", err)
		return out
	}
	if !waiting {
		return out
	}
	out.allWait = ask.Whole() || slices.Contains(ask.Seasons, season)
	out.waiting = map[int]bool{}
	for _, e := range ask.Episodes {
		if e[0] == season {
			out.waiting[e[1]] = true
		}
	}
	return out
}

// markSeason sets each episode's request status on a season page, and
// whether the page may offer Request. An episode in the library shows no
// kid's "approval": there is nothing to wait for.
func (t *Title) markSeason(ctx context.Context, u store.User, page *schema.SeasonOut) {
	page.CanRequest = (t.d.Arr.Ready("tv") || t.d.Cfg.DryRun) && (!u.IsKid || u.KidRequests == profiles.RequestsApproval)
	st := t.episodeStatuses(ctx, u, page.ShowID, page.Number)
	for i := range page.Episodes {
		e := &page.Episodes[i]
		s := st.of(e.Number)
		if s == approvalState && e.InLibrary {
			s = ""
		}
		if s != "" {
			e.Request = &s
		}
	}
}
