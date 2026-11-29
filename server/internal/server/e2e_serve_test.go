package server_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"testing"
	"time"

	"movienight/server/internal/arrimports"
	"movienight/server/internal/auth"
	"movienight/server/internal/profiles"
	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv"
	"movienight/server/internal/testenv/fakes"
	"movienight/server/internal/upnext"
)

// TestServeForBrowserTests serves the app with the fake upstreams on
// E2E_PORT until killed, for the Playwright flows (e2e/flows.mjs). Only
// with E2E_SERVE=1: it never ends on its own, so it is not part of a test
// run (it is not skipped either: without the variable it does nothing and
// says so).
func TestServeForBrowserTests(t *testing.T) {
	if os.Getenv("E2E_SERVE") != "1" {
		t.Log("E2E_SERVE is not 1: not serving")
		return
	}
	env := testbase.BaseEnv(t)
	env["PUBLIC_URL"] = "http://127.0.0.1:" + os.Getenv("E2E_PORT")
	if lib := os.Getenv("E2E_LIBRARIES"); lib != "" {
		// A fresh install with no Jellyfin: Movie Night's own libraries on
		// the clips e2e/run.sh made, a real media service, and the scan
		// queue served here as a worker would. E2E_MEDIA_DIRECT=1: the
		// browser fetches library files from the media service's own port
		// (another origin, MEDIA_PUBLIC_URL) rather than through the API.
		testenv.NoJellyfin(env)
		if os.Getenv("E2E_MEDIA_DIRECT") == "1" {
			testenv.StartMediaDirect(t, env, lib)
		} else {
			testenv.StartMedia(t, env, lib)
		}
		s, _ := testenv.StartFaked(t, env)
		go s.App.RW.Libraries.RunQueued(t.Context())
		t.Log("serving on", env["PUBLIC_URL"], "with libraries in", lib, "media public at", env["MEDIA_PUBLIC_URL"])
		if err := http.ListenAndServe("127.0.0.1:"+os.Getenv("E2E_PORT"), s.App.Handler); err != nil {
			t.Fatal(err)
		}
		return
	}
	if os.Getenv("E2E_PROFILES") == "1" {
		// The profiles suite (e2e/profiles.mjs) signs in with a password, as
		// a family would: the active profile is kept with a real session.
		env["PASSWORD_SIGNIN"] = "true"
	}
	requests := os.Getenv("E2E_REQUESTS") == "1"
	if requests {
		// The requests suite (e2e/requests.mjs) sends requests for real, to
		// the fake Radarr and Sonarr.
		env["DRY_RUN"] = "false"
	}
	s, f := testenv.StartFaked(t, env)
	if requests {
		seedRequests(f)
		go watchImports(t.Context(), s)
	}
	if os.Getenv("E2E_PROFILES") == "1" {
		seedFamily(t, s)
	}
	f.Jellyfin.QCReady = true
	// The in-browser player's clip, made by e2e/run.sh with ffmpeg.
	f.Jellyfin.MediaDir = os.Getenv("E2E_MEDIA")
	s.SeedLibrary(t)
	if os.Getenv("E2E_UPNEXT") == "1" {
		seedUpNext(t, s, f)
	}
	t.Log("serving on", env["PUBLIC_URL"])
	if err := http.ListenAndServe("127.0.0.1:"+os.Getenv("E2E_PORT"), s.App.Handler); err != nil {
		t.Fatal(err)
	}
}

// seedRequests makes the fake Radarr and Sonarr behave as real ones do
// after a request, on a clock the browser can watch: the search finds a
// release and it shows in the queue 4 seconds later, 40 % done; 10 seconds
// after that it has its files.
func seedRequests(f *testenv.Fakes) {
	for _, a := range []*fakes.ArrFake{&f.Radarr.ArrFake, &f.Sonarr.ArrFake} {
		a.DownloadAfterSearch, a.QueueAfter, a.FinishAfter = true, 4*time.Second, 14*time.Second
	}
	// The fake Jellyfin lists a film as soon as Radarr has its file, as a
	// real one watching its folders does.
	f.Radarr.OnImport = f.Jellyfin.AddFilm
}

