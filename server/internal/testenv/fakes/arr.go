package fakes

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Radarr and Sonarr (their v3 API; Sonarr 4 serves it too)
// ---------------------------------------------------------------------------
//
// Both fakes keep what they are told: a film or show added is listed after,
// a season monitored stays monitored. The shapes are the real ones (the
// fields Movie Night reads and the ones it must send back whole on a PUT),
// and they refuse what the real ones refuse: a wrong API key (401), a body
// without a quality profile or root folder, a title added twice (400 with
// a validation failure).
//
// Downloads are the test's to drive: Download puts a title in the queue
// part way, Finish gives it its files. Both are written to the history as
// the real ones write them (a grab, then one import per file), and
// History adds any other event (a file deleted, renamed). A test of the whole flow in a
// browser can't reach the fake, so DownloadAfterSearch starts a download
// whenever a search runs and FinishAfter completes it that long after.

// ArrKey is the API key both fakes accept.
const ArrKey = "test-arr-key"

// ArrFake is what the two share: the key check, the queue, the commands
// and how downloads go.
type ArrFake struct {
	*Server
	mu       sync.Mutex
	nextID   int
	queue    []*download
	Commands []JSON // POST /command bodies, in order
	history  []JSON
	// DownloadAfterSearch: a search starts a download at 40 %, which shows
	// in the queue QueueAfter later (as a real grab does, once an indexer
	// answered) and FinishAfter later (0: never by itself) is complete.
	DownloadAfterSearch bool
	QueueAfter          time.Duration
	FinishAfter         time.Duration
	now                 func() time.Time
}

type download struct {
	id     int // the movie's or series' id
	season int // Sonarr: the season downloading
	// Sonarr: the single episodes downloading (EpisodeSearch); none is
	// the whole season.
	episodes []int
	size     float64
	left     float64
	started  time.Time
	finished func()
}

func (a *ArrFake) authorised(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("X-Api-Key") != ArrKey {
		w.WriteHeader(http.StatusUnauthorized)
		return false
	}
	return true
}

// tick completes the downloads FinishAfter says are done. Called with mu
// held, at the start of every call: the fake has no clock of its own.
func (a *ArrFake) tick() {
	if a.FinishAfter <= 0 {
		return
	}
	kept := a.queue[:0]
	for _, d := range a.queue {
		if a.now().Sub(d.started) >= a.FinishAfter {
			d.finished()
			continue
		}
		kept = append(kept, d)
	}
	a.queue = kept
}

// History records an event (its eventType as they spell it:
// "downloadFolderImported", "movieFileDeleted", ...) now.
func (a *ArrFake) History(eventType string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.record(eventType)
}

// record adds a history event, with mu held. Their ids are handed out in
// order, and their dates are their clock's, with sub-second digits.
func (a *ArrFake) record(eventType string) {
	a.history = append(a.history, JSON{"id": len(a.history) + 1, "eventType": eventType,
		"date": a.now().UTC().Format(time.RFC3339Nano), "sourceTitle": "Some.Release.1080p", "data": JSON{}})
}

// historySince answers /history/since: every event at or after date (they
// compare with >=), oldest first; a missing or unreadable date is their 400.
func (a *ArrFake) historySince(w http.ResponseWriter, r *http.Request) {
	since, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("date"))
	if err != nil {
		refuse(w, "date", "'date' must be a date")
		return
	}
	out := []JSON{}
	for _, e := range a.history {
		at, _ := time.Parse(time.RFC3339Nano, e["date"].(string))
		if !at.Before(since) {
			out = append(out, e)
		}
	}
	Reply(w, out)
}

