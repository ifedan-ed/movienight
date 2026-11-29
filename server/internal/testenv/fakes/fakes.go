// Package fakes stands in for TMDB, Radarr, Sonarr, Meilisearch, MDBList,
// Jellyfin and the AI model over real HTTP, so tests run the real clients (package
// clients) against canned answers and never reach the internet. Titles are made up from their
// ids: movie 603 is "Movie 603", show 1399 has 3 seasons of 10 episodes.
//
// Every fake records the calls it got (Calls, Count) and lets a test
// replace any answer (Override), e.g. to make TMDB fail.
package fakes

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// JSON is a canned answer.
type JSON = map[string]any

// Server is one fake service.
type Server struct {
	*httptest.Server
	mu        sync.Mutex
	calls     []string
	overrides map[string]http.HandlerFunc
	route     func(w http.ResponseWriter, r *http.Request)
}

func newServer(t testing.TB, route func(s *Server, w http.ResponseWriter, r *http.Request)) *Server {
	s := &Server{overrides: map[string]http.HandlerFunc{}}
	s.route = func(w http.ResponseWriter, r *http.Request) { route(s, w, r) }
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := r.Method + " " + r.URL.Path
		s.mu.Lock()
		s.calls = append(s.calls, call+"?"+r.URL.RawQuery)
		h := s.overrides[call]
		if h == nil {
			h = s.overrides[r.URL.Path]
		}
		s.mu.Unlock()
		if h != nil {
			h(w, r)
			return
		}
		s.route(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

// Override answers "METHOD /path" (or "/path" for any method) with h
// instead of the canned answer.
func (s *Server) Override(pattern string, h http.HandlerFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.overrides[pattern] = h
}

// Fail makes pattern answer status with an empty body.
func (s *Server) Fail(pattern string, status int) {
	s.Override(pattern, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
}

// Calls is every call so far ("GET /path?query").
func (s *Server) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

// Count is how many calls' "METHOD /path" start with prefix.
func (s *Server) Count(prefix string) int {
	n := 0
	for _, c := range s.Calls() {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// Reset forgets the calls so far.
func (s *Server) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = nil
}

// Reply writes v as JSON.
func Reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func notFound(w http.ResponseWriter) { w.WriteHeader(http.StatusNotFound) }

// ---------------------------------------------------------------------------
// TMDB
// ---------------------------------------------------------------------------

// Movie and Show are TMDB results made up from an id.
func Movie(id int) JSON {
	return JSON{"id": id, "media_type": "movie", "title": fmt.Sprintf("Movie %d", id), "original_title": fmt.Sprintf("Movie %d", id),
		"release_date": "2000-01-01", "poster_path": fmt.Sprintf("/p%d.jpg", id), "backdrop_path": fmt.Sprintf("/b%d.jpg", id),
		"overview": fmt.Sprintf("About movie %d.", id), "genre_ids": []int{35}, "vote_average": 7.0, "vote_count": 100}
}

func Show(id int) JSON {
	return JSON{"id": id, "media_type": "tv", "name": fmt.Sprintf("Show %d", id), "original_name": fmt.Sprintf("Show %d", id),
		"first_air_date": "2011-04-17", "poster_path": fmt.Sprintf("/p%d.jpg", id), "backdrop_path": fmt.Sprintf("/b%d.jpg", id),
		"overview": fmt.Sprintf("About show %d.", id), "genre_ids": []int{18}, "vote_average": 8.0, "vote_count": 100}
}

func make_(media string, id int) JSON {
	if media == "tv" {
		return Show(id)
	}
	return Movie(id)
}

// NoSuchTitle: ids from here up are titles TMDB does not know (404).
const NoSuchTitle = 9_000_000

// TMDB is the fake TMDB; the client's base URL is its URL.
type TMDB struct{ *Server }

// NewTMDB starts it.
func NewTMDB(t testing.TB) *TMDB {
	return &TMDB{newServer(t, tmdbRoute)}
}

func page(r *http.Request) int {
	p, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if p < 1 {
		p = 1
	}
	return p
}

// tmdbPage is 20 made-up titles per page: ids 100+20·page onwards.
func tmdbPage(media string, p int) []JSON {
	out := make([]JSON, 0, 20)
	for i := 100 + p*20; i < 120+p*20; i++ {
		out = append(out, make_(media, i))
	}
	return out
}

func basic(media string, id int) JSON {
	b := make_(media, id)
	b["genres"] = []JSON{{"id": 35, "name": "Comedy"}}
	b["runtime"] = 100
	delete(b, "genre_ids")
	return b
}

// Cert is a made-up title's certification, the same every time, so tests
// of kid profiles have titles of every kind: ids divisible by 4 are for
// everyone (G, TV-Y), other even ids for 8 and up (PG, TV-PG), odd ids for
// adults (R, TV-MA: movie 603 and show 1399, the library's two).
func Cert(media string, id int) string {
	movie, tv := "R", "TV-MA"
	switch {
	case id%4 == 0:
		movie, tv = "G", "TV-Y"
	case id%2 == 0:
		movie, tv = "PG", "TV-PG"
	}
	if media == "tv" {
		return tv
	}
	return movie
}

// withCerts adds the certifications as TMDB appends them.
func withCerts(d JSON, media string, id int) JSON {
	if media == "tv" {
		d["content_ratings"] = JSON{"results": []JSON{{"iso_3166_1": "US", "rating": Cert(media, id)}}}
	} else {
		d["release_dates"] = JSON{"results": []JSON{{"iso_3166_1": "US", "release_dates": []JSON{{"certification": Cert(media, id)}}}}}
	}
	return d
}

func details(media string, id int) JSON {
	d := basic(media, id)
	d["credits"] = JSON{"cast": []JSON{{"id": 1, "name": "Actor One", "character": "Lead"}},
		"crew": []JSON{{"job": "Director", "name": "Dee Rector"}}}
	d["videos"] = JSON{"results": []JSON{{"site": "YouTube", "key": "abc", "type": "Trailer", "official": true}}}
	d["watch/providers"] = JSON{"results": JSON{"US": JSON{"link": "https://x",
		"flatrate": []JSON{{"provider_id": 8, "provider_name": "Netflix", "logo_path": "/n.png"}}}}}
	withCerts(d, media, id)
	if media == "tv" {
		var seasons []JSON
		for n := 1; n <= 3; n++ {
			seasons = append(seasons, JSON{"season_number": n, "name": fmt.Sprintf("Season %d", n), "episode_count": 10,
				"air_date": fmt.Sprintf("201%d-04-17", n), "poster_path": nil})
		}
		d["seasons"] = seasons
		d["number_of_seasons"], d["number_of_episodes"], d["status"] = 3, 30, "Ended"
		d["created_by"] = []JSON{{"name": "Cree Ator"}}
		// Sonarr finds shows by TheTVDB id (the fake Sonarr knows these).
		d["external_ids"] = JSON{"tvdb_id": TVDBOf(id)}
		d["last_episode_to_air"] = JSON{"season_number": 3, "episode_number": 10, "name": "Finale", "air_date": "2013-06-09"}
	}
	return d
}

// Season is a made-up season: 10 episodes, all aired.
func Season(number int) JSON {
	var eps []JSON
	for e := 1; e <= 10; e++ {
		eps = append(eps, JSON{"episode_number": e, "name": fmt.Sprintf("Episode %d", e),
			"air_date": fmt.Sprintf("201%d-05-%02d", number, e), "still_path": nil, "runtime": 55, "vote_average": 8.0})
	}
	return JSON{"name": fmt.Sprintf("Season %d", number), "air_date": fmt.Sprintf("201%d-04-17", number), "poster_path": nil, "episodes": eps}
}

// SetShow makes show id's details and seasons on this fake (in place of
// the made-up 3 seasons of 10): seasons[i] is season i+1, one air date per
// episode ("2026-11-20"; "" for an episode listed without a date yet).
// Episode N is named "Episode N" with the still "/st<id>-<season>-<N>.jpg".
func (t *TMDB) SetShow(id int, status string, seasons ...[]string) {
	d := details("tv", id)
	var list []JSON
	for i, eps := range seasons {
		list = append(list, JSON{"season_number": i + 1, "name": fmt.Sprintf("Season %d", i+1), "episode_count": len(eps)})
	}
	d["seasons"], d["status"], d["number_of_seasons"] = list, status, len(seasons)
	delete(d, "last_episode_to_air")
	t.Override(fmt.Sprintf("GET /tv/%d", id), func(w http.ResponseWriter, _ *http.Request) { Reply(w, d) })
	for i, dates := range seasons {
		var eps []JSON
		for e, date := range dates {
			ep := JSON{"episode_number": e + 1, "name": fmt.Sprintf("Episode %d", e+1),
				"still_path": fmt.Sprintf("/st%d-%d-%d.jpg", id, i+1, e+1), "air_date": nil}
			if date != "" {
				ep["air_date"] = date
			}
			eps = append(eps, ep)
		}
		season := JSON{"name": fmt.Sprintf("Season %d", i+1), "episodes": eps}
		t.Override(fmt.Sprintf("GET /tv/%d/season/%d", id, i+1), func(w http.ResponseWriter, _ *http.Request) { Reply(w, season) })
	}
}

func tmdbRoute(_ *Server, w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	q := r.URL.Query()
	switch {
	case len(parts) == 4 && parts[0] == "t" && parts[1] == "p":
		// TMDB's pictures (image.tmdb.org/t/p/<size>/<file>): the client's
		// base is URL + "/t/p" (ImagesURL).
		picture(w, parts[2], parts[3])
	case len(parts) == 2 && (parts[0] == "movie" || parts[0] == "tv") && isNum(parts[1]):
		id, _ := strconv.Atoi(parts[1])
		if id >= NoSuchTitle {
			notFound(w)
			return
		}
		if strings.Contains(q.Get("append_to_response"), "credits") {
			Reply(w, details(parts[0], id))
			return
		}
		b := basic(parts[0], id)
		if ap := q.Get("append_to_response"); strings.Contains(ap, "release_dates") || strings.Contains(ap, "content_ratings") {
			withCerts(b, parts[0], id)
		}
		Reply(w, b)
	case len(parts) == 4 && parts[0] == "tv" && parts[2] == "season":
		n, _ := strconv.Atoi(parts[3])
		Reply(w, Season(n))
	case len(parts) == 3 && parts[2] == "recommendations":
		id, _ := strconv.Atoi(parts[1])
		var out []JSON
		if page(r) == 1 {
			for i := id + 1; i < id+6; i++ {
				out = append(out, make_(parts[0], i))
			}
		}
		Reply(w, JSON{"results": out, "total_pages": 1})
	case len(parts) == 3 && parts[2] == "similar":
		Reply(w, JSON{"results": []JSON{}, "total_pages": 0})
	case parts[0] == "discover" || parts[0] == "trending":
		media := parts[1]
		if media == "all" {
			media = "movie"
		}
		Reply(w, JSON{"results": tmdbPage(media, page(r)), "total_pages": 500})
	case parts[0] == "search" && parts[1] == "multi":
		var out []JSON
		if page(r) == 1 {
			out = []JSON{Movie(777), {"id": 5, "media_type": "person", "name": "Some Person", "profile_path": nil}}
		}
		Reply(w, JSON{"results": out, "total_pages": 1})
	case parts[0] == "search" && (parts[1] == "movie" || parts[1] == "tv"):
		query := q.Get("query")
		n := 2000
		for _, ch := range query {
			n += int(ch)
		}
		n = n%1000 + 2000
		m := Movie(n)
		m["title"] = query
		year := q.Get("year")
		if year == "" {
			year = "2001"
		}
		m["release_date"] = year + "-01-01"
		Reply(w, JSON{"results": []JSON{m}})
	case parts[0] == "collection":
		Reply(w, JSON{"parts": []JSON{Movie(603), Movie(604)}})
	case parts[0] == "person":
		id, _ := strconv.Atoi(parts[1])
		Reply(w, JSON{"id": id, "name": "Some Person", "biography": "", "combined_credits": JSON{"cast": []JSON{Movie(603)}, "crew": []JSON{}}})
	default:
		notFound(w)
	}
}

func isNum(s string) bool { _, err := strconv.Atoi(s); return err == nil }

// ImagesURL is the fake TMDB's picture address, as clients.TMDBImagesURL.
func (t *TMDB) ImagesURL() string { return t.URL + "/t/p" }

// NoPicture starts the file names TMDB has no picture for (404).
const NoPicture = "missing"

// picture is a made-up picture of the size asked for: a JPEG (or a PNG
// for .png) in one colour worked out from the name, so each title's
// pictures differ in a screenshot. Posters ("/p603.jpg") are 2:3,
// backdrops and stills 16:9, "h632" is 632 high.
func picture(w http.ResponseWriter, size, name string) {
	if strings.HasPrefix(name, NoPicture) {
		notFound(w)
		return
	}
	n, err := strconv.Atoi(size[1:])
	if err != nil || n < 1 || n > 2000 {
		notFound(w)
		return
	}
	width, height := n, n*3/2
	switch {
	case size[0] == 'h':
		width, height = n*2/3, n
	case !strings.HasPrefix(name, "p"):
		height = n * 9 / 16
	}
	sum := 0
	for _, ch := range name {
		sum = sum*31 + int(ch)
	}
	fill := color.RGBA{R: uint8(60 + sum%150), G: uint8(60 + (sum/7)%150), B: uint8(60 + (sum/49)%150), A: 255}
	im := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(im, im.Bounds(), &image.Uniform{C: fill}, image.Point{}, draw.Src)
	if strings.HasSuffix(name, ".png") {
		w.Header().Set("Content-Type", "image/png")
		_ = png.Encode(w, im)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	_ = jpeg.Encode(w, im, &jpeg.Options{Quality: 70})
}

// ---------------------------------------------------------------------------
// Meilisearch
// ---------------------------------------------------------------------------

// Meili is the fake Meilisearch. The library index answers movie 603 with
// a weak score; the catalog index answers whatever Catalog holds. A search
// by keywords only (no "hybrid") finds only the hits whose title holds the
// query, as Meilisearch's own would.
type Meili struct {
	*Server
	mu       sync.Mutex
	Catalog  []JSON
	Queries  []string // catalog searches, in order
	Keywords []string // searches by keywords only (either index), in order
	Fetches  []int    // the offsets of the catalog's document pages read, in order
}

// NewMeili starts it.
func NewMeili(t testing.TB) *Meili {
	m := &Meili{}
	m.Server = newServer(t, func(_ *Server, w http.ResponseWriter, r *http.Request) { m.route(w, r) })
	return m
}

func (m *Meili) route(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) == 4 && parts[0] == "indexes" && parts[1] == "catalog" && parts[2] == "documents" && parts[3] == "fetch" {
		// A page of the catalog's documents, as Meilisearch lists them.
		var body struct {
			Offset int `json:"offset"`
			Limit  int `json:"limit"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		m.mu.Lock()
		m.Fetches = append(m.Fetches, body.Offset)
		docs := m.Catalog
		m.mu.Unlock()
		page := []JSON{}
		if body.Offset < len(docs) {
			page = docs[body.Offset:min(body.Offset+body.Limit, len(docs))]
		}
		Reply(w, JSON{"results": page, "offset": body.Offset, "limit": body.Limit, "total": len(docs)})
		return
	}
	if len(parts) == 3 && parts[0] == "indexes" && parts[2] == "search" {
		var body struct {
			Q      string          `json:"q"`
			Limit  int             `json:"limit"`
			Filter string          `json:"filter"`
			Hybrid json.RawMessage `json:"hybrid"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		media := strings.TrimPrefix(body.Filter, "media_type = ")
		keywords := body.Hybrid == nil
		found := func(d JSON) bool {
			title, _ := d["title"].(string)
			return !keywords || strings.Contains(strings.ToLower(title), strings.ToLower(body.Q))
		}
		if keywords {
			m.mu.Lock()
			m.Keywords = append(m.Keywords, body.Q)
			m.mu.Unlock()
		}
		if parts[1] == "catalog" {
			m.mu.Lock()
			m.Queries = append(m.Queries, body.Q)
			var hits []JSON
			for _, d := range m.Catalog {
				if (media == "" || d["media_type"] == media) && found(d) {
					hits = append(hits, d)
				}
			}
			m.mu.Unlock()
			if body.Limit < len(hits) {
				hits = hits[:body.Limit]
			}
			Reply(w, JSON{"hits": hits})
			return
		}
		hits := []JSON{}
		if lib := (JSON{"id": strings.Repeat("a", 32), "tmdb_id": 603, "media_type": "movie", "title": "Movie 603", "_rankingScore": 0.62}); found(lib) {
			hits = append(hits, lib)
		}
		Reply(w, JSON{"hits": hits})
		return
	}
	Reply(w, JSON{"taskUid": 1})
}

// ---------------------------------------------------------------------------
// MDBList
// ---------------------------------------------------------------------------

// MDBList is the fake MDBList: one top list (2194, "Latest TV Shows") of
// show 1399 and movie 603, and scores for any title below NoSuchTitle (a
// title from there up is one MDBList has no entry for: 404 alone, left
// out of a batch).
//
// It keeps a daily allowance as MDBList does: every answer but /user's
// carries X-RateLimit-Limit, -Remaining and -Reset (unless NoHeaders), each
// title lookup spends one request (a batch one, or one per title with
// BatchCostsPerTitle), and with none left it refuses with 429 and
// Retry-After. /user states the allowance in its body and spends nothing.
type MDBList struct {
	*Server
	mu sync.Mutex
	// Limit, Remaining and ResetAt are the allowance; a test may set them
	// (SetAllowance) to start a day or to spend it.
	Limit, Remaining   int
	ResetAt            time.Time
	BatchCostsPerTitle bool
	NoHeaders          bool
	// Batches is the TMDB ids of each batch lookup, in order ("movie" or
	// "show" first).
	Batches [][]string
}

// NewMDBList starts it with 1,000 requests a day, the free plan's, all left.
func NewMDBList(t testing.TB) *MDBList {
	m := &MDBList{Limit: 1000, Remaining: 1000, ResetAt: time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)}
	m.Server = newServer(t, func(_ *Server, w http.ResponseWriter, r *http.Request) { m.route(w, r) })
	return m
}

// SetAllowance sets the allowance left and when it starts again.
func (m *MDBList) SetAllowance(limit, remaining int, reset time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Limit, m.Remaining, m.ResetAt = limit, remaining, reset
}

// Left is the requests left today.
func (m *MDBList) Left() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Remaining
}

// BatchesSoFar is a copy of Batches.
func (m *MDBList) BatchesSoFar() [][]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([][]string(nil), m.Batches...)
}

// TopList is the raw list MDBList sends.
var TopList = JSON{"id": 2194, "name": "Latest TV Shows", "slug": "latest-tv-shows", "user_name": "gary", "description": "",
	"mediatype": "show", "items": 2, "likes": 10, "dynamic": true}

// MDBListInfo is MDBList's info for one title, as its lookups send it.
func MDBListInfo(kind string, id int) JSON {
	return JSON{"score": 82, "type": kind, "ids": JSON{"tmdb": id, "trakt": 481}, "ratings": []JSON{
		{"source": "imdb", "value": 8.7, "votes": 100}, {"source": "tomatoes", "value": 83, "url": "/m/x"},
		{"source": "trakt", "value": 87, "votes": 60}}}
}

// spend takes cost requests from the allowance; false (with the 429
// written) when there aren't that many left.
func (m *MDBList) spend(w http.ResponseWriter, cost int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Remaining < cost {
		m.headers(w)
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(time.Until(m.ResetAt).Seconds()))))
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error": "Daily API limit exceeded!"}`))
		return false
	}
	m.Remaining -= cost
	m.headers(w)
	return true
}

