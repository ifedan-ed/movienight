package images_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"movienight/server/internal/clients"
	"movienight/server/internal/images"
	"movienight/server/internal/settings"
	"movienight/server/internal/store"
	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv/fakes"
)

// pictureBytes is every picture the fake sends: 1,000 bytes that start
// like a JPEG, so the budget's arithmetic is exact.
var pictureBytes = append([]byte{0xff, 0xd8, 0xff, 0xe0}, bytes.Repeat([]byte{7}, 996)...)

// fakeTMDB is image.tmdb.org/t/p: it counts its fetches, can be slow, and
// answers names starting "missing" with 404, "broken" with 500 and "html"
// with an HTML page (as a CDN's error page would be).
type fakeTMDB struct {
	*httptest.Server
	fetches atomic.Int32
	delay   time.Duration
	// onFetch runs at each fetch with its number (1, 2, ...).
	onFetch func(n int32)
	mu      sync.Mutex
	paths   []string
}

func newFakeTMDB(t *testing.T) *fakeTMDB {
	f := &fakeTMDB{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := f.fetches.Add(1)
		f.mu.Lock()
		f.paths = append(f.paths, r.URL.Path)
		f.mu.Unlock()
		if f.onFetch != nil {
			f.onFetch(n)
		}
		time.Sleep(f.delay)
		name := filepath.Base(r.URL.Path)
		switch {
		case strings.HasPrefix(name, "missing"):
			http.NotFound(w, r)
		case strings.HasPrefix(name, "broken"):
			w.WriteHeader(http.StatusInternalServerError)
		case strings.HasPrefix(name, "html"):
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>busy</html>"))
		default:
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(pictureBytes)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeTMDB) fetched() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...)
}

// logs is a log the test can read, safe for concurrent writes.
type logs struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// newStore is a store in a fresh folder with a budget of maxBytes, on f.
func newStore(t *testing.T, f *fakeTMDB, maxBytes int64) (*images.Store, string, *logs) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "images")
	l := &logs{}
	tm := clients.NewTMDBImages(clients.Images(), f.URL)
	s := images.New(dir, maxBytes, func() images.Fetcher { return tm }, slog.New(slog.NewTextHandler(l, nil)))
	if err := s.Prepare(); err != nil {
		t.Fatal(err)
	}
	return s, dir, l
}

// serve is the store's route on a test server.
func serve(t *testing.T, s *images.Store) string {
	mux := http.NewServeMux()
	s.Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func get(t *testing.T, url string, header ...string) (*http.Response, []byte) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, body
}

// The first ask fetches from TMDB and keeps the file; the next is served
// from disk without asking TMDB, with the same bytes and a year's caching.
func TestAMissIsFetchedOnceThenServedFromDisk(t *testing.T) {
	f := newFakeTMDB(t)
	s, dir, _ := newStore(t, f, 1<<30)
	base := serve(t, s)

	for i := 0; i < 3; i++ {
		resp, body := get(t, base+"/img/w342/kqjL17yufvn9OVLyXYpvtyrFfak.jpg")
		if resp.StatusCode != 200 || !bytes.Equal(body, pictureBytes) || resp.Header.Get("Content-Type") != "image/jpeg" ||
			resp.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Fatalf("ask %d: %d %q %v", i, resp.StatusCode, resp.Header.Get("Content-Type"), resp.Header)
		}
	}
	if n := f.fetches.Load(); n != 1 {
		t.Fatalf("%d fetches from TMDB", n)
	}
	if got := f.fetched(); got[0] != "/w342/kqjL17yufvn9OVLyXYpvtyrFfak.jpg" {
		t.Fatalf("asked TMDB for %v", got)
	}
	kept, err := os.ReadFile(filepath.Join(dir, "w342", "kq", "kqjL17yufvn9OVLyXYpvtyrFfak.jpg"))
	if err != nil || !bytes.Equal(kept, pictureBytes) {
		t.Fatalf("kept: %v", err)
	}
	// Nothing half-written is left beside it.
	if left, _ := filepath.Glob(filepath.Join(dir, "w342", "kq", ".part-*")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
	// A kept file answers a conditional request with 304.
	resp, _ := get(t, base+"/img/w342/kqjL17yufvn9OVLyXYpvtyrFfak.jpg")
	again, _ := get(t, base+"/img/w342/kqjL17yufvn9OVLyXYpvtyrFfak.jpg", "If-Modified-Since", resp.Header.Get("Last-Modified"))
	if again.StatusCode != http.StatusNotModified {
		t.Fatalf("conditional: %d", again.StatusCode)
	}
	// Another size of the same picture is a file of its own.
	if resp, _ := get(t, base+"/img/w154/kqjL17yufvn9OVLyXYpvtyrFfak.jpg"); resp.StatusCode != 200 || f.fetches.Load() != 2 {
		t.Fatalf("another size: %d, %d fetches", resp.StatusCode, f.fetches.Load())
	}
}