func (a *ArrFake) queueRecords(keep func(*download) bool, record func(*download) JSON) []JSON {
	out := []JSON{}
	for i, d := range a.queue {
		if !keep(d) || a.now().Sub(d.started) < a.QueueAfter {
			continue
		}
		rec := record(d)
		rec["id"] = 1000 + i
		rec["size"], rec["sizeleft"] = d.size, d.left
		rec["status"], rec["trackedDownloadState"], rec["trackedDownloadStatus"] = "downloading", "downloading", "ok"
		rec["estimatedCompletionTime"] = d.started.Add(time.Hour).UTC().Format("2006-01-02T15:04:05Z")
		rec["protocol"], rec["downloadClient"] = "torrent", "qBittorrent"
		out = append(out, rec)
	}
	return out
}

// queuePage answers /queue as both do: paged, with the total.
func queuePage(w http.ResponseWriter, r *http.Request, records []JSON) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 10
	}
	start := min(len(records), (page-1)*size)
	end := min(len(records), start+size)
	Reply(w, JSON{"page": page, "pageSize": size, "sortKey": "timeleft", "sortDirection": "ascending",
		"totalRecords": len(records), "records": records[start:end]})
}

func (a *ArrFake) start(id, season int, finished func()) {
	a.record("grabbed")
	a.queue = append(a.queue, &download{id: id, season: season, size: 1000, left: 600, started: a.now(), finished: finished})
}

func (a *ArrFake) command(w http.ResponseWriter, r *http.Request) (JSON, bool) {
	var body JSON
	if json.NewDecoder(r.Body).Decode(&body) != nil || body["name"] == nil {
		refuse(w, "Name", "Unknown command")
		return nil, false
	}
	a.Commands = append(a.Commands, body)
	w.WriteHeader(http.StatusCreated)
	a.nextID++
	Reply(w, JSON{"id": a.nextID, "name": body["name"], "status": "queued", "body": body})
	return body, true
}

// refuse is their validation failure: 400 with a list.
func refuse(w http.ResponseWriter, property, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode([]JSON{{"propertyName": property, "errorMessage": msg, "severity": "error"}})
}

func rootFolders() []JSON {
	return []JSON{{"id": 1, "path": "/data/media/movies", "accessible": true, "freeSpace": 4e12},
		{"id": 2, "path": "/data/media/tv", "accessible": true, "freeSpace": 4e12}}
}

func qualityProfiles() []JSON {
	return []JSON{{"id": 1, "name": "Any"}, {"id": 4, "name": "HD-1080p"}}
}

// sentBody reads a POST or PUT body and checks what both require.
func sentBody(w http.ResponseWriter, r *http.Request) (JSON, bool) {
	var body JSON
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		refuse(w, "", "The request body isn't JSON")
		return nil, false
	}
	if p, _ := body["qualityProfileId"].(float64); p < 1 {
		refuse(w, "QualityProfileId", "'Quality Profile Id' must be greater than '0'.")
		return nil, false
	}
	if f, _ := body["rootFolderPath"].(string); f == "" && r.Method == http.MethodPost {
		refuse(w, "RootFolderPath", "'Root Folder Path' must not be empty.")
		return nil, false
	}
	return body, true
}

