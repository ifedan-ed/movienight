package arrimports_test

// The import watcher against the real Postgres and Valkey, a real media
// service scanning real files (made by ffmpeg), and Radarr, Sonarr,
// Jellyfin and TMDB faked: an import makes the title playable at the next
// run; imports together share one Jellyfin sync, and one soon after waits
// for SyncGap; a busy library stays owed by itself; a Radarr that can't be
// read keeps its place; Up next follows an episode's import.

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"movienight/server/internal/arrimports"
	"movienight/server/internal/clients"
	"movienight/server/internal/libraries"
	"movienight/server/internal/media/mediatest"
	"movienight/server/internal/tasks"
	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv"
	"movienight/server/internal/upnext"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// scanCall is one call of the watcher's scan: what it asked for.
type scanCall struct {
	kinds []string
	ids   []int32
}

type env struct {
	s      *testenv.Server
	f      *testenv.Fakes
	w      *arrimports.Watcher
	films  string
	shows  string
	admin  *testenv.Client
	mu     sync.Mutex
	scans  []scanCall
	syncs  int
	now    time.Time
	libIDs map[string]int32 // library kind -> id
}

// start is an install with two empty libraries (films, shows) on a real
// media service, Jellyfin, Radarr and Sonarr, and the watcher doing the
// real scan and sync (counted).
func start(t *testing.T) *env {
	t.Helper()
	mediatest.FFmpeg(t)
	folder := t.TempDir()
	e := &env{films: filepath.Join(folder, "Films"), shows: filepath.Join(folder, "Shows"), now: time.Now(),
		libIDs: map[string]int32{}}
	envv := testbase.BaseEnv(t)
	testenv.StartMedia(t, envv, folder)
	e.s, e.f = testenv.StartFaked(t, envv)
	e.admin = e.s.Client("owner", true)
	for _, lib := range []struct{ name, kind, path string }{{"Films", "movies", e.films}, {"Shows", "shows", e.shows}} {
		r := e.admin.Do(t, http.MethodPost, "/api/v1/libraries",
			`{"name":"`+lib.name+`","kind":"`+lib.kind+`","paths":["`+lib.path+`"]}`)
		if r.StatusCode != 201 {
			t.Fatal(r.Body)
		}
		e.libIDs[lib.kind] = int32(r.Map(t)["id"].(float64))
	}
	d := e.s.App.RW
	libs, jf := d.Libraries, d.JFSync
	e.w = arrimports.New(e.s.App.Clients, d.Settings, arrimports.Work{
		Scan: func(ctx context.Context, kinds []string, ids []int32) ([]int32, error) {
			e.mu.Lock()
			e.scans = append(e.scans, scanCall{slices.Clone(kinds), slices.Clone(ids)})
			e.mu.Unlock()
			return libs.ScanFor(ctx, kinds, ids)
		},
		Sync: func(ctx context.Context) error {
			e.mu.Lock()
			e.syncs++
			e.mu.Unlock()
			_, err := jf.Library(ctx)
			return err
		},
	}, quiet)
	e.w.SetNow(func() time.Time { return e.now })
	// The first run starts the cursors (nothing has been imported yet).
	e.run(t)
	e.reset()
	return e
}

func (e *env) run(t *testing.T) arrimports.Summary {
	t.Helper()
	sum, err := e.w.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

func (e *env) reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.scans, e.syncs = nil, 0
}

func (e *env) counts() (int, int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.scans), e.syncs
}

// status is a title's state as its page reads it.
func (e *env) status(t *testing.T, path string) map[string]any {
	t.Helper()
	r := e.admin.Do(t, http.MethodGet, "/api/v1/title/"+path+"/status", nil)
	if r.StatusCode != 200 {
		t.Fatal(r.Body)
	}
	return r.Map(t)
}

// importFilm is Radarr importing film id: its file lands in the films
// folder and Radarr records the import.
func (e *env) importFilm(t *testing.T, id string) {
	t.Helper()
	mediatest.H264MP4(t, filepath.Join(e.films, "Film "+id+" (2000) [tmdbid-"+id+"]", "Film "+id+" (2000).mp4"))
}

