package clients

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Radarr is the films half of requests: a requested film is added to it
// (with this install's root folder and quality profile) and searched for,
// and its files and queue say how far each film is (internal/arr).
type Radarr struct {
	arrAPI
	rootFolder     string
	qualityProfile int
}

// RadarrMovie is the part of Radarr's movie resource Movie Night reads.
type RadarrMovie struct {
	ID        int    `json:"id"`
	TMDBID    int    `json:"tmdbId"`
	Title     string `json:"title"`
	HasFile   bool   `json:"hasFile"`
	Monitored bool   `json:"monitored"`
}

// NewRadarr makes the client; base "" means Radarr is not set up.
func NewRadarr(c *http.Client, base, apiKey, rootFolder string, qualityProfile int) *Radarr {
	return &Radarr{arrAPI: newArrAPI("Radarr", c, base, apiKey), rootFolder: rootFolder, qualityProfile: qualityProfile}
}

// Enabled reports whether Radarr is set up.
func (r *Radarr) Enabled() bool { return r.enabled() }

// Movies is every film Radarr has: one call, the whole list (Radarr's
// /movie is not paged). Read by the shared status map every few minutes,
// never per page view.
func (r *Radarr) Movies(ctx context.Context) ([]RadarrMovie, error) {
	var out []RadarrMovie
	return out, r.get(ctx, "/movie", nil, &out)
}

// MovieByTMDB is Radarr's film with this TMDB id, as its raw resource (a
// change is sent back whole: Radarr's PUT replaces the movie); nil when
// Radarr doesn't have it.
func (r *Radarr) MovieByTMDB(ctx context.Context, tmdbID int) (JSON, error) {
	var out []JSON
	if err := r.get(ctx, "/movie", url.Values{"tmdbId": {strconv.Itoa(tmdbID)}}, &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out[0], nil
}

// AddMovie adds a film by TMDB id, monitored, in the configured root
// folder and quality profile, and has Radarr search for it at once. The
// body starts from Radarr's own lookup of the id (title, year, images),
// as Radarr's web page does; Radarr refuses a bare id.
func (r *Radarr) AddMovie(ctx context.Context, tmdbID int) (JSON, error) {
	var movie JSON
	found, err := r.call(ctx, http.MethodGet, "/movie/lookup/tmdb", url.Values{"tmdbId": {strconv.Itoa(tmdbID)}}, nil, &movie)
	if err != nil {
		return nil, err
	}
	if !found || movie == nil {
		return nil, &ArrError{Service: r.name, Status: http.StatusNotFound, Msg: fmt.Sprintf("doesn't know the film with TMDB id %d", tmdbID)}
	}
	movie["qualityProfileId"] = r.qualityProfile
	movie["rootFolderPath"] = r.rootFolder
	movie["monitored"] = true
	// "released": Radarr waits for a real release rather than grabbing a
	// cinema recording the day the film is announced.
	movie["minimumAvailability"] = "released"
	movie["addOptions"] = JSON{"searchForMovie": true, "monitor": "movieOnly"}
	var out JSON
	if _, err := r.call(ctx, http.MethodPost, "/movie", nil, movie, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Monitor marks a film Radarr already has (but had stopped watching for)
// as wanted again and searches for it now.
func (r *Radarr) Monitor(ctx context.Context, movie JSON) error {
	id, _ := num(movie, "id")
	movie["monitored"] = true
	if _, err := r.call(ctx, http.MethodPut, fmt.Sprintf("/movie/%d", int(id)), nil, movie, nil); err != nil {
		return err
	}
	return r.command(ctx, JSON{"name": "MoviesSearch", "movieIds": []int{int(id)}})
}

// Queue is every download Radarr has running or waiting.
func (r *Radarr) Queue(ctx context.Context) ([]QueueItem, error) {
	return r.queue(ctx, url.Values{"includeUnknownMovieItems": {"false"}, "includeMovie": {"false"}})
}

// QueueFor is the downloads of one film (Radarr's movie id): the title
// page's live progress, without reading the whole queue.
func (r *Radarr) QueueFor(ctx context.Context, movieID int) ([]QueueItem, error) {
	var out []QueueItem
	return out, r.get(ctx, "/queue/details", url.Values{"movieId": {strconv.Itoa(movieID)}, "includeMovie": {"false"}}, &out)
}

// HistorySince is Radarr's history from since on (imports, deletions,
// grabs ...), without the films' records.
func (r *Radarr) HistorySince(ctx context.Context, since time.Time) ([]HistoryEvent, error) {
	return r.historySince(ctx, since, url.Values{"includeMovie": {"false"}})
}

// RootFolders and QualityProfiles are Radarr's, for `admin arr check`.
func (r *Radarr) RootFolders(ctx context.Context) ([]RootFolder, error) { return r.rootFolders(ctx) }
func (r *Radarr) QualityProfiles(ctx context.Context) ([]QualityProfile, error) {
	return r.qualityProfiles(ctx)
}

// Settings are the root folder and quality profile this install adds with.
func (r *Radarr) Settings() (rootFolder string, qualityProfile int) {
	return r.rootFolder, r.qualityProfile
}
