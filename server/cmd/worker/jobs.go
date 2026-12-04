package main

// The schedule: every job of the Python's APScheduler setup,
// at the same local times (TIMEZONE), with what each does at start-up when
// its latest due run was missed (jobs.Job.CatchUp). The Python's
// first-runs-soon-after-start ("library 20 s after start", "IMDb 3 min 20 s
// after start when there are none yet", "catalog when never built") are the
// catch-up rules here: the interval jobs make their missed slot at once, the
// IMDb load and the catalog build run when what they make is missing.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/valkey-io/valkey-go"

	"movienight/server/internal/airows"
	"movienight/server/internal/arrimports"
	"movienight/server/internal/cache"
	"movienight/server/internal/catalog"
	"movienight/server/internal/clients"
	"movienight/server/internal/config"
	"movienight/server/internal/digest"
	"movienight/server/internal/episodes"
	"movienight/server/internal/homecfg"
	"movienight/server/internal/images"
	"movienight/server/internal/imdb"
	"movienight/server/internal/jfsync"
	"movienight/server/internal/jobs"
	"movienight/server/internal/libraries"
	"movienight/server/internal/lists"
	"movienight/server/internal/mail"
	"movienight/server/internal/push"
	"movienight/server/internal/rw"
	"movienight/server/internal/scores"
	"movienight/server/internal/settings"
	"movienight/server/internal/status"
	"movienight/server/internal/store"
	"movienight/server/internal/titles"
	"movienight/server/internal/upnext"
)

// services is everything the worker runs, built from the same packages
// the API uses (internal/rw.NewDeps builds the API's), so a job and a route
// read and write through one implementation each.
type services struct {
	sync    *jfsync.Service
	ai      *airows.Service
	imdb    *imdb.Service
	catalog *catalog.Service
	scores  *scores.Filler
	lists   *lists.Service
	digests *digest.Service
	titles  *titles.Service
	libs    *libraries.Service
	upNext  *upnext.Service
	imports *arrimports.Watcher
	images  *images.Filler
	notify  *push.Notifier // nil while APNS_* are not set
	q       *store.Queries
	clients *clients.Set
}

func build(cfg *config.Config, pool *pgxpool.Pool, kv valkey.Client, cl *clients.Set, log *slog.Logger) *services {
	q := store.New(pool)
	c := cache.New(kv, log)
	st := settings.New(q)
	t := titles.New(q, func() titles.Fetcher { return cl.TMDB }, cfg.WatchRegion, log)
	s := &services{
		sync:    jfsync.New(pool, kv, cl, status.New(st, func() *clients.MDBList { return cl.MDBList }, log), c, cfg.JellyfinUserID, log),
		ai:      airows.New(cfg, pool, kv, cl, t, log),
		imdb:    imdb.New(pool, cl.Upstream(), imdb.URL),
		catalog: catalog.New(cfg, pool, cl, log),
		scores:  scoresFiller(cfg, pool, cl, st, log),
		lists:   lists.New(pool, q, t, st, homecfg.New(q, st), log),
		digests: digest.New(cfg, pool, cl, mail.New(cfg), log),
		titles:  t,
		libs:    rw.NewLibraries(cfg, pool, kv, cl, t, log),
		upNext:  upnext.New(q, t, c, cl, cfg, log),
		images:  imageFiller(cfg, q, st, cl, log),
		q:       q,
		clients: cl,
	}
	// An import in Radarr or Sonarr sets going the same scan and sync as
	// the media-scan and library jobs, each part only where it is set up.
	var work arrimports.Work
	if cfg.Media.Enabled() {
		work.Scan = s.libs.ScanFor
	}
	if cfg.JellyfinEnabled() {
		work.Sync = func(ctx context.Context) error { return syncLibrary(ctx, s, log) }
	}
	// Episode requests are done once every asked episode plays here.
	var files func(context.Context, int) ([][2]int, error)
	if cfg.Media.Enabled() {
		files = s.libs.Episodes
	}
	var jf *clients.Jellyfin
	if cfg.JellyfinEnabled() {
		jf = cl.Jellyfin
	}
	work.Requests = episodes.NewDone(q, files, jf, cfg.JellyfinUserID, log).Run
	s.imports = arrimports.New(cl, st, work, log)
	if cfg.Push.On() {
		apns, err := push.NewAPNs(cfg.Push.KeyPEM, cfg.Push.KeyID, cfg.Push.TeamID, cfg.Push.Topic)
		if err != nil {
			log.Error("notifications are off: the APNs key can't be read", "err", err)
		} else {
			s.notify = push.NewNotifier(q, apns, nil, log)
		}
	}
	return s
}