func TestAnImportedFilmPlaysAfterTheNextRun(t *testing.T) {
	e := start(t)
	// Requested, downloading: nothing changes any file, so a run reads the
	// history and does nothing else.
	e.f.Radarr.Have(700, false, true)
	e.f.Radarr.Download(700)
	if sum := e.run(t); sum.Did() {
		t.Fatalf("a grab set work going: %s", sum)
	}
	if scans, syncs := e.counts(); scans+syncs != 0 {
		t.Fatal(scans, syncs)
	}
	// Radarr imports it: Available, and not playable yet (no scan since).
	e.importFilm(t, "700")
	e.f.Radarr.Finish(700)
	if st := e.status(t, "movie/700"); st["in_library"] == true || st["request"] != "available" {
		t.Fatal(st)
	}
	sum := e.run(t)
	if sum.Radarr != 1 || !sum.Scanned || !sum.Synced || sum.Waiting {
		t.Fatal(sum)
	}
	// Only the film libraries were scanned.
	if scans, syncs := e.counts(); scans != 1 || syncs != 1 || !slices.Equal(e.scans[0].kinds, []string{arrimports.Movies}) {
		t.Fatal(e.scans, syncs)
	}
	st := e.status(t, "movie/700")
	if st["in_library"] != true || st["request"] != nil {
		t.Fatalf("not playable after the run: %v", st)
	}
	// The import is not read again: the next run does nothing.
	e.now = e.now.Add(10 * time.Minute)
	if sum := e.run(t); sum.Did() {
		t.Fatal(sum)
	}
	if scans, syncs := e.counts(); scans != 1 || syncs != 1 {
		t.Fatal(scans, syncs)
	}
	// A file deleted in Radarr is a change too: it leaves the library.
	e.f.Radarr.History("movieFileDeleted")
	if sum := e.run(t); sum.Radarr != 1 || !sum.Scanned || !sum.Synced {
		t.Fatal(sum)
	}
}

// Several imports at once (a season pack's ten episodes, and a film) are
// one scan and one sync; one shortly after a sync is scanned at once but
// waits for SyncGap before Jellyfin is read again.
func TestImportsTogetherShareOneSyncAndOneSoonAfterWaitsForTheGap(t *testing.T) {
	e := start(t)
	e.f.Sonarr.Have(1399, []int{2}, []int{1})
	e.f.Sonarr.Finish(1399, 2)
	e.f.Radarr.Have(700, false, true)
	e.importFilm(t, "700")
	e.f.Radarr.Finish(700)
	sum := e.run(t)
	if sum.Radarr != 1 || sum.Sonarr != 10 || !sum.Synced {
		t.Fatal(sum)
	}
	if scans, syncs := e.counts(); scans != 1 || syncs != 1 || len(e.scans[0].kinds) != 2 {
		t.Fatal(e.scans, syncs)
	}
	if st := e.status(t, "movie/700"); st["in_library"] != true {
		t.Fatal(st)
	}

	// Another film a minute later: scanned now (it plays from the library
	// at once), Jellyfin's read waits for the gap.
	e.now = e.now.Add(time.Minute)
	e.f.Radarr.Have(701, false, true)
	e.importFilm(t, "701")
	e.f.Radarr.Finish(701)
	sum = e.run(t)
	if sum.Radarr != 1 || !sum.Scanned || sum.Synced || !sum.Waiting {
		t.Fatal(sum)
	}
	if st := e.status(t, "movie/701"); st["in_library"] != true {
		t.Fatal(st)
	}
	// And a third, half a minute on: still within the gap.
	e.now = e.now.Add(30 * time.Second)
	e.f.Radarr.Have(702, false, true)
	e.f.Radarr.Finish(702)
	if sum := e.run(t); sum.Synced || !sum.Waiting {
		t.Fatal(sum)
	}
	// The gap is over: one sync for both, with nothing new read.
	e.now = e.now.Add(31 * time.Second)
	if sum := e.run(t); sum.Radarr != 0 || sum.Scanned || !sum.Synced || sum.Waiting {
		t.Fatal(sum)
	}
	if _, syncs := e.counts(); syncs != 2 {
		t.Fatal(syncs)
	}
	// Owed nothing now: a run reads the history and stops.
	e.now = e.now.Add(5 * time.Minute)
	if sum := e.run(t); sum.Did() || sum.Waiting {
		t.Fatal(sum)
	}
	if scans, syncs := e.counts(); scans != 3 || syncs != 2 {
		t.Fatal(scans, syncs)
	}
}

// A library being scanned already (Scan now) may have walked past the new
// file: it stays owed, by itself, and is scanned by the next run. The
// library that was scanned is not scanned again.
func TestABusyLibraryStaysOwedByItself(t *testing.T) {
	e := start(t)
	ctx := context.Background()
	films := e.libIDs["movies"]
	lock := tasks.New(e.s.KV, libraries.QueueName)
	if ok, err := lock.Lock(ctx, itoa(films), time.Minute); err != nil || !ok {
		t.Fatal(ok, err)
	}
	e.f.Radarr.Have(700, false, true)
	e.importFilm(t, "700")
	e.f.Radarr.Finish(700)
	e.f.Sonarr.Have(1399, []int{2}, []int{1})
	e.f.Sonarr.Finish(1399, 2)
	if sum := e.run(t); !sum.Scanned || !sum.Waiting {
		t.Fatal(sum)
	}
	if st := e.status(t, "movie/700"); st["in_library"] == true {
		t.Fatal("scanned while its library was busy", st)
	}
	if err := lock.Unlock(ctx, itoa(films)); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(SyncGapAndABit())
	sum := e.run(t)
	if sum.Radarr+sum.Sonarr != 0 || !sum.Scanned || sum.Waiting {
		t.Fatal(sum)
	}
	if last := e.scans[len(e.scans)-1]; len(last.kinds) != 0 || !slices.Equal(last.ids, []int32{films}) {
		t.Fatalf("the next run scanned %+v, not only the busy library", last)
	}
	if st := e.status(t, "movie/700"); st["in_library"] != true {
		t.Fatal(st)
	}
}