func (m *MDBList) headers(w http.ResponseWriter) {
	if m.NoHeaders {
		return
	}
	w.Header().Set("X-RateLimit-Limit", strconv.Itoa(m.Limit))
	w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(m.Remaining))
	w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(m.ResetAt.Unix(), 10))
}

func (m *MDBList) route(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.URL.Path == "/user":
		m.mu.Lock()
		body := JSON{"plan": "Free", "rate_limit": m.Limit, "rate_limit_remaining": m.Remaining, "rate_limit_reset": m.ResetAt.Unix()}
		m.mu.Unlock()
		Reply(w, body)
	case r.URL.Path == "/lists/top", r.URL.Path == "/lists/search":
		Reply(w, []JSON{TopList})
	case len(parts) == 3 && parts[0] == "lists" && parts[2] == "items":
		Reply(w, []JSON{
			{"ids": JSON{"tmdb": 1399}, "mediatype": "show", "title": "Show 1399", "release_year": 2011},
			{"ids": JSON{"tmdb": 603}, "mediatype": "movie", "title": "Movie 603", "release_year": 2000},
		})
	case parts[0] == "lists":
		Reply(w, []JSON{TopList})
	case len(parts) == 2 && parts[0] == "tmdb" && r.Method == http.MethodPost:
		// The batch lookup: {"ids": ["603", ...]}, at most 200.
		var body struct {
			IDs []string `json:"ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.IDs) == 0 || len(body.IDs) > 200 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		cost := 1
		if m.BatchCostsPerTitle {
			cost = len(body.IDs)
		}
		if !m.spend(w, cost) {
			return
		}
		m.mu.Lock()
		m.Batches = append(m.Batches, append([]string{parts[1]}, body.IDs...))
		m.mu.Unlock()
		out := []JSON{}
		for _, raw := range body.IDs {
			if id, err := strconv.Atoi(raw); err == nil && id < NoSuchTitle {
				out = append(out, MDBListInfo(parts[1], id))
			}
		}
		Reply(w, out)
	case len(parts) == 3 && parts[0] == "tmdb":
		if !m.spend(w, 1) {
			return
		}
		id, _ := strconv.Atoi(parts[2])
		if id >= NoSuchTitle {
			notFound(w)
			return
		}
		Reply(w, MDBListInfo(parts[1], id))
	case r.URL.Path == "/search/any":
		Reply(w, JSON{"search": []JSON{{"ids": JSON{"tmdbid": 22705}, "type": "movie", "title": "Cheeky", "year": 2000}}})
	default:
		notFound(w)
	}
}

// ---------------------------------------------------------------------------
// Jellyfin
// ---------------------------------------------------------------------------

// Jellyfin is the fake Jellyfin: a library of movie 603 ("a"×32) and show
// 1399 ("b"×32) whose seasons have 10 episodes each (SetEpisodes changes
// that, as a download landing would); nothing to resume. The library
// listing (the library sync's read) lists both, with the series'
// DateLastMediaAdded and RecursiveItemCount following SetEpisodes.
//
// Quick Connect hands out one Jellyfin account per code asked for (as a
// real server does when different people approve their codes): the first is
// "alice-jf" ("f"×32), the next ones jf-user-2, -3 ... Two people
// connecting in one run (the browser tests' WebKit, then Chromium) so get
// two accounts instead of colliding on one, which Movie Night rightly
// refuses ("already connected to someone else"). Every code reads 123456.
type Jellyfin struct {
	*Server
	mu      sync.Mutex
	Resume  []JSON
	NextUp  []JSON
	QCReady bool
	qcUsers map[string]JSON // Quick Connect secret -> the account it signs in
	// MediaDir is the browser tests' clip (jellyfin_play.go); "" serves
	// no media.
	MediaDir     string
	playSessions int
	// seasons is the episodes of show 1399 in the library per season (nil:
	// 10 in every season); mediaAdded when SetEpisodes last changed them.
	seasons    map[int]int
	mediaAdded time.Time
	showGone   bool            // RemoveShow: the listing has the films only
	films      []int           // AddFilm: more films in the listing
	items      map[string]JSON // SetItem: an item's own answer
}

// SetItem makes one item's read (/Users/{id}/Items/{item}) answer item
// instead of the stock film, so a test can give it its own media streams.
func (j *Jellyfin) SetItem(id string, item JSON) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.items == nil {
		j.items = map[string]JSON{}
	}
	j.items[id] = item
}

// AddFilm puts a film (by TMDB id) in the library listing, as if a file of
// it had just landed in Jellyfin's folders. Its item id is "f" and the id.
func (j *Jellyfin) AddFilm(tmdbID int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.films = append(j.films, tmdbID)
}

// RemoveShow takes show 1399 out of the library listing.
func (j *Jellyfin) RemoveShow() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.showGone = true
}

// SetEpisodes makes season of show 1399 hold episodes 1 to n in the
// library (other seasons then hold none until set), as if they had just
// been added.
func (j *Jellyfin) SetEpisodes(season, n int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.seasons == nil {
		j.seasons = map[int]int{}
	}
	j.seasons[season] = n
	j.mediaAdded = time.Now().UTC()
}

// episodesIn is how many episodes season has (under j.mu).
func (j *Jellyfin) episodesIn(season int) int {
	if j.seasons == nil {
		return 10
	}
	return j.seasons[season]
}

// libraryItems is the library listing: the film and the series.
func (j *Jellyfin) libraryItems() []JSON {
	count, added := 0, time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	for _, n := range j.seasons {
		count += n
	}
	if j.seasons == nil {
		count = 30 // three seasons of 10
	}
	if !j.mediaAdded.IsZero() {
		added = j.mediaAdded
	}
	film := JSON{"Id": strings.Repeat("a", 32), "Type": "Movie", "Name": "Movie 603", "ProductionYear": 2000,
		"ProviderIds": JSON{"Tmdb": "603"}, "DateCreated": "2026-09-01T00:00:00Z"}
	out := []JSON{film}
	for _, id := range j.films {
		item := fmt.Sprintf("f%d", id)
		out = append(out, JSON{"Id": item + strings.Repeat("0", 32-len(item)), "Type": "Movie", "Name": fmt.Sprintf("Movie %d", id),
			"ProductionYear": 2000, "ProviderIds": JSON{"Tmdb": strconv.Itoa(id)}, "DateCreated": time.Now().UTC().Format(time.RFC3339)})
	}
	if j.showGone {
		return out
	}
	return append(out, JSON{"Id": strings.Repeat("b", 32), "Type": "Series", "Name": "Show 1399", "ProductionYear": 2011,
		"ProviderIds": JSON{"Tmdb": "1399"}, "DateCreated": "2026-09-02T00:00:00Z",
		"DateLastMediaAdded": added.Format(time.RFC3339Nano), "RecursiveItemCount": count})
}

// NewJellyfin starts it.
func NewJellyfin(t testing.TB) *Jellyfin {
	j := &Jellyfin{}
	j.Server = newServer(t, func(_ *Server, w http.ResponseWriter, r *http.Request) { j.route(w, r) })
	return j
}

func (j *Jellyfin) route(w http.ResponseWriter, r *http.Request) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.MediaDir != "" && j.play(w, r) {
		return
	}
	p := r.URL.Path
	parts := strings.Split(strings.Trim(p, "/"), "/")
	switch {
	case strings.HasSuffix(p, "/Items/Resume"):
		Reply(w, JSON{"Items": j.Resume, "TotalRecordCount": len(j.Resume)})
	case p == "/Shows/NextUp":
		Reply(w, JSON{"Items": j.NextUp, "TotalRecordCount": len(j.NextUp)})
	case len(parts) == 3 && parts[0] == "Shows" && parts[2] == "Episodes":
		season, _ := strconv.Atoi(r.URL.Query().Get("Season")) // as the client sends it
		var items []JSON
		for e := 1; e <= j.episodesIn(season); e++ {
			id := fmt.Sprintf("ep%d%02d", season, e)
			items = append(items, JSON{"Id": id + strings.Repeat("0", 32-len(id)), "ParentIndexNumber": season, "IndexNumber": e, "LocationType": "FileSystem"})
		}
		Reply(w, JSON{"Items": items, "TotalRecordCount": len(items)})
	case len(parts) == 3 && parts[0] == "Users" && parts[2] == "Items" && r.URL.Query().Get("IncludeItemTypes") == "Movie,Series":
		items := j.libraryItems()
		Reply(w, JSON{"Items": items, "TotalRecordCount": len(items)})
	case strings.Contains(p, "/PlayedItems/"):
		Reply(w, JSON{})
	case p == "/QuickConnect/Enabled":
		Reply(w, true)
	case p == "/QuickConnect/Initiate":
		if j.qcUsers == nil {
			j.qcUsers = map[string]JSON{}
		}
		n := len(j.qcUsers) + 1
		secret, user := "secret-123456", JSON{"Id": strings.Repeat("f", 32), "Name": "alice-jf"}
		if n > 1 {
			secret = fmt.Sprintf("secret-123456-%d", n)
			user = JSON{"Id": fmt.Sprintf("%s%04x", strings.Repeat("f", 28), n), "Name": fmt.Sprintf("jf-user-%d", n)}
		}
		j.qcUsers[secret] = user
		Reply(w, JSON{"Code": "123456", "Secret": secret})
	case p == "/QuickConnect/Connect":
		Reply(w, JSON{"Authenticated": j.QCReady})
	case p == "/Users/AuthenticateWithQuickConnect":
		var body struct{ Secret string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		user, ok := j.qcUsers[body.Secret]
		if !ok {
			// A secret this server never handed out: Jellyfin refuses it.
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		Reply(w, JSON{"AccessToken": "user-token", "User": user})
	case p == "/Users/AuthenticateByName":
		var body struct{ Username, Pw string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Pw != "right" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		Reply(w, JSON{"AccessToken": "user-token", "User": JSON{"Id": strings.Repeat("e", 32), "Name": body.Username}})
	case p == "/Sessions/Logout":
		w.WriteHeader(http.StatusNoContent)
	case len(parts) == 4 && parts[0] == "Users" && parts[2] == "Items":
		if it, ok := j.items[parts[3]]; ok {
			Reply(w, it)
			return
		}
		// The file's media source with an embedded and an external English
		// subtitle (the Play sheet offers both and puts the file's in the
		// player's link), as the Python's browser-test fake had it.
		Reply(w, JSON{"Id": parts[3], "Type": "Movie", "Name": "Movie 603", "CriticRating": nil,
			"UserData": JSON{"PlaybackPositionTicks": 0}, "RunTimeTicks": ticks(ClipSeconds), "Chapters": ClipChapters,
			"MediaSources": []JSON{{"Id": parts[3], "Container": "mkv", "DefaultSubtitleStreamIndex": 2, "MediaStreams": []JSON{
				{"Type": "Subtitle", "Index": 2, "Language": "eng", "DisplayTitle": "English", "IsExternal": false, "IsTextSubtitleStream": true},
				{"Type": "Subtitle", "Index": 3, "Language": "eng", "DisplayTitle": "English (file)", "IsExternal": true, "IsTextSubtitleStream": true},
			}}}})
	default:
		notFound(w)
	}
}

// ---------------------------------------------------------------------------
// The AI model (LiteLLM's OpenAI-style chat API)
// ---------------------------------------------------------------------------

// AI answers every chat with Answer (JSON, as the model's message content).
type AI struct {
	*Server
	mu     sync.Mutex
	Answer any
}

// NewAI starts it.
func NewAI(t testing.TB, answer any) *AI {
	a := &AI{Answer: answer}
	a.Server = newServer(t, func(_ *Server, w http.ResponseWriter, _ *http.Request) {
		a.mu.Lock()
		content, _ := json.Marshal(a.Answer)
		a.mu.Unlock()
		Reply(w, JSON{"choices": []JSON{{"message": JSON{"content": string(content)}, "finish_reason": "stop"}}})
	})
	return a
}