func pathID(p, prefix string) (int, bool) {
	rest, ok := strings.CutPrefix(p, prefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.Atoi(rest)
	return id, err == nil
}

// ---- Radarr ----

// Radarr is the fake Radarr. Movies are its library, keyed by TMDB id.
type Radarr struct {
	ArrFake
	Movies map[int]JSON
	// OnImport, when set, is told the TMDB id of each film whose download
	// finishes by itself (FinishAfter): the browser tests' server has the
	// fake Jellyfin list it then, as a real Jellyfin watching its folders
	// picks up the file Radarr moved in.
	OnImport func(tmdbID int)
}

// NewRadarr starts it, with nothing in its library.
func NewRadarr(t testing.TB) *Radarr {
	r := &Radarr{Movies: map[int]JSON{}}
	r.now = time.Now
	r.Server = newServer(t, func(_ *Server, w http.ResponseWriter, req *http.Request) { r.route(w, req) })
	return r
}

// radarrLookup is Radarr's lookup of a TMDB id: the film as it would add
// it, with no id yet.
func radarrLookup(tmdbID int) JSON {
	return JSON{"title": fmt.Sprintf("Movie %d", tmdbID), "tmdbId": tmdbID, "year": 2000, "titleSlug": fmt.Sprintf("movie-%d", tmdbID),
		"images": []JSON{}, "hasFile": false, "monitored": false, "minimumAvailability": "announced", "isAvailable": true,
		"qualityProfileId": 0, "status": "released", "genres": []string{"Comedy"}, "added": "0001-01-01T00:00:00Z"}
}

// Have puts a film in the library: with its file, or wanted and missing.
func (r *Radarr) Have(tmdbID int, hasFile, monitored bool) JSON {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.have(tmdbID, hasFile, monitored)
}

func (r *Radarr) have(tmdbID int, hasFile, monitored bool) JSON {
	m := radarrLookup(tmdbID)
	r.nextID++
	m["id"], m["hasFile"], m["monitored"] = r.nextID, hasFile, monitored
	m["qualityProfileId"], m["rootFolderPath"], m["path"] = 1, "/data/media/movies", fmt.Sprintf("/data/media/movies/Movie %d (2000)", tmdbID)
	r.Movies[tmdbID] = m
	return m
}

// Forget takes a film out of the library.
func (r *Radarr) Forget(tmdbID int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.Movies, tmdbID)
}

// Movie is the library's film with this TMDB id (a copy), nil when none.
func (r *Radarr) Movie(tmdbID int) JSON {
	r.mu.Lock()
	defer r.mu.Unlock()
	if m := r.Movies[tmdbID]; m != nil {
		return copyJSON(m)
	}
	return nil
}

// Download puts the film in the queue, 40 % done.
func (r *Radarr) Download(tmdbID int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.startMovie(r.Movies[tmdbID])
}

// Finish gives the film its file and takes it out of the queue.
func (r *Radarr) Finish(tmdbID int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.Movies[tmdbID]
	m["hasFile"] = true
	r.record("downloadFolderImported")
	id := m["id"]
	kept := r.queue[:0]
	for _, d := range r.queue {
		if d.id != id {
			kept = append(kept, d)
		}
	}
	r.queue = kept
}

func (r *Radarr) startMovie(m JSON) {
	id, _ := m["id"].(int)
	r.start(id, 0, func() {
		m["hasFile"] = true
		r.record("downloadFolderImported")
		if r.OnImport != nil {
			r.OnImport(toInt(m["tmdbId"]))
		}
	})
}

func (r *Radarr) byID(id int) JSON {
	for _, m := range r.Movies {
		if m["id"] == id {
			return m
		}
	}
	return nil
}

