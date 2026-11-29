// Package seerrimport copies Seerr's request history into Movie Night's
// own (the requests table, migration 0028), once, while Seerr still runs:
// `admin import seerr-requests`. Requests went to Seerr until Movie Night
// sent them to Radarr and Sonarr itself; without this the Requests page
// would forget everything asked for before.
//
// It reads Seerr's API (GET /api/v1/request, every page), never its
// database file. Who asked is mapped from Seerr's user id to the profile
// that had it (seerr_user_map, kept by migration 0028 from the ids Movie
// Night remembered), or by an explicit -map seerrID=username. A request by
// a Seerr user mapped neither way is not imported, and the report says how
// many and whose, so nothing is attributed to someone by guess.
//
// Running it again adds nothing twice: a request is matched on Seerr's id
// (requests.seerr_request_id). A request Movie Night made through Seerr
// already has its row; that row keeps the profile it names (more exact
// than Seerr's user, which was the account's for a profile with no
// Jellyfin of its own) and takes Seerr's seasons, status and time.
//
// This package and the command go once the import has run, with the
// migration that drops seerr_user_map.
package seerrimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"movienight/server/internal/store"
)

// pageSize is how many requests one Seerr call reads.
const pageSize = 100

// callTimeout bounds one call to Seerr.
const callTimeout = 30 * time.Second

// Options are the command's.
type Options struct {
	URL    string // Seerr's address, e.g. http://seerr:5055
	APIKey string
	// Map names the profile for a Seerr user id seerr_user_map lacks (or
	// overrides it): username or profile name as `admin user list` shows.
	Map map[int]string
	// DryRun reads and maps everything and writes nothing.
	DryRun bool
}

// Report is what the import did.
type Report struct {
	Read      int         // requests Seerr listed
	Added     int         // new rows
	Updated   int         // rows made here before, now with Seerr's details
	NoTitle   int         // requests without a TMDB id
	Waiting   int         // still waiting for approval in Seerr: never sent, not imported
	Unmapped  map[int]int // Seerr user id -> requests not imported (no profile for them)
	UserNames map[int]string
}

// request is the part of Seerr's request resource read here.
type request struct {
	ID        int    `json:"id"`
	Status    int    `json:"status"` // 1 waiting for approval, 2 approved, 3 declined, 4 failed, 5 completed
	CreatedAt string `json:"createdAt"`
	Type      string `json:"type"` // "movie" or "tv"
	Media     struct {
		TMDBID    int    `json:"tmdbId"`
		MediaType string `json:"mediaType"`
	} `json:"media"`
	Seasons []struct {
		SeasonNumber int `json:"seasonNumber"`
	} `json:"seasons"`
	RequestedBy struct {
		ID          int    `json:"id"`
		DisplayName string `json:"displayName"`
	} `json:"requestedBy"`
}

// statusOf is a Seerr request status as a requests row's ("" for one not
// imported: waiting for approval was never sent anywhere).
func statusOf(seerr int) string {
	switch seerr {
	case 2, 5:
		return "requested"
	case 3:
		return "declined"
	case 4:
		return "failed"
	}
	return ""
}

