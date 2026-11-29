package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Radarr and Sonarr speak the same v3 API dialect (Sonarr 4 still serves
// /api/v3): an X-Api-Key header, JSON both ways, a paged /queue, /command
// for searches, and errors as {"message"} or a list of validation failures.
// arrAPI is that shared part; Radarr (radarr.go) and Sonarr (sonarr.go) add
// their own resources on top.
//
// DRY_RUN is not handled here: the one place a request is sent from
// (rw.Deps.Request) stops before calling either when it is on, so these
// clients never have to fake an answer.
type arrAPI struct {
	name   string // "Radarr" or "Sonarr", for messages
	http   *http.Client
	base   string // ".../api/v3", or "" when the service is not set up
	apiKey string
}

// ArrError is Radarr or Sonarr refusing or failing, with its own message.
// Status is theirs (a 400 for a validation failure), or 502 when they did
// not answer.
type ArrError struct {
	Service string
	Status  int
	Msg     string
}

func (e *ArrError) Error() string { return e.Service + ": " + e.Msg }

func newArrAPI(name string, c *http.Client, base, apiKey string) arrAPI {
	a := arrAPI{name: name, http: c, apiKey: apiKey}
	if base != "" {
		a.base = strings.TrimRight(base, "/") + "/api/v3"
	}
	return a
}

func (a *arrAPI) enabled() bool { return a.base != "" && a.apiKey != "" }

// call sends one request and decodes a 2xx answer into out (nil: ignore
// the body). found is false for a 404, which is not an error: "no such
// movie" is an answer.
func (a *arrAPI) call(ctx context.Context, method, path string, q url.Values, body, out any) (found bool, err error) {
	if !a.enabled() {
		return false, &ArrError{Service: a.name, Status: http.StatusServiceUnavailable, Msg: "isn't set up on this install"}
	}
	u := a.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return false, err
		}
		rd = bytes.NewReader(raw)
	}
	var req *http.Request
	if rd != nil {
		req, err = http.NewRequest(method, u, rd)
	} else {
		req, err = http.NewRequest(method, u, nil)
	}
	if err != nil {
		return false, err
	}
	req.Header.Set("X-Api-Key", a.apiKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := do(ctx, a.http, req, 0, maxBody)
	if err != nil {
		return false, &ArrError{Service: a.name, Status: http.StatusBadGateway, Msg: "didn't answer (" + err.Error() + ")"}
	}
	if resp.Status == http.StatusNotFound {
		return false, nil
	}
	if resp.Status >= 400 {
		return false, &ArrError{Service: a.name, Status: resp.Status, Msg: arrMessage(resp)}
	}
	if out != nil {
		if err := decode(resp.Body, out); err != nil {
			return false, &ArrError{Service: a.name, Status: http.StatusBadGateway, Msg: "answer wasn't the JSON expected (" + err.Error() + ")"}
		}
	}
	return true, nil
}

// get is call for a read that must find something: a 404 is an error.
func (a *arrAPI) get(ctx context.Context, path string, q url.Values, out any) error {
	found, err := a.call(ctx, http.MethodGet, path, q, nil, out)
	if err == nil && !found {
		return &ArrError{Service: a.name, Status: http.StatusBadGateway, Msg: path + " wasn't found (is this the v3 API?)"}
	}
	return err
}

// arrMessage is the error text: {"message": ...}, or the first validation
// failure of a list ([{"propertyName", "errorMessage"}]), or the body cut
// short.
func arrMessage(r *response) string {
	var m struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(r.Body, &m) == nil && m.Message != "" {
		return clip([]byte(m.Message), 300)
	}
	var v []struct {
		PropertyName string `json:"propertyName"`
		ErrorMessage string `json:"errorMessage"`
	}
	if json.Unmarshal(r.Body, &v) == nil && len(v) > 0 && v[0].ErrorMessage != "" {
		return clip([]byte(v[0].ErrorMessage), 300)
	}
	if len(r.Body) == 0 {
		return "answered " + strconv.Itoa(r.Status)
	}
	return clip(r.Body, 300)
}

// QueueItem is one download in Radarr's or Sonarr's queue: MovieID for
// Radarr, SeriesID, EpisodeID and SeasonNumber for Sonarr. Sizeleft is
// spelt as they spell it.
type QueueItem struct {
	MovieID                 int     `json:"movieId"`
	SeriesID                int     `json:"seriesId"`
	EpisodeID               int     `json:"episodeId"`
	SeasonNumber            int     `json:"seasonNumber"`
	Size                    float64 `json:"size"`
	Sizeleft                float64 `json:"sizeleft"`
	EstimatedCompletionTime string  `json:"estimatedCompletionTime"`
	Status                  string  `json:"status"`
}

// queuePage is the paged /queue answer.
type queuePage struct {
	TotalRecords int         `json:"totalRecords"`
	Records      []QueueItem `json:"records"`
}

// queuePageSize is how many downloads one /queue call reads. A household's
// queue is a few dozen at most, so one call is the norm.
const queuePageSize = 250

// queue reads the whole queue, page by page. extra are the service's own
// parameters (which linked records to leave out of the answer).
func (a *arrAPI) queue(ctx context.Context, extra url.Values) ([]QueueItem, error) {
	var out []QueueItem
	for page := 1; ; page++ {
		q := url.Values{"page": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(queuePageSize)}}
		for k, v := range extra {
			q[k] = v
		}
		var p queuePage
		if err := a.get(ctx, "/queue", q, &p); err != nil {
			return nil, err
		}
		out = append(out, p.Records...)
		if len(p.Records) == 0 || len(out) >= p.TotalRecords {
			return out, nil
		}
	}
}

// HistoryEvent is one entry of Radarr's or Sonarr's history: when it
// happened and what it was. The event types Movie Night acts on are the
// ones that change which files a title has ("downloadFolderImported",
// "movieFileDeleted", ...; package arrimports lists them). The ids are
// theirs, handed out in order.
type HistoryEvent struct {
	ID        int       `json:"id"`
	Date      time.Time `json:"date"`
	EventType string    `json:"eventType"`
}

// historySince is every history event at or after since, oldest first
// (/history/since: not paged, and without the title's whole record, so
// a minute's worth of events is a few hundred bytes).
func (a *arrAPI) historySince(ctx context.Context, since time.Time, extra url.Values) ([]HistoryEvent, error) {
	q := url.Values{"date": {since.UTC().Format(time.RFC3339Nano)}}
	for k, v := range extra {
		q[k] = v
	}
	var out []HistoryEvent
	return out, a.get(ctx, "/history/since", q, &out)
}

// RootFolder and QualityProfile are what `admin arr check` lists, so the
// person setting Movie Night up can pick the folder and the profile id.
type RootFolder struct {
	ID         int     `json:"id"`
	Path       string  `json:"path"`
	Accessible bool    `json:"accessible"`
	FreeSpace  float64 `json:"freeSpace"`
}

type QualityProfile struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func (a *arrAPI) rootFolders(ctx context.Context) ([]RootFolder, error) {
	var out []RootFolder
	return out, a.get(ctx, "/rootfolder", nil, &out)
}

func (a *arrAPI) qualityProfiles(ctx context.Context) ([]QualityProfile, error) {
	var out []QualityProfile
	return out, a.get(ctx, "/qualityprofile", nil, &out)
}

// command starts one of their commands (MoviesSearch, SeasonSearch, ...).
func (a *arrAPI) command(ctx context.Context, body JSON) error {
	_, err := a.call(ctx, http.MethodPost, "/command", nil, body, nil)
	return err
}