func (r *Radarr) route(w http.ResponseWriter, req *http.Request) {
	if !r.authorised(w, req) {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tick()
	p := strings.TrimPrefix(req.URL.Path, "/api/v3")
	q := req.URL.Query()
	switch {
	case p == "/movie" && req.Method == http.MethodGet:
		out := []JSON{}
		if s := q.Get("tmdbId"); s != "" {
			id, _ := strconv.Atoi(s)
			if m := r.Movies[id]; m != nil {
				out = append(out, m)
			}
		} else {
			for _, m := range r.Movies {
				out = append(out, m)
			}
			sort.Slice(out, func(i, j int) bool { return out[i]["id"].(int) < out[j]["id"].(int) })
		}
		Reply(w, out)
	case p == "/movie/lookup/tmdb":
		id, _ := strconv.Atoi(q.Get("tmdbId"))
		if id <= 0 || id >= NoSuchTitle {
			notFound(w)
			return
		}
		Reply(w, radarrLookup(id))
	case p == "/movie" && req.Method == http.MethodPost:
		body, ok := sentBody(w, req)
		if !ok {
			return
		}
		tmdb, _ := body["tmdbId"].(float64)
		if r.Movies[int(tmdb)] != nil {
			refuse(w, "TmdbId", "This movie has already been added")
			return
		}
		r.nextID++
		body["id"], body["hasFile"] = r.nextID, false
		r.Movies[int(tmdb)] = body
		if opts, _ := body["addOptions"].(map[string]any); opts["searchForMovie"] == true && r.DownloadAfterSearch {
			r.startMovie(body)
		}
		w.WriteHeader(http.StatusCreated)
		Reply(w, body)
	case strings.HasPrefix(p, "/movie/") && req.Method == http.MethodPut:
		id, _ := pathID(p, "/movie/")
		have := r.byID(id)
		if have == nil {
			notFound(w)
			return
		}
		body, ok := sentBody(w, req)
		if !ok {
			return
		}
		for k, v := range body {
			if k != "id" {
				have[k] = v
			}
		}
		w.WriteHeader(http.StatusAccepted)
		Reply(w, have)
	case p == "/command" && req.Method == http.MethodPost:
		body, ok := r.command(w, req)
		if ok && body["name"] == "MoviesSearch" && r.DownloadAfterSearch {
			for _, x := range body["movieIds"].([]any) {
				if m := r.byID(int(x.(float64))); m != nil {
					r.startMovie(m)
				}
			}
		}
	case p == "/history/since":
		r.historySince(w, req)
	case p == "/queue":
		queuePage(w, req, r.records(func(*download) bool { return true }))
	case p == "/queue/details":
		id, _ := strconv.Atoi(q.Get("movieId"))
		Reply(w, r.records(func(d *download) bool { return d.id == id }))
	case p == "/rootfolder":
		Reply(w, rootFolders())
	case p == "/qualityprofile":
		Reply(w, qualityProfiles())
	default:
		notFound(w)
	}
}

func (r *Radarr) records(keep func(*download) bool) []JSON {
	return r.queueRecords(keep, func(d *download) JSON {
		return JSON{"movieId": d.id, "title": fmt.Sprintf("Movie.%d.2000.1080p.WEB-DL", d.id)}
	})
}

// ---- Sonarr ----

// TVDBOf is the TheTVDB id the fake TMDB gives a show (external_ids), and
// the one the fake Sonarr knows it by.
func TVDBOf(tmdbID int) int { return 100000 + tmdbID }

// Sonarr is the fake Sonarr. Series are its library, keyed by TVDB id;
// every show has specials (season 0) and seasons 1 to 3 of 10 aired
// episodes, as the fake TMDB's shows do. Each episode has its own
// monitored flag and file, as Sonarr's do: a season monitored (on adding,
// or by a PUT of the series) monitors its episodes, PUT /episode/monitor
// monitors single ones, and the seasons' counts are worked out from them.
type Sonarr struct {
	ArrFake
	Series map[int]JSON
	// eps is each series' episodes, by (season, episode).
	eps map[int]map[[2]int]*sonarrEp
	// RefreshReads: a show just added lists no episodes for this many
	// reads of /episode, as a real Sonarr lists none until its refresh
	// after the add is done.
	RefreshReads int
	refreshing   map[int]int // series id -> reads left before it lists
}

// sonarrEp is one episode's state.
type sonarrEp struct {
	monitored, hasFile bool
}

// episodeID is the fake's id of an episode: unique, and readable in a test.
func episodeID(seriesID, season, episode int) int { return seriesID*10000 + season*100 + episode }

// NewSonarr starts it, with nothing in its library.
func NewSonarr(t testing.TB) *Sonarr {
	s := &Sonarr{Series: map[int]JSON{}, eps: map[int]map[[2]int]*sonarrEp{}, refreshing: map[int]int{}}
	s.now = time.Now
	s.Server = newServer(t, func(_ *Server, w http.ResponseWriter, req *http.Request) { s.route(w, req) })
	return s
}

// sonarrLookup is Sonarr's lookup of a TVDB id: no id, every season
// unmonitored, no statistics.
func sonarrLookup(tvdbID int) JSON {
	tmdb := tvdbID - 100000
	var seasons []any
	for n := 0; n <= 3; n++ {
		seasons = append(seasons, JSON{"seasonNumber": n, "monitored": false})
	}
	return JSON{"title": fmt.Sprintf("Show %d", tmdb), "tvdbId": tvdbID, "tmdbId": tmdb, "year": 2011, "seriesType": "standard",
		"titleSlug": fmt.Sprintf("show-%d", tmdb), "images": []JSON{}, "seasons": seasons, "monitored": false, "status": "ended",
		"qualityProfileId": 0, "seasonFolder": false, "added": "0001-01-01T00:00:00Z"}
}

// listEpisodes makes a series' episodes, each monitored as its season is.
func (s *Sonarr) listEpisodes(sr JSON) {
	id := idOf(sr)
	eps := map[[2]int]*sonarrEp{}
	for _, x := range sr["seasons"].([]any) {
		season := x.(map[string]any)
		n := toInt(season["seasonNumber"])
		for e := 1; e <= 10; e++ {
			eps[[2]int{n, e}] = &sonarrEp{monitored: season["monitored"] == true}
		}
	}
	s.eps[id] = eps
}

// Have puts a show in the library with these seasons monitored and these
// seasons' files all there.
func (s *Sonarr) Have(tmdbID int, monitored, withFiles []int) JSON {
	s.mu.Lock()
	defer s.mu.Unlock()
	sr := sonarrLookup(TVDBOf(tmdbID))
	s.nextID++
	sr["id"], sr["monitored"], sr["qualityProfileId"], sr["rootFolderPath"] = s.nextID, true, 1, "/data/media/tv"
	on := map[int]bool{}
	for _, n := range monitored {
		on[n] = true
	}
	for _, x := range sr["seasons"].([]any) {
		season := x.(JSON)
		season["monitored"] = on[season["seasonNumber"].(int)]
	}
	s.listEpisodes(sr)
	// Files it had before: no imports in its history.
	for _, n := range withFiles {
		for k, e := range s.eps[s.nextID] {
			if k[0] == n {
				e.hasFile = true
			}
		}
	}
	s.Series[TVDBOf(tmdbID)] = sr
	return sr
}

// HaveEpisodes marks single episodes of a show the library has: wanted
// (monitored) and, with files, there. Each is [season, episode].
func (s *Sonarr) HaveEpisodes(tmdbID int, monitored, files bool, eps ...[2]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := idOf(s.Series[TVDBOf(tmdbID)])
	for _, k := range eps {
		e := s.eps[id][k]
		e.monitored, e.hasFile = e.monitored || monitored, e.hasFile || files
	}
}

// Episode is one episode's state: monitored, and with its file. Both false
// for an episode or show the fake doesn't have.
func (s *Sonarr) Episode(tmdbID, season, episode int) (monitored, hasFile bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sr := s.Series[TVDBOf(tmdbID)]
	if sr == nil {
		return false, false
	}
	if e := s.eps[idOf(sr)][[2]int{season, episode}]; e != nil {
		return e.monitored, e.hasFile
	}
	return false, false
}

// Show is the library's show with this TMDB id (a copy, with Sonarr's
// counts), nil when none.
func (s *Sonarr) Show(tmdbID int) JSON {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sr := s.Series[TVDBOf(tmdbID)]; sr != nil {
		return copyJSON(s.withStats(sr))
	}
	return nil
}

// Download puts a season of the show in the queue, 40 % done.
func (s *Sonarr) Download(tmdbID, season int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.startSeason(s.Series[TVDBOf(tmdbID)], season, nil)
}

// Finish gives a season all its files and takes it out of the queue.
func (s *Sonarr) Finish(tmdbID, season int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sr := s.Series[TVDBOf(tmdbID)]
	id := idOf(sr)
	s.giveFiles(id, season, nil)
	kept := s.queue[:0]
	for _, d := range s.queue {
		if d.id != id || d.season != season {
			kept = append(kept, d)
		}
	}
	s.queue = kept
}

// giveFiles gives these episodes of a season (none: all of them) their
// files, recording one import each, as Sonarr does for a season pack.
func (s *Sonarr) giveFiles(id, season int, episodes []int) {
	n := 0
	for k, e := range s.eps[id] {
		if k[0] == season && (len(episodes) == 0 || slices.Contains(episodes, k[1])) && !e.hasFile {
			e.hasFile = true
			n++
		}
	}
	s.imported(n)
}

func idOf(m JSON) int {
	switch v := m["id"].(type) {
	case int:
		return v
	case float64:
		return int(v)
	}
	return 0
}

func (s *Sonarr) startSeason(sr JSON, season int, episodes []int) {
	id := idOf(sr)
	s.start(id, season, func() { s.giveFiles(id, season, episodes) })
	s.queue[len(s.queue)-1].episodes = episodes
}

// imported records n episodes imported, one event each.
func (s *Sonarr) imported(n int) {
	for range n {
		s.record("downloadFolderImported")
	}
}

// withStats is the series with Sonarr's counts, from its episodes (all
// aired): episodeCount counts the monitored ones and those with files.
func (s *Sonarr) withStats(sr JSON) JSON {
	id := idOf(sr)
	totalFiles, totalWanted := 0, 0
	for _, x := range sr["seasons"].([]any) {
		season := x.(map[string]any)
		n := toInt(season["seasonNumber"])
		files, wanted := 0, 0
		for k, e := range s.eps[id] {
			if k[0] != n {
				continue
			}
			if e.hasFile {
				files++
			}
			if e.hasFile || e.monitored {
				wanted++
			}
		}
		season["statistics"] = JSON{"episodeFileCount": files, "episodeCount": wanted, "totalEpisodeCount": 10,
			"sizeOnDisk": files * 1e9, "percentOfEpisodes": pct(files, wanted)}
		totalFiles, totalWanted = totalFiles+files, totalWanted+wanted
	}
	sr["statistics"] = JSON{"seasonCount": 3, "episodeFileCount": totalFiles, "episodeCount": totalWanted,
		"totalEpisodeCount": 40, "percentOfEpisodes": pct(totalFiles, totalWanted)}
	return sr
}

func pct(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}

func toInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case float64:
		return int(n)
	}
	return 0
}