// Run imports everything, in one transaction: all or nothing.
func Run(ctx context.Context, pool *pgxpool.Pool, hc *http.Client, o Options) (Report, error) {
	rep := Report{Unmapped: map[int]int{}, UserNames: map[int]string{}}
	reqs, err := readAll(ctx, hc, o)
	if err != nil {
		return rep, err
	}
	rep.Read = len(reqs)
	tx, err := pool.Begin(ctx)
	if err != nil {
		return rep, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	q := store.New(tx)
	users, err := mapping(ctx, q, o.Map)
	if err != nil {
		return rep, err
	}
	// Oldest first, so ids follow the order they were asked in.
	sort.SliceStable(reqs, func(i, j int) bool { return reqs[i].CreatedAt < reqs[j].CreatedAt })
	for _, r := range reqs {
		media := r.Media.MediaType
		if media == "" {
			media = r.Type
		}
		status := statusOf(r.Status)
		switch {
		case r.Media.TMDBID <= 0 || (media != "movie" && media != "tv"):
			rep.NoTitle++
			continue
		case status == "":
			rep.Waiting++
			continue
		}
		uid, ok := users[r.RequestedBy.ID]
		if !ok {
			rep.Unmapped[r.RequestedBy.ID]++
			rep.UserNames[r.RequestedBy.ID] = r.RequestedBy.DisplayName
			continue
		}
		at, err := time.Parse(time.RFC3339, r.CreatedAt)
		if err != nil {
			return rep, fmt.Errorf("Seerr request %d: createdAt %q isn't a time", r.ID, r.CreatedAt)
		}
		seasons := make([]int32, 0, len(r.Seasons))
		for _, s := range r.Seasons {
			seasons = append(seasons, int32(s.SeasonNumber))
		}
		id := int32(r.ID)
		inserted, err := q.ImportSeerrRequest(ctx, store.ImportSeerrRequestParams{UserID: uid, MediaType: media,
			TmdbID: int32(r.Media.TMDBID), Seasons: seasons, Status: status, SeerrRequestID: &id, CreatedAt: at})
		if err != nil {
			return rep, fmt.Errorf("Seerr request %d: %w", r.ID, err)
		}
		if inserted {
			rep.Added++
		} else {
			rep.Updated++
		}
	}
	if o.DryRun {
		return rep, nil // the deferred rollback undoes it all
	}
	return rep, tx.Commit(ctx)
}

// mapping is Seerr user id -> users.id: seerr_user_map, then -map over it.
func mapping(ctx context.Context, q *store.Queries, explicit map[int]string) (map[int]int32, error) {
	rows, err := q.SeerrUserMap(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int]int32, len(rows)+len(explicit))
	for _, r := range rows {
		out[int(r.SeerrUserID)] = r.UserID
	}
	for seerrID, name := range explicit {
		u, err := q.GetUserByUsername(ctx, name)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("-map %d=%s: no user or profile %q (admin user list shows them)", seerrID, name, name)
		}
		if err != nil {
			return nil, err
		}
		out[seerrID] = u.ID
	}
	return out, nil
}

// readAll reads every request Seerr lists, page by page.
func readAll(ctx context.Context, hc *http.Client, o Options) ([]request, error) {
	base := strings.TrimRight(o.URL, "/") + "/api/v1/request"
	var out []request
	for skip := 0; ; {
		q := url.Values{"take": {strconv.Itoa(pageSize)}, "skip": {strconv.Itoa(skip)}, "filter": {"all"}, "sort": {"added"}}
		var page struct {
			PageInfo struct {
				Results int `json:"results"`
			} `json:"pageInfo"`
			Results []request `json:"results"`
		}
		if err := get(ctx, hc, base+"?"+q.Encode(), o.APIKey, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Results...)
		skip += len(page.Results)
		if len(page.Results) == 0 || skip >= page.PageInfo.Results {
			return out, nil
		}
	}
}

func get(ctx context.Context, hc *http.Client, u, key string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", key)
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("Seerr didn't answer: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Seerr answered %d: %.200s", resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("Seerr's answer wasn't the JSON expected: %w", err)
	}
	return nil
}

// Write prints the report for the person running the command.
func (r Report) Write(w io.Writer, dryRun bool) {
	verb := "imported"
	if dryRun {
		verb = "would be imported (-dry: nothing written)"
	}
	fmt.Fprintf(w, "Seerr listed %d requests: %d new and %d already here %s.\n", r.Read, r.Added, r.Updated, verb)
	if r.Waiting > 0 {
		fmt.Fprintf(w, "%d were still waiting for approval in Seerr and never sent: not imported. Request them again.\n", r.Waiting)
	}
	if r.NoTitle > 0 {
		fmt.Fprintf(w, "%d had no TMDB id: not imported.\n", r.NoTitle)
	}
	ids := make([]int, 0, len(r.Unmapped))
	for id := range r.Unmapped {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		fmt.Fprintf(w, "Seerr user %d (%s): %d requests not imported, no profile known for them. Run again with -map %d=USERNAME.\n",
			id, r.UserNames[id], r.Unmapped[id], id)
	}
}