// syncLibrary is the Jellyfin library sync with its result logged: the
// library job's run, and what arr-imports runs after an import.
func syncLibrary(ctx context.Context, s *services, log *slog.Logger) error {
	res, err := s.sync.Library(ctx)
	if err != nil {
		// A *jfsync.NotRead is logged already and shown to admins in Profile.
		return err
	}
	log.InfoContext(ctx, "library sync", "result", res.String())
	return nil
}

// keepRuns is how long job_runs rows are kept.
const keepRuns = 30 * 24 * time.Hour

// schedule is the job list for this install (a job whose feature is off is
// left out, and the log says so at start-up).
func schedule(cfg *config.Config, s *services, log *slog.Logger) []jobs.Job {
	var list []jobs.Job
	off := func(name, why string) { log.Info("job not scheduled", "job", name, "why", why) }

	// Every 30 minutes: Movie Night's own media libraries, rescanned (only
	// new and changed files are probed). "Scan now" is the queue, and a
	// file Radarr or Sonarr imported is scanned for by arr-imports.
	if cfg.Media.Enabled() {
		list = append(list, jobs.Job{Name: "media-scan", Schedule: jobs.Every{Interval: 30 * time.Minute, Offset: 2 * time.Minute},
			MaxLate: 30 * time.Minute, Run: s.libs.ScanAll})
	} else {
		off("media-scan", "MEDIA_URL is not set")
	}

	// Every minute: Radarr's and Sonarr's history; a file imported (or
	// deleted, renamed) sets going a scan of the libraries of its kind and
	// a Jellyfin library sync, so it plays within a couple of minutes, not
	// at the next 30-minute run (package arrimports). In the "library"
	// group with the library job: two syncs never run at once. Not caught
	// up: the next minute's run is the catch-up.
	if s.imports.Enabled() {
		list = append(list, jobs.Job{Name: "arr-imports", Schedule: jobs.Every{Interval: arrimports.CheckEvery},
			Group: "library",
			Run: func(ctx context.Context) error {
				sum, err := s.imports.Run(ctx)
				if sum.Did() {
					log.InfoContext(ctx, "Radarr/Sonarr imports", "result", sum.String())
				}
				return err
			}})
	} else {
		off("arr-imports", "neither Radarr nor Sonarr is set up, or there is no media library and no Jellyfin to refresh")
	}
	if !cfg.JellyfinEnabled() {
		off("plays, library", "Jellyfin is not set up")
		return append(list, common(cfg, s, log)...)
	}

	// Every 5 minutes: each linked person's Jellyfin plays (the webhook
	// makes this instant; this catches the rest). Under each person's sync
	// lock, shared with the webhook queue and the manual sync.
	list = append(list, jobs.Job{Name: "plays", Schedule: jobs.Every{Interval: 5 * time.Minute}, MaxLate: 5 * time.Minute,
		Run: func(ctx context.Context) error {
			added, failed, err := s.sync.AllPlays(ctx, s.sync.WithLock)
			if err != nil {
				return err
			}
			if len(added) > 0 {
				log.InfoContext(ctx, "jellyfin plays: new per person id", "added", fmt.Sprint(added))
			}
			if failed > 0 {
				// Each failure is logged and kept in the person's status; the
				// run is recorded failed so job_runs shows it too.
				return fmt.Errorf("%d people's plays could not be read", failed)
			}
			return nil
		}})

	// Every 30 minutes: the library and its search index (and after an
	// import, arr-imports: same group, never two at once).
	list = append(list, jobs.Job{Name: "library", Schedule: jobs.Every{Interval: 30 * time.Minute}, MaxLate: 30 * time.Minute,
		Group: "library", Run: func(ctx context.Context) error { return syncLibrary(ctx, s, log) }})

	return append(list, common(cfg, s, log)...)
}