func (s *Sonarr) byID(id int) JSON {
	for _, sr := range s.Series {
		if idOf(sr) == id {
			return sr
		}
	}
	return nil
}

// episodeList answers /episode: a series' episodes (one season's with
// seasonNumber), ordered, as Sonarr's resource. An unknown series is its
// 404; one just added lists none while it "refreshes" (RefreshReads).
func (s *Sonarr) episodeList(w http.ResponseWriter, q url.Values) {
	id, _ := strconv.Atoi(q.Get("seriesId"))
	if s.byID(id) == nil {
		notFound(w)
		return
	}
	if s.refreshing[id] > 0 {
		s.refreshing[id]--
		Reply(w, []JSON{})
		return
	}
	only, one := -1, q.Get("seasonNumber") != ""
	if one {
		only, _ = strconv.Atoi(q.Get("seasonNumber"))
	}
	keys := make([][2]int, 0, len(s.eps[id]))
	for k := range s.eps[id] {
		if !one || k[0] == only {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i][0] != keys[j][0] {
			return keys[i][0] < keys[j][0]
		}
		return keys[i][1] < keys[j][1]
	})
	out := make([]JSON, len(keys))
	for i, k := range keys {
		e := s.eps[id][k]
		out[i] = JSON{"id": episodeID(id, k[0], k[1]), "seriesId": id, "seasonNumber": k[0], "episodeNumber": k[1],
			"title": fmt.Sprintf("Episode %d", k[1]), "airDate": "2011-04-17", "hasFile": e.hasFile, "monitored": e.monitored}
	}
	Reply(w, out)
}

