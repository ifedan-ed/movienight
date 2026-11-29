package clients

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Sonarr is the shows half of requests: a requested show is added with
// the asked seasons monitored (or, when Sonarr has it already, those
// seasons are monitored) and searched for, and single asked episodes are
// monitored and searched for one by one; its seasons' file counts, its
// episodes and its queue say how far each show is (internal/arr).
//
// Sonarr 4 is needed: its series carry their TMDB id (tmdbId), which is how
// Movie Night, keyed by TMDB, finds them. Sonarr itself is keyed by TheTVDB,
// so adding a show takes its TVDB id (from TMDB's external ids).
type Sonarr struct {
	arrAPI
	rootFolder     string
	qualityProfile int
}

// SonarrSeries is the part of Sonarr's series resource Movie Night reads.
type SonarrSeries struct {
	ID        int            `json:"id"`
	TMDBID    int            `json:"tmdbId"`
	TVDBID    int            `json:"tvdbId"`
	Title     string         `json:"title"`
	Monitored bool           `json:"monitored"`
	Seasons   []SonarrSeason `json:"seasons"`
}

// SonarrSeason is one season with Sonarr's counts. EpisodeCount is the
// episodes Sonarr wants or has (monitored and aired, or with a file);
// TotalEpisodeCount is every episode it lists, aired or not.
type SonarrSeason struct {
	SeasonNumber int  `json:"seasonNumber"`
	Monitored    bool `json:"monitored"`
	Statistics   struct {
		EpisodeFileCount  int `json:"episodeFileCount"`
		EpisodeCount      int `json:"episodeCount"`
		TotalEpisodeCount int `json:"totalEpisodeCount"`
	} `json:"statistics"`
}

// NewSonarr makes the client; base "" means Sonarr is not set up.
func NewSonarr(c *http.Client, base, apiKey, rootFolder string, qualityProfile int) *Sonarr {
	return &Sonarr{arrAPI: newArrAPI("Sonarr", c, base, apiKey), rootFolder: rootFolder, qualityProfile: qualityProfile}
}

// Enabled reports whether Sonarr is set up.
func (s *Sonarr) Enabled() bool { return s.enabled() }

// AllSeries is every show Sonarr has, with each season's counts: one call,
// read by the shared status map every few minutes, never per page view.
func (s *Sonarr) AllSeries(ctx context.Context) ([]SonarrSeries, error) {
	var out []SonarrSeries
	return out, s.get(ctx, "/series", nil, &out)
}

// Series is one show by Sonarr's id; nil when it has gone.
func (s *Sonarr) Series(ctx context.Context, id int) (*SonarrSeries, error) {
	var out SonarrSeries
	found, err := s.call(ctx, http.MethodGet, fmt.Sprintf("/series/%d", id), nil, nil, &out)
	if err != nil || !found {
		return nil, err
	}
	return &out, nil
}