// Many browsers asking for a picture nobody has kept yet make one fetch.
func TestConcurrentMissesFetchOnce(t *testing.T) {
	f := newFakeTMDB(t)
	f.delay = 300 * time.Millisecond
	s, _, _ := newStore(t, f, 1<<30)
	base := serve(t, s)

	var wg sync.WaitGroup
	var bad atomic.Int32
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := http.Get(base + "/img/w1280/abcdefghij.jpg")
			if err != nil {
				bad.Add(1)
				return
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 200 || !bytes.Equal(body, pictureBytes) {
				bad.Add(1)
			}
		}()
	}
	wg.Wait()
	if bad.Load() != 0 || f.fetches.Load() != 1 {
		t.Fatalf("%d bad answers, %d fetches", bad.Load(), f.fetches.Load())
	}
}

// Only TMDB's file names at the sizes Movie Night shows: anything else is
// a 404 without a call to TMDB, so the route is no open proxy and cannot
// fill the disk with sizes nobody shows.
func TestOtherSizesAndNamesAreRefusedWithoutAskingTMDB(t *testing.T) {
	f := newFakeTMDB(t)
	s, dir, _ := newStore(t, f, 1<<30)
	base := serve(t, s)

	for _, path := range []string{
		"/img/original/kqjL17yufvn9OVLyXYpvtyrFfak.jpg", // TMDB's full size: megabytes
		"/img/w500/kqjL17yufvn9OVLyXYpvtyrFfak.jpg",     // a TMDB size nothing here shows
		"/img/W342/kqjL17yufvn9OVLyXYpvtyrFfak.jpg",
		"/img/w342/logo.svg", // SVG can carry script
		"/img/w342/kqjL17yufvn9OVLyXYpvtyrFfak.gif",
		"/img/w342/kqjL17yufvn9OVLyXYpvtyrFfak",
		"/img/w342/a.jpg",
		"/img/w342/..%2F..%2Fetc%2Fpasswd",
		"/img/w342/%2E%2E.jpg",
		"/img/w342/abc-def.jpg",
		"/img/w342/abc.def.jpg",
		"/img/w342/" + strings.Repeat("a", 65) + ".jpg",
		"/img/w342/x/kqjL17yufvn9OVLyXYpvtyrFfak.jpg",
		"/img/w342",
	} {
		if resp, _ := get(t, base+path); resp.StatusCode != 404 {
			t.Errorf("%s: %d", path, resp.StatusCode)
		}
	}
	if n := f.fetches.Load(); n != 0 {
		t.Fatalf("%d fetches from TMDB", n)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("written: %v", entries)
	}
}