// episodeByID is the series id and key of a fake episode id.
func (s *Sonarr) episodeByID(epID int) (int, [2]int, *sonarrEp) {
	id, k := epID/10000, [2]int{epID % 10000 / 100, epID % 100}
	return id, k, s.eps[id][k]
}

// monitorEpisodes answers PUT /episode/monitor.
func (s *Sonarr) monitorEpisodes(w http.ResponseWriter, req *http.Request) {
	var body struct {
		EpisodeIDs []int `json:"episodeIds"`
		Monitored  bool  `json:"monitored"`
	}
	if json.NewDecoder(req.Body).Decode(&body) != nil || len(body.EpisodeIDs) == 0 {
		refuse(w, "EpisodeIds", "'Episode Ids' must not be empty.")
		return
	}
	for _, epID := range body.EpisodeIDs {
		if _, _, e := s.episodeByID(epID); e != nil {
			e.monitored = body.Monitored
		}
	}
	w.WriteHeader(http.StatusAccepted)
	Reply(w, []JSON{})
}

// seasonsChanged sets the episodes of each season whose monitored flag a
// PUT changed to match, as Sonarr does.
func (s *Sonarr) seasonsChanged(id int, before, after []any) {
	was := map[int]bool{}
	for _, x := range before {
		season := x.(map[string]any)
		was[toInt(season["seasonNumber"])] = season["monitored"] == true
	}
	for _, x := range after {
		season := x.(map[string]any)
		n, on := toInt(season["seasonNumber"]), season["monitored"] == true
		if on == was[n] {
			continue
		}
		for k, e := range s.eps[id] {
			if k[0] == n {
				e.monitored = on
			}
		}
	}
}