// common is every job that needs no Jellyfin.
func common(cfg *config.Config, s *services, log *slog.Logger) []jobs.Job {
	loc := cfg.Location
	var list []jobs.Job
	off := func(name, why string) { log.Info("job not scheduled", "job", name, "why", why) }

	// Daily 02:30: IMDb's ratings. Run at start-up when none are loaded, or
	// when the night's load was missed within the day. A failed load (IMDb
	// not reachable yet at a first start) is tried again after 1, 5, 15 and
	// 60 minutes, then hourly, until it works or the next night's load.
	if cfg.ImdbRatingsEnabled {
		list = append(list, jobs.Job{Name: "imdb", Schedule: jobs.Daily(2, 30, loc), MaxLate: 20 * time.Hour,
			Retry:   jobs.Backoff,
			Missing: func(ctx context.Context) (bool, error) { ok, err := s.imdb.Loaded(ctx); return !ok, err },
			Run: func(ctx context.Context) error {
				n, err := s.imdb.Refresh(ctx)
				if err != nil {
					return fmt.Errorf("IMDb ratings load failed; the ones already here stay: %w", err)
				}
				log.InfoContext(ctx, "IMDb ratings loaded", "titles", n)
				return nil
			}})
	} else {
		off("imdb", "IMDB_RATINGS_ENABLED is false")
	}

	// Daily 04:30: MDBList lists kept in step, and Movie Night's own copy of
	// MDBList's top lists (package lists, the same code as "Sync now" and the
	// lists pages' copy). Both with the plain client: answered from the copy
	// they would only rewrite it. The copy runs even when the sync failed (as
	// in the Python); both failures are reported.
	if cfg.MDBListEnabled() {
		list = append(list, jobs.Job{Name: "mdblist", Schedule: jobs.Daily(4, 30, loc), MaxLate: 12 * time.Hour,
			Run: func(ctx context.Context) error {
				n, syncErr := s.lists.SyncAll(ctx, s.clients.MDBList)
				if syncErr == nil {
					log.InfoContext(ctx, "MDBList lists synced", "lists", n)
				}
				c, copyErr := s.lists.RefreshCopy(ctx, s.clients.MDBList)
				if copyErr == nil {
					log.InfoContext(ctx, "MDBList top lists copied", "lists", c)
				}
				return errors.Join(syncErr, copyErr)
			}})
	} else {
		off("mdblist", "MDBLIST_API_KEY is not set")
	}
	list = append(list, scoresFillJob(cfg, s, off)...)

	// Daily 05:00: every stale title's details refreshed from TMDB (no cap).
	list = append(list, jobs.Job{Name: "titles", Schedule: jobs.Daily(5, 0, loc), MaxLate: 12 * time.Hour,
		Run: func(ctx context.Context) error {
			refreshed, missed, err := s.titles.RefreshStale(ctx, time.Now())
			log.InfoContext(ctx, "stale titles refreshed", "refreshed", refreshed, "missed", missed)
			return err
		}})

	// Up next's next episodes (internal/upnext): everyone's every 3 hours
	// (new episodes come out, TMDB changes), and every 5 minutes what was
	// marked stale since: profiles whose episode history changed (a watch
	// added or removed) and shows whose episodes in Jellyfin's library
	// changed (the library and arr-imports jobs' syncs mark them), so the
	// card moves on, moves back, or turns to Play within minutes. The
	// changes run is 50 s past the minute: arr-imports starts on the minute
	// and its sync takes about 40 s, so its marks are worked out in the
	// same minute. One at a time (Group): both
	// write the same rows. The full run catches up at start when its slot
	// was missed (the first start after this job was added fills the table).
	list = append(list, jobs.Job{Name: "up-next", Schedule: jobs.Every{Interval: upnext.RefreshEvery, Offset: 11 * time.Minute},
		MaxLate: upnext.RefreshEvery, Group: "up-next",
		Run: func(ctx context.Context) error {
			sum, err := s.upNext.RefreshAll(ctx)
			log.InfoContext(ctx, "Up next episodes worked out", "result", sum.String())
			return err
		}})
	list = append(list, jobs.Job{Name: "up-next-changes", Schedule: jobs.Every{Interval: upnext.ChangesEvery, Offset: 50 * time.Second},
		MaxLate: upnext.ChangesEvery, Group: "up-next",
		Run: func(ctx context.Context) error {
			sum, err := s.upNext.RefreshChanged(ctx)
			if sum.Profiles > 0 {
				log.InfoContext(ctx, "Up next episodes worked out after changes", "result", sum.String())
			}
			return err
		}})

	// Sunday 03:00: the search catalog. Built at start-up when it never was
	// (or its last build read no title). A failed build, one that read
	// nothing from TMDB among them (catalog.ErrNothingRead), is tried again
	// after 1, 5, 15 and 60 minutes, then hourly, until it works: without
	// it search finds nothing. A build that read most of TMDB is kept and
	// not retried (status shows the admins its failed reads).
	if cfg.CatalogEnabled {
		list = append(list, jobs.Job{Name: "catalog", Schedule: jobs.Weekly(time.Sunday, 3, 0, loc), MaxLate: 12 * time.Hour,
			Retry:   jobs.Backoff,
			Missing: func(ctx context.Context) (bool, error) { ok, err := s.catalog.Built(ctx); return !ok, err },
			Run: func(ctx context.Context) error {
				sum, err := s.catalog.Sync(ctx)
				if err != nil {
					return err
				}
				log.InfoContext(ctx, "search catalog refreshed", "titles", sum.Titles, "changed", sum.Changed,
					"removed", sum.Removed, "failed_pages", sum.FailedPages)
				return nil
			}})
	} else {
		off("catalog", "CATALOG_ENABLED is false")
	}

	// The digests: Monday 09:00, the 1st at 09:30, 1 January at 10:30 in the
	// install's TIMEZONE (scheduling is the install's clock), and every hour
	// the catch-up. Each person's period is their own (a week in their zone,
	// due at 09:00 on their Monday), so the hourly run is what sends to
	// people whose zone is ahead of or behind the install's, as well as
	// anything missed while no worker ran or whose send failed. One digest
	// job at a time (Group): run together, two would build the same digest
	// twice. Sending twice is impossible either way (each send is claimed in
	// Postgres first: internal/digest).
	if cfg.EmailEnabled() {
		for _, kind := range []struct {
			name string
			s    jobs.Schedule
		}{
			{"week", jobs.Weekly(time.Monday, digest.RunAt["week"].Hour, digest.RunAt["week"].Minute, loc)},
			{"month", jobs.Monthly(1, digest.RunAt["month"].Hour, digest.RunAt["month"].Minute, loc)},
			{"year", jobs.Yearly(time.January, 1, digest.RunAt["year"].Hour, digest.RunAt["year"].Minute, loc)},
		} {
			kind := kind
			list = append(list, jobs.Job{Name: "digest-" + kind.name, Schedule: kind.s, Group: "digest",
				Run: func(ctx context.Context) error {
					n, err := s.digests.RunScheduled(ctx, kind.name)
					log.InfoContext(ctx, "digests sent", "kind", kind.name, "sent", n)
					return err
				}})
		}
		list = append(list, jobs.Job{Name: "digest-catch-up", Schedule: jobs.Every{Interval: time.Hour, Offset: 4 * time.Minute},
			MaxLate: time.Hour, Group: "digest",
			Run: func(ctx context.Context) error { return s.digests.CatchUp(ctx, time.Now()) }})
	} else {
		off("digests", "email is not set up (SMTP_HOST, or MAIL_SENDER=smtp2go with SMTP2GO_API_KEY_FILE)")
	}

	// Hourly: TMDB's pictures kept ahead of time (internal/images). A run
	// goes on until everything is kept or the budget is reached (the first
	// takes days at IMAGE_FILL_PER_SECOND); a restart carries on from where
	// it stopped within the hour.
	if cfg.Images.FillEnabled {
		list = append(list, jobs.Job{Name: "image-fill", Schedule: jobs.Every{Interval: time.Hour, Offset: 23 * time.Minute},
			MaxLate: time.Hour, Run: s.images.Run})
	} else {
		off("image-fill", "IMAGE_FILL_ENABLED is false")
	}

	// Every minute: notifications to the iPhone app (internal/push): a
	// request that arrived, a kid's request waiting for a grown-up, a new
	// episode of a show being watched (a TV's sign-in goes from the API). Each
	// goes once; one Apple couldn't take is tried again next minute.
	if s.notify != nil {
		list = append(list, jobs.Job{Name: "push", Schedule: jobs.Every{Interval: time.Minute, Offset: 35 * time.Second},
			MaxLate: 5 * time.Minute,
			Run: func(ctx context.Context) error {
				sum, err := s.notify.Run(ctx)
				if sum.Sent+sum.Gone > 0 {
					log.InfoContext(ctx, "push", "arrivals", sum.Arrivals, "approvals", sum.Approvals, "episodes", sum.Episodes, "sent", sum.Sent, "gone", sum.Gone)
				}
				return err
			}})
	} else {
		off("push", "APNS_KEY_BASE64 is not set")
	}

	// Hourly housekeeping: expired browser sessions, sign-in codes and TV
	// pairing codes, and run records older than keepRuns. The Python never
	// removed most of these; they only grew.
	list = append(list, jobs.Job{Name: "cleanup", Schedule: jobs.Every{Interval: time.Hour, Offset: 7 * time.Minute},
		MaxLate: time.Hour,
		Run: func(ctx context.Context) error {
			n, err := s.q.DeleteExpiredWebSessions(ctx)
			if err != nil {
				return err
			}
			if err := s.q.DeleteExpiredAppCodes(ctx); err != nil {
				return err
			}
			if err := s.q.DeleteExpiredPairCodes(ctx); err != nil {
				return err
			}
			runs, err := s.q.JobRunPrune(ctx, time.Now().Add(-keepRuns))
			log.InfoContext(ctx, "cleanup", "sessions", n, "job_runs", runs)
			return err
		}})
	return list
}