// What TMDB doesn't have is a 404 cached an hour; TMDB failing (an error
// status, or an HTML page in place of a picture) is a 502 nobody caches,
// with nothing kept, so the next view asks again.
func TestTMDBMissingOrFailingKeepsNothing(t *testing.T) {
	f := newFakeTMDB(t)
	s, dir, l := newStore(t, f, 1<<30)
	base := serve(t, s)

	resp, _ := get(t, base+"/img/w342/missing123.jpg")
	if resp.StatusCode != 404 || resp.Header.Get("Cache-Control") != "public, max-age=3600" {
		t.Fatalf("missing: %d %q", resp.StatusCode, resp.Header.Get("Cache-Control"))
	}
	for _, name := range []string{"broken123.jpg", "html123.jpg"} {
		resp, _ := get(t, base+"/img/w342/"+name)
		if resp.StatusCode != 502 || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d %q", name, resp.StatusCode, resp.Header.Get("Cache-Control"))
		}
	}
	// Asked again: TMDB is asked again.
	get(t, base+"/img/w342/broken123.jpg")
	if n := f.fetches.Load(); n != 4 {
		t.Fatalf("%d fetches", n)
	}
	var files []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if len(files) != 0 {
		t.Fatalf("kept: %v", files)
	}
	if !strings.Contains(l.String(), "a picture could not be fetched from TMDB") {
		t.Fatalf("not logged: %s", l)
	}
}

// At the budget, a picture is still served but no longer kept, and that
// is logged once, not per picture.
func TestAtTheBudgetPicturesPassThroughUnkept(t *testing.T) {
	f := newFakeTMDB(t)
	s, dir, l := newStore(t, f, 2500)
	base := serve(t, s)
	for i := 0; i < 3; i++ {
		get(t, fmt.Sprintf("%s/img/w342/kept%d.jpg", base, i))
	}
	if s.Used() != 3000 {
		t.Fatalf("used %d", s.Used())
	}
	for i := 0; i < 3; i++ {
		resp, body := get(t, fmt.Sprintf("%s/img/w342/over%d.jpg", base, i))
		if resp.StatusCode != 200 || !bytes.Equal(body, pictureBytes) {
			t.Fatalf("over the budget: %d", resp.StatusCode)
		}
	}
	if over, _ := filepath.Glob(filepath.Join(dir, "w342", "ov", "*")); len(over) != 0 {
		t.Fatalf("kept over the budget: %v", over)
	}
	if n := strings.Count(l.String(), "new pictures are served but not kept"); n != 1 {
		t.Fatalf("logged %d times: %s", n, l)
	}
	// A count from disk agrees with what was kept.
	if err := s.Count(); err != nil || s.Used() != 3000 {
		t.Fatalf("counted %d, %v", s.Used(), err)
	}
}