func (s *Sonarr) route(w http.ResponseWriter, req *http.Request) {
	if !s.authorised(w, req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tick()
	p := strings.TrimPrefix(req.URL.Path, "/api/v3")
	q := req.URL.Query()
	switch {
	case p == "/series" && req.Method == http.MethodGet:
		out := []JSON{}
		if v := q.Get("tvdbId"); v != "" {
			id, _ := strconv.Atoi(v)
			if sr := s.Series[id]; sr != nil {
				out = append(out, s.withStats(sr))
			}
		} else {
			for _, sr := range s.Series {
				out = append(out, s.withStats(sr))
			}
			sort.Slice(out, func(i, j int) bool { return idOf(out[i]) < idOf(out[j]) })
		}
		Reply(w, out)
	case strings.HasPrefix(p, "/series/") && p != "/series/lookup" && req.Method == http.MethodGet:
		id, _ := pathID(p, "/series/")
		sr := s.byID(id)
		if sr == nil {
			notFound(w)
			return
		}
		Reply(w, s.withStats(sr))
	case p == "/series/lookup":
		term := q.Get("term")
		id, err := strconv.Atoi(strings.TrimPrefix(term, "tvdb:"))
		if !strings.HasPrefix(term, "tvdb:") || err != nil {
			Reply(w, []JSON{})
			return
		}
		Reply(w, []JSON{sonarrLookup(id)})
	case p == "/series" && req.Method == http.MethodPost:
		body, ok := sentBody(w, req)
		if !ok {
			return
		}
		tvdb := toInt(body["tvdbId"])
		if s.Series[tvdb] != nil {
			refuse(w, "TvdbId", "This series has already been added")
			return
		}
		s.nextID++
		body["id"] = s.nextID
		opts, _ := body["addOptions"].(map[string]any)
		if opts["monitor"] == "none" {
			// Sonarr's "none": nothing of the show is wanted.
			for _, x := range body["seasons"].([]any) {
				x.(map[string]any)["monitored"] = false
			}
		}
		s.listEpisodes(body)
		s.refreshing[s.nextID] = s.RefreshReads
		s.Series[tvdb] = body
		if opts["searchForMissingEpisodes"] == true && s.DownloadAfterSearch {
			for _, x := range body["seasons"].([]any) {
				if season := x.(map[string]any); season["monitored"] == true {
					s.startSeason(body, toInt(season["seasonNumber"]), nil)
				}
			}
		}
		w.WriteHeader(http.StatusCreated)
		Reply(w, s.withStats(body))
	case strings.HasPrefix(p, "/series/") && req.Method == http.MethodPut:
		id, _ := pathID(p, "/series/")
		have := s.byID(id)
		if have == nil {
			notFound(w)
			return
		}
		body, ok := sentBody(w, req)
		if !ok {
			return
		}
		before, _ := copyJSON(JSON{"s": have["seasons"]})["s"].([]any)
		for k, v := range body {
			if k != "id" && k != "statistics" {
				have[k] = v
			}
		}
		s.seasonsChanged(id, before, have["seasons"].([]any))
		w.WriteHeader(http.StatusAccepted)
		Reply(w, s.withStats(have))
	case p == "/episode" && req.Method == http.MethodGet:
		s.episodeList(w, q)
	case p == "/episode/monitor" && req.Method == http.MethodPut:
		s.monitorEpisodes(w, req)
	case p == "/command" && req.Method == http.MethodPost:
		body, ok := s.command(w, req)
		if !ok || !s.DownloadAfterSearch {
			return
		}
		switch body["name"] {
		case "SeasonSearch":
			if sr := s.byID(toInt(body["seriesId"])); sr != nil {
				s.startSeason(sr, toInt(body["seasonNumber"]), nil)
			}
		case "EpisodeSearch":
			// One download per season the episodes are in.
			bySeason := map[int][]int{}
			series := 0
			for _, x := range body["episodeIds"].([]any) {
				id, k, e := s.episodeByID(toInt(x))
				if e != nil {
					series = id
					bySeason[k[0]] = append(bySeason[k[0]], k[1])
				}
			}
			if sr := s.byID(series); sr != nil {
				for n, eps := range bySeason {
					s.startSeason(sr, n, eps)
				}
			}
		}
	case p == "/history/since":
		s.historySince(w, req)
	case p == "/queue":
		queuePage(w, req, s.records(func(*download) bool { return true }))
	case p == "/queue/details":
		id, _ := strconv.Atoi(q.Get("seriesId"))
		Reply(w, s.records(func(d *download) bool { return d.id == id }))
	case p == "/rootfolder":
		Reply(w, rootFolders())
	case p == "/qualityprofile":
		Reply(w, qualityProfiles())
	default:
		notFound(w)
	}
}

// records is the queue as Sonarr lists it: one record per episode
// downloading (a season pack is ten).
func (s *Sonarr) records(keep func(*download) bool) []JSON {
	var out []JSON
	for _, rec := range s.queueRecords(keep, func(d *download) JSON {
		return JSON{"seriesId": d.id, "seasonNumber": d.season, "episodes": d.episodes,
			"title": fmt.Sprintf("Show.S%02d.1080p.WEB-DL", d.season)}
	}) {
		eps, _ := rec["episodes"].([]int)
		delete(rec, "episodes")
		if len(eps) == 0 {
			for e := 1; e <= 10; e++ {
				eps = append(eps, e)
			}
		}
		for _, e := range eps {
			r := maps.Clone(rec)
			r["episodeId"] = episodeID(toInt(rec["seriesId"]), toInt(rec["seasonNumber"]), e)
			out = append(out, r)
		}
	}
	if out == nil {
		out = []JSON{}
	}
	return out
}

// copyJSON is a deep copy through JSON (numbers come back as float64, as
// a client would read them).
func copyJSON(m JSON) JSON {
	raw, _ := json.Marshal(m)
	var out JSON
	_ = json.Unmarshal(raw, &out)
	return out
}