// SeriesByTVDB is Sonarr's show with this TVDB id, as its raw resource (a
// change is sent back whole: Sonarr's PUT replaces the series); nil when
// Sonarr doesn't have it.
func (s *Sonarr) SeriesByTVDB(ctx context.Context, tvdbID int) (JSON, error) {
	var out []JSON
	if err := s.get(ctx, "/series", url.Values{"tvdbId": {strconv.Itoa(tvdbID)}}, &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out[0], nil
}

// AddSeries adds a show by TVDB id with the seasons for which monitor says
// true monitored, in the configured root folder and quality profile. The
// body starts from Sonarr's own lookup (title, seasons, type), as its web
// page does.
//
// search: Sonarr searches for the monitored seasons' missing episodes at
// once, and no addOptions.monitor is sent, so Sonarr keeps the seasons'
// monitored flags as given (how only some seasons are asked for). Without
// search (a request for single episodes only) the show is added with
// addOptions.monitor "none": nothing of it is wanted until MonitorEpisodes
// marks the asked episodes, which SearchEpisodes then searches for. Sonarr
// lists a new show's episodes only once its refresh after the add is done
// (a few seconds), so those two come after Episodes has them.
func (s *Sonarr) AddSeries(ctx context.Context, tvdbID int, monitor func(season int) bool, search bool) (JSON, error) {
	var hits []JSON
	if err := s.get(ctx, "/series/lookup", url.Values{"term": {"tvdb:" + strconv.Itoa(tvdbID)}}, &hits); err != nil {
		return nil, err
	}
	var series JSON
	for _, h := range hits {
		if id, _ := num(h, "tvdbId"); int(id) == tvdbID {
			series = h
			break
		}
	}
	if series == nil {
		return nil, &ArrError{Service: s.name, Status: http.StatusNotFound, Msg: fmt.Sprintf("doesn't know the show with TVDB id %d", tvdbID)}
	}
	for _, season := range list(series["seasons"]) {
		n, _ := num(season, "seasonNumber")
		season["monitored"] = monitor(int(n))
	}
	series["qualityProfileId"] = s.qualityProfile
	series["rootFolderPath"] = s.rootFolder
	series["monitored"] = true
	series["seasonFolder"] = true
	opts := JSON{"ignoreEpisodesWithFiles": true, "ignoreEpisodesWithoutFiles": false, "searchForMissingEpisodes": search}
	if !search {
		opts["monitor"] = "none"
	}
	series["addOptions"] = opts
	var out JSON
	if _, err := s.call(ctx, http.MethodPost, "/series", nil, series, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SonarrEpisode is the part of Sonarr's episode resource Movie Night reads.
// Its numbers are TheTVDB's (Sonarr's); Movie Night's are TMDB's, which
// agree for nearly every show.
type SonarrEpisode struct {
	ID            int  `json:"id"`
	SeasonNumber  int  `json:"seasonNumber"`
	EpisodeNumber int  `json:"episodeNumber"`
	Monitored     bool `json:"monitored"`
	HasFile       bool `json:"hasFile"`
}

// Episodes is every episode Sonarr lists of a show (season < 0), or of one
// season. A show added a moment ago lists none until its refresh is done;
// a show Sonarr no longer has (its 404) lists none either.
func (s *Sonarr) Episodes(ctx context.Context, seriesID, season int) ([]SonarrEpisode, error) {
	q := url.Values{"seriesId": {strconv.Itoa(seriesID)}}
	if season >= 0 {
		q.Set("seasonNumber", strconv.Itoa(season))
	}
	var out []SonarrEpisode
	_, err := s.call(ctx, http.MethodGet, "/episode", q, nil, &out)
	return out, err
}

// MonitorEpisodes marks these episodes (Sonarr's ids) as wanted, in one
// call (PUT /episode/monitor), leaving every other episode as it was.
func (s *Sonarr) MonitorEpisodes(ctx context.Context, ids []int) error {
	_, err := s.call(ctx, http.MethodPut, "/episode/monitor", nil, JSON{"episodeIds": ids, "monitored": true}, nil)
	return err
}

// SearchEpisodes has Sonarr search for these episodes now (EpisodeSearch).
func (s *Sonarr) SearchEpisodes(ctx context.Context, ids []int) error {
	return s.command(ctx, JSON{"name": "EpisodeSearch", "episodeIds": ids})
}

// MonitorSeasons marks more seasons of a show Sonarr already has as wanted
// (Sonarr then monitors their episodes too) and searches for them: the
// seasons for which monitor says true and that were not monitored yet.
// newly is the seasons it changed; none means Sonarr had them all wanted
// already, and nothing is sent.
func (s *Sonarr) MonitorSeasons(ctx context.Context, series JSON, monitor func(season int) bool) (newly []int, err error) {
	id, _ := num(series, "id")
	for _, season := range list(series["seasons"]) {
		n, _ := num(season, "seasonNumber")
		if on, _ := season["monitored"].(bool); !on && monitor(int(n)) {
			season["monitored"] = true
			newly = append(newly, int(n))
		}
	}
	wasOn, _ := series["monitored"].(bool)
	if len(newly) == 0 && wasOn {
		return nil, nil
	}
	series["monitored"] = true
	if _, err := s.call(ctx, http.MethodPut, fmt.Sprintf("/series/%d", int(id)), nil, series, nil); err != nil {
		return nil, err
	}
	for _, n := range newly {
		if err := s.command(ctx, JSON{"name": "SeasonSearch", "seriesId": int(id), "seasonNumber": n}); err != nil {
			return newly, err
		}
	}
	return newly, nil
}

// Queue is every download Sonarr has running or waiting.
func (s *Sonarr) Queue(ctx context.Context) ([]QueueItem, error) {
	return s.queue(ctx, url.Values{"includeUnknownSeriesItems": {"false"}, "includeSeries": {"false"}, "includeEpisode": {"false"}})
}

// QueueFor is the downloads of one show (Sonarr's series id): the title
// page's live progress, without reading the whole queue.
func (s *Sonarr) QueueFor(ctx context.Context, seriesID int) ([]QueueItem, error) {
	var out []QueueItem
	return out, s.get(ctx, "/queue/details", url.Values{"seriesId": {strconv.Itoa(seriesID)}, "includeSeries": {"false"}, "includeEpisode": {"false"}}, &out)
}

// HistorySince is Sonarr's history from since on (imports, deletions,
// grabs ...), without the shows' and episodes' records.
func (s *Sonarr) HistorySince(ctx context.Context, since time.Time) ([]HistoryEvent, error) {
	return s.historySince(ctx, since, url.Values{"includeSeries": {"false"}, "includeEpisode": {"false"}})
}

// RootFolders and QualityProfiles are Sonarr's, for `admin arr check`.
func (s *Sonarr) RootFolders(ctx context.Context) ([]RootFolder, error) { return s.rootFolders(ctx) }
func (s *Sonarr) QualityProfiles(ctx context.Context) ([]QualityProfile, error) {
	return s.qualityProfiles(ctx)
}

// Settings are the root folder and quality profile this install adds with.
func (s *Sonarr) Settings() (rootFolder string, qualityProfile int) {
	return s.rootFolder, s.qualityProfile
}