// Radarr not answering fails the run (it is reported) without stopping
// Sonarr's imports, and keeps its place: what it imported meanwhile is
// read once it answers.
func TestARadarrThatCantBeReadKeepsItsPlace(t *testing.T) {
	e := start(t)
	cl := e.s.App.Clients
	good := cl.Radarr
	cl.Radarr = clients.NewRadarr(clients.Upstream(), e.f.Radarr.URL, "wrong-key", "/data/media/movies", 4)
	e.f.Radarr.Have(700, false, true)
	e.importFilm(t, "700")
	e.f.Radarr.Finish(700)
	e.f.Sonarr.Have(1399, []int{2}, []int{1})
	e.f.Sonarr.Finish(1399, 2)
	sum, err := e.w.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Radarr's history") {
		t.Fatal(err)
	}
	if sum.Sonarr != 10 || !sum.Synced {
		t.Fatal(sum)
	}
	cl.Radarr = good
	e.now = e.now.Add(SyncGapAndABit())
	if sum := e.run(t); sum.Radarr != 1 || !sum.Scanned {
		t.Fatal(sum)
	}
	if st := e.status(t, "movie/700"); st["in_library"] != true {
		t.Fatal(st)
	}
}

// An episode Sonarr imported reaches Jellyfin's library: the sync the
// import set going marks the show, and the next up-next-changes run gives
// the Up next card its Jellyfin item, so it turns to Play.
func TestUpNextTurnsToPlayAfterAnEpisodeImport(t *testing.T) {
	e := start(t)
	ctx := context.Background()
	d := e.s.App.RW
	un := upnext.New(d.Q, d.Titles, d.Cache, e.s.App.Clients, d.Cfg, quiet)
	alice := e.s.Client("alice", true)
	if r := alice.Do(t, http.MethodGet, "/api/v1/me", nil); r.StatusCode != 200 {
		t.Fatal(r.Body)
	}
	e.s.Exec(t, `INSERT INTO history (user_id, media_type, tmdb_id, season, episode, title, watched_at, source)
		SELECT id, 'episode', 1399, 1, 3, 'Show', now() - interval '1 hour', 'player' FROM users WHERE username = 'alice'`)
	e.f.Jellyfin.SetEpisodes(1, 3)
	if _, err := d.JFSync.Library(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := un.RefreshAll(ctx); err != nil {
		t.Fatal(err)
	}
	if jf := e.upNextItem(t); jf != "" {
		t.Fatal("playable before the import:", jf)
	}
	// Sonarr imports S01E04 and Jellyfin's library has it.
	e.f.Sonarr.Have(1399, []int{1}, nil)
	e.f.Sonarr.History("downloadFolderImported")
	e.f.Jellyfin.SetEpisodes(1, 4)
	if sum := e.run(t); sum.Sonarr != 1 || !sum.Synced {
		t.Fatal(sum)
	}
	if sum, err := un.RefreshChanged(ctx); err != nil || sum.Shows != 1 {
		t.Fatal(sum, err)
	}
	if jf := e.upNextItem(t); !strings.HasPrefix(jf, "ep104") {
		t.Fatalf("Up next's S01E04 has Jellyfin item %q", jf)
	}
}

// upNextItem is alice's Up next row for show 1399: its Jellyfin item, ""
// when it has none (the card can't play).
func (e *env) upNextItem(t *testing.T) string {
	t.Helper()
	var jf *string
	if err := e.s.Pool.QueryRow(context.Background(), `SELECT u.jellyfin_id FROM up_next_episodes u JOIN users p ON p.id = u.user_id
		WHERE p.username = 'alice' AND u.tmdb_id = 1399 AND u.season = 1 AND u.episode = 4`).Scan(&jf); err != nil {
		t.Fatal(err)
	}
	if jf == nil {
		return ""
	}
	return *jf
}

// SyncGapAndABit is a clock step past SyncGap.
func SyncGapAndABit() time.Duration { return arrimports.SyncGap + time.Second }

func itoa(id int32) string { return strconv.Itoa(int(id)) }