// watchImports runs the worker's arr-imports job (package arrimports) every
// 2 seconds, with no gap between syncs, so the requests suite sees a film
// Radarr imported turn from Available to Play on its open page: the real
// job, on a quicker clock than the worker's minute.
func watchImports(ctx context.Context, s *testenv.Server) {
	d := s.App.RW
	w := arrimports.New(s.App.Clients, d.Settings, arrimports.Work{Sync: func(ctx context.Context) error {
		_, err := d.JFSync.Library(ctx)
		return err
	}}, d.Log)
	w.Gap = 0
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if _, err := w.Run(ctx); err != nil && ctx.Err() == nil {
			d.Log.Error("e2e: arr-imports run failed", "err", err)
		}
	}
}

// seedFamily makes the profiles suite's account: "family" (password
// "family night 2026"), whose own profile is the owner with the PIN 1234, a
// grown-up's profile Ada, and Mia, a kid's profile (up to 10, requests ask
// a grown-up), made through the real services.
func seedFamily(t *testing.T, s *testenv.Server) {
	ctx := context.Background()
	u, err := s.App.Users.GetOrCreate(ctx, "family", "", "the owner")
	if err != nil {
		t.Fatal(err)
	}
	if u, err = s.App.Passwords.Set(ctx, u, "family night 2026"); err != nil {
		t.Fatal(err)
	}
	// The account's own profile takes a colour like any other.
	s.Exec(t, `UPDATE users SET colour = 'blue' WHERE id = $1`, u.ID)
	id := &auth.Identity{User: u, AccountID: u.ID}
	p := s.App.RW.Profiles
	for _, sp := range []profiles.Spec{
		{Name: "Ada", Avatar: "star", Colour: "violet"},
		{Name: "Mia", Avatar: "cat", Colour: "pink", Kid: true, MaxAge: 10, Requests: profiles.RequestsApproval},
	} {
		if _, err := p.Create(ctx, id, u, sp); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.SetPIN(ctx, id, u.ID, "1234"); err != nil {
		t.Fatal(err)
	}
}

// seedUpNext is the Up next suite's person (e2e/upnext.mjs), "e2e-upnext",
// and the worker's Up next job, run once now and then every two seconds for
// new watches, as a worker would:
//
//   - show 1404 is in no library, and its second episode came out three
//     days ago, after they last watched it (ten days ago): a "New" card to
//     request;
//   - show 1399 is in Jellyfin's library (SeedLibrary): its next episode,
//     S1E4 (E2 and E3 watched), plays. The suite unticks E3 and the card
//     moves back to E3 at the next changes run, then ticks it again.
func seedUpNext(t *testing.T, s *testenv.Server, f *testenv.Fakes) {
	ctx := context.Background()
	u, err := s.App.Users.GetOrCreate(ctx, "e2e-upnext", "", "")
	if err != nil {
		t.Fatal(err)
	}
	day := func(d int) string { return time.Now().AddDate(0, 0, d).Format("2006-01-02") }
	f.TMDB.SetShow(1404, "Returning Series", []string{day(-40), day(-3), day(4)})
	for _, w := range []struct {
		show, season, episode int
		ago                   time.Duration
	}{{1404, 1, 1, 10 * 24 * time.Hour}, {1399, 1, 2, 5*24*time.Hour + time.Hour}, {1399, 1, 3, 5 * 24 * time.Hour}} {
		s.Exec(t, `INSERT INTO history (user_id, media_type, tmdb_id, season, episode, title, watched_at, source)
			VALUES ($1, 'episode', $2, $3, $4, 'Show', now() - make_interval(secs => $5), 'player')`,
			u.ID, w.show, w.season, w.episode, w.ago.Seconds())
	}
	d := s.App.RW
	job := upnext.New(d.Q, d.Titles, d.Cache, s.App.Clients, d.Cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, err := job.RefreshAll(ctx); err != nil {
		t.Fatal(err)
	}
	go func() {
		for range time.Tick(2 * time.Second) {
			_, _ = job.RefreshChanged(ctx)
		}
	}()
}