// A folder the process can't write stops the start with a message naming
// the setting.
func TestAnUnwritableFolderStopsTheStart(t *testing.T) {
	if os.Getuid() == 0 {
		// root writes anywhere; the folder is then made read-only by
		// replacing it with a file.
		path := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		s := images.New(filepath.Join(path, "images"), 1, nil, slog.Default())
		if err := s.Prepare(); err == nil || !strings.Contains(err.Error(), "IMAGE_DIR") {
			t.Fatalf("prepared: %v", err)
		}
		return
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	s := images.New(dir, 1, nil, slog.Default())
	if err := s.Prepare(); err == nil || !strings.Contains(err.Error(), "IMAGE_DIR") {
		t.Fatalf("prepared: %v", err)
	}
}

// Every size the website and the phone app ask for is one the server
// serves: a size added to a client without the server would show no
// pictures at all.
func TestEveryImageSizeTheClientsUseIsServed(t *testing.T) {
	root := testbase.RepoRoot(t)
	sizeRe := regexp.MustCompile(`img\([^()]*?(?:\([^()]*\))?[^()]*?,\s*"([wh][0-9]+)"\)`)
	seen := map[string]bool{}
	for _, dir := range []string{"web/static/js", "mobile/src"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !(strings.HasSuffix(p, ".js") || strings.HasSuffix(p, ".tsx") || strings.HasSuffix(p, ".ts")) {
				return err
			}
			src, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if bytes.Contains(src, []byte("https://image.tmdb.org")) {
				t.Errorf("%s still loads from image.tmdb.org", p)
			}
			for _, m := range sizeRe.FindAllSubmatch(src, -1) {
				size := string(m[1])
				seen[size] = true
				if !images.Valid(size, "kqjL17yufvn9OVLyXYpvtyrFfak.jpg") {
					t.Errorf("%s asks for %s, which the server refuses", p, size)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// The scan found the sizes in use (a regexp that matched nothing
	// would pass the check above).
	for _, size := range []string{"w154", "w185", "w300", "w780", "w1280", "h632", "w92"} {
		if !seen[size] {
			t.Errorf("no client asks for %s any more: found %v", size, seen)
		}
	}
}

func TestURL(t *testing.T) {
	if got := images.URL("", "w342", "/abc.jpg"); got != "/img/w342/abc.jpg" {
		t.Fatal(got)
	}
	if got := images.URL("https://mn.example", "w185", "/abc.jpg"); got != "https://mn.example/img/w185/abc.jpg" {
		t.Fatal(got)
	}
	if got := images.URL("https://mn.example", "w185", ""); got != "" {
		t.Fatal(got)
	}
}

// ---- The fill-in ----

// filling is a fill-in on the test database, with the catalog on the fake
// Meilisearch.
type filling struct {
	tmdb  *fakeTMDB
	meili *fakes.Meili
	store *images.Store
	dir   string
	logs  *logs
	exec  func(sql string, args ...any)
	st    *settings.Service
	q     *store.Queries
}

func startFilling(t *testing.T, maxBytes int64) *filling {
	t.Helper()
	pool, _ := testbase.Conns(t)
	f := &filling{tmdb: newFakeTMDB(t), meili: fakes.NewMeili(t)}
	f.store, f.dir, f.logs = newStore(t, f.tmdb, maxBytes)
	f.q = store.New(pool)
	f.st = settings.New(f.q)
	f.exec = func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *filling) filler(perSecond int, catalog bool) *images.Filler {
	var c images.Catalog
	if catalog {
		c = clients.NewMeili(clients.Upstream(), f.meili.URL, "", "m", 1000, slog.Default())
	}
	return images.NewFiller(f.store, f.q, f.st, c, perSecond, slog.New(slog.NewTextHandler(f.logs, nil)))
}

// title adds a title Movie Night keeps, fetched at the given time.
func (f *filling) title(media string, id int, poster, backdrop string, fetched time.Time) {
	f.exec(`INSERT INTO titles (key, media_type, tmdb_id, title, poster_path, backdrop_path, detailed, fetched_at)
		VALUES ($1, $2, $3, 'x', nullif($4, ''), nullif($5, ''), true, $6)`,
		fmt.Sprintf("%s:%d", media, id), media, id, poster, backdrop, fetched)
}

func (f *filling) inLibrary(media string, id int) {
	f.exec(`INSERT INTO library_items (jellyfin_id, media_type, tmdb_id, title, synced_at) VALUES ($1, $2, $3, 'x', now())`,
		fmt.Sprintf("%032d", id), media, id)
}

// The order and the sizes: library titles first (with the landscape
// card's backdrop too), then the titles kept, newest first, then the
// catalog; files already kept are skipped, pictures that aren't TMDB's
// (an SVG) are left alone.
func TestTheFillInKeepsLibraryThenKnownThenCatalog(t *testing.T) {
	f := startFilling(t, 1<<30)
	now := time.Now()
	f.title("movie", 1, "/libposter1.jpg", "/libback1.jpg", now.Add(-48*time.Hour))
	f.inLibrary("movie", 1)
	f.title("movie", 2, "/old2.jpg", "", now.Add(-24*time.Hour))
	f.title("tv", 3, "/new3.jpg", "/newback3.jpg", now)
	f.title("movie", 4, "/logo4.svg", "", now.Add(-72*time.Hour))
	f.meili.Catalog = []fakes.JSON{
		{"id": "m-5", "poster_path": "/cat5.jpg", "backdrop_path": "/catback5.jpg"},
		{"id": "m-6", "poster_path": "/new3.jpg"}, // already kept by the step before
		{"id": "m-7"},
	}
	// Kept before the run: skipped.
	if _, err := f.store.Get(context.Background(), "w342", "old2.jpg"); err != nil {
		t.Fatal(err)
	}
	f.tmdb.fetches.Store(0)
	f.tmdb.paths = nil

	sum, err := f.filler(1000, true).Fill(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/w342/libposter1.jpg", "/w1280/libback1.jpg", "/w780/libback1.jpg",
		"/w342/new3.jpg", "/w1280/newback3.jpg",
		"/w342/cat5.jpg", "/w1280/catback5.jpg",
	}
	if got := f.tmdb.fetched(); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("fetched\n %v\nwant\n %v", got, want)
	}
	// Skipped as kept: old2 (kept before), the library title's poster and
	// backdrop met again among the titles kept, new3 met again in the
	// catalog.
	if sum.Fetched != 7 || sum.Kept != 4 || sum.Failed != 0 || sum.Full {
		t.Fatalf("%+v", sum)
	}
	for _, p := range want {
		size, name, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
		if !f.store.Has(size, name) {
			t.Errorf("%s not kept", p)
		}
	}
	// A second run fetches nothing: everything is kept, and the catalog
	// was walked to its end less than a week ago.
	f.meili.Fetches = nil
	sum, err = f.filler(1000, true).Fill(context.Background())
	if err != nil || sum.Fetched != 0 || len(f.meili.Fetches) != 0 {
		t.Fatalf("again: %+v %v, catalog pages %v", sum, err, f.meili.Fetches)
	}
	// Without the catalog (CATALOG_ENABLED false) it is not read at all.
	if _, err := f.filler(1000, false).Fill(context.Background()); err != nil || len(f.meili.Fetches) != 0 {
		t.Fatalf("no catalog: %v %v", err, f.meili.Fetches)
	}
}

// Stopped (a restart), the fill-in carries on from the page it was on:
// pages already done are not read again, nothing is fetched twice, and a
// finished walk starts over at the beginning a week later.
func TestTheFillInResumesWhereItStopped(t *testing.T) {
	defer images.SetCatalogPage(2)()
	f := startFilling(t, 1<<30)
	for i := 1; i <= 6; i++ {
		f.meili.Catalog = append(f.meili.Catalog, fakes.JSON{"id": fmt.Sprintf("m-%d", i),
			"poster_path": fmt.Sprintf("/poster%d.jpg", i), "backdrop_path": fmt.Sprintf("/back%d.jpg", i)})
	}
	// Stopped during the second page (documents 3 and 4: fetches 5 to 8).
	ctx, cancel := context.WithCancel(context.Background())
	f.tmdb.onFetch = func(n int32) {
		if n == 6 {
			cancel()
		}
	}
	// Stopped with the worker is not a failed run (no error report at
	// every deploy during the first fill); the log says it carries on.
	if err := f.filler(1000, true).Run(ctx); err != nil || !strings.Contains(f.logs.String(), "the next run carries on") {
		t.Fatalf("a run stopped with the worker: %v", err)
	}
	if got := fmt.Sprint(f.meili.Fetches); got != "[0 2]" {
		t.Fatalf("pages read: %s", got)
	}
	f.tmdb.onFetch = nil
	f.meili.Fetches = nil
	sum, err := f.filler(1000, true).Fill(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// From the second page on; the fetch under way when it stopped was
	// finished and kept, so it is skipped now.
	if got := fmt.Sprint(f.meili.Fetches); got != "[2 4]" {
		t.Fatalf("pages read after the restart: %s", got)
	}
	if n := f.tmdb.fetches.Load(); n != 12 {
		t.Fatalf("%d fetches for 12 pictures (%v)", n, f.tmdb.fetched())
	}
	if sum.Kept != 2 {
		t.Fatalf("%+v", sum)
	}
	// Walked to the end: the position is back at the start, with the end's
	// time. A week later the next run walks it again.
	var p struct {
		Offset int        `json:"catalog_offset"`
		DoneAt *time.Time `json:"catalog_done_at"`
	}
	if _, err := f.st.App(context.Background(), "image_fill", &p); err != nil || p.Offset != 0 || p.DoneAt == nil {
		t.Fatalf("progress %+v %v", p, err)
	}
	f.exec(`UPDATE app_settings SET value = '{"catalog_offset": 0, "catalog_done_at": "2020-01-01T00:00:00Z"}' WHERE key = 'image_fill'`)
	f.meili.Fetches = nil
	if _, err := f.filler(1000, true).Fill(context.Background()); err != nil || fmt.Sprint(f.meili.Fetches) != "[0 2 4]" {
		t.Fatalf("a week later: %v %v", err, f.meili.Fetches)
	}
}

// IMAGE_FILL_PER_SECOND: fetches are spaced, however quickly TMDB answers.
func TestTheFillInIsRateLimited(t *testing.T) {
	f := startFilling(t, 1<<30)
	for i := 1; i <= 6; i++ {
		f.title("movie", i, fmt.Sprintf("/rate%d.jpg", i), "", time.Now())
	}
	start := time.Now()
	sum, err := f.filler(10, false).Fill(context.Background())
	took := time.Since(start)
	if err != nil || sum.Fetched != 6 {
		t.Fatalf("%+v %v", sum, err)
	}
	// Six fetches at ten a second: five gaps of 100 ms.
	if took < 480*time.Millisecond || took > 3*time.Second {
		t.Fatalf("six fetches took %s", took)
	}
}

// At the budget the fill-in stops, saying so in the log; the run is not a
// failure.
func TestTheFillInStopsAtTheBudget(t *testing.T) {
	f := startFilling(t, 2500)
	for i := 1; i <= 5; i++ {
		f.title("movie", i, fmt.Sprintf("/cap%d.jpg", i), "", time.Now())
	}
	sum, err := f.filler(1000, false).Fill(context.Background())
	if err != nil || !sum.Full || sum.Fetched != 3 || f.tmdb.fetches.Load() != 3 {
		t.Fatalf("%+v %v, %d fetches", sum, err, f.tmdb.fetches.Load())
	}
	if !strings.Contains(f.logs.String(), "the fill-in stops") {
		t.Fatalf("not logged: %s", f.logs)
	}
	// What the api kept meanwhile is counted at the start of a run: with
	// the budget already reached, nothing is fetched.
	f.tmdb.fetches.Store(0)
	sum, err = f.filler(1000, false).Fill(context.Background())
	if err != nil || !sum.Full || f.tmdb.fetches.Load() != 0 {
		t.Fatalf("again: %+v %v", sum, err)
	}
}

// TMDB failing over and over ends the run with an error (the next run
// tries again) instead of trying every title in turn.
func TestTheFillInStopsWhenTMDBKeepsFailing(t *testing.T) {
	f := startFilling(t, 1<<30)
	for i := 1; i <= 30; i++ {
		f.title("movie", i, fmt.Sprintf("/broken%d.jpg", i), "", time.Now())
	}
	sum, err := f.filler(1000, false).Fill(context.Background())
	if err == nil || !strings.Contains(err.Error(), "20 pictures in a row") || sum.Failed != 20 {
		t.Fatalf("%+v %v", sum, err)
	}
}
