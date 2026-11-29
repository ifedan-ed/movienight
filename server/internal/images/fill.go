package images

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"movienight/server/internal/clients"
	"movienight/server/internal/settings"
	"movienight/server/internal/store"
)

// What the fill-in keeps of each title: the sizes most screens show.
// Everything else (the small list posters, stills, photos, logos) is kept
// when someone first looks at it. Library titles also get the landscape
// card's backdrop, since Up next and Continue watching show only them.
// About 30 GB for the whole catalog (docs/limits.md, "Pictures").
var (
	posterSizes          = []string{"w342"}
	backdropSizes        = []string{"w1280"}
	libraryBackdropSizes = []string{"w1280", "w780"}
)

// catalogPage is how many catalog documents are read at a time; the
// position is saved after each page. (A variable only so the tests can
// make pages small.)
var catalogPage = 500

// catalogAgain is how long a finished walk of the catalog is good for. The
// catalog is rebuilt weekly (new titles, new posters), so it is walked again
// a week after the last walk ended; walking it hourly would re-read 200,000
// documents and check 400,000 files for nothing.
const catalogAgain = 7 * 24 * time.Hour

// failuresInARow stops a run: TMDB is down or refusing, and pressing on
// would only fill the log. The next run tries again.
const failuresInARow = 20

// progressKey is the fill-in's place in the catalog (app_settings), so a
// restart carries on where it stopped rather than from the start.
const progressKey = "image_fill"

type progress struct {
	CatalogOffset int        `json:"catalog_offset"`
	CatalogDoneAt *time.Time `json:"catalog_done_at"`
}

// Catalog reads the search catalog's documents (clients.Meili).
type Catalog interface {
	Documents(ctx context.Context, index string, fields []string, offset, limit int) ([]clients.JSON, int, error)
}

// Filler fills the store in the background: the worker's image-fill job.
// Library titles first, then every title Movie Night keeps (newest first),
// then the search catalog (CATALOG_ENABLED). Gently: at most perSecond
// fetches a second, one at a time, files already kept skipped (one stat
// each). It stops at the store's budget, with a log line.
type Filler struct {
	store     *Store
	q         *store.Queries
	settings  *settings.Service
	catalog   Catalog // nil: no catalog (CATALOG_ENABLED false)
	perSecond int
	log       *slog.Logger
}

// NewFiller makes the fill-in. catalog nil leaves the catalog out.
func NewFiller(s *Store, q *store.Queries, st *settings.Service, catalog Catalog, perSecond int, log *slog.Logger) *Filler {
	return &Filler{store: s, q: q, settings: st, catalog: catalog, perSecond: perSecond, log: log}
}

// Summary is one run's work.
type Summary struct {
	Fetched int // fetched from TMDB and kept
	Kept    int // already kept, skipped
	Missing int // TMDB has no such picture
	Failed  int // TMDB failed
	Full    bool
}

func (s Summary) String() string {
	return fmt.Sprintf("fetched %d, already kept %d, missing at TMDB %d, failed %d, budget reached %t",
		s.Fetched, s.Kept, s.Missing, s.Failed, s.Full)
}

// errFull ends a run at the budget; it is not a failure of the run.
var errFull = errors.New("the picture store is at its budget")

// run is one run's state.
type run struct {
	f       *Filler
	sum     Summary
	pace    pacer
	failing int
}

// Run is one run of the job. A run stopped by the worker shutting down (a
// deploy) is not a failure: its place is saved, and the next run, within
// the hour, carries on from it. Reported as one, every deploy during the
// days-long first fill would raise an error report.
func (f *Filler) Run(ctx context.Context) error {
	sum, err := f.Fill(ctx)
	f.log.InfoContext(ctx, "picture store filled in", "result", sum.String(),
		"used_gb", gb(f.store.Used()), "max_gb", gb(f.store.MaxBytes()))
	if err != nil && ctx.Err() != nil {
		f.log.InfoContext(ctx, "the picture fill-in stopped with the worker; the next run carries on", "err", err)
		return nil
	}
	return err
}

// Fill does one run and says what it did.
func (f *Filler) Fill(ctx context.Context) (Summary, error) {
	if err := f.store.Prepare(); err != nil {
		return Summary{}, err
	}
	// The true size first: the api has been saving pictures too.
	if err := f.store.Count(); err != nil {
		return Summary{}, fmt.Errorf("counting the picture store: %w", err)
	}
	r := &run{f: f, pace: pacer{every: time.Second / time.Duration(f.perSecond)}}
	err := r.all(ctx)
	if errors.Is(err, errFull) {
		r.sum.Full = true
		f.log.WarnContext(ctx, "the picture store is at its budget (IMAGE_STORE_MAX_GB): the fill-in stops",
			"used_gb", gb(f.store.Used()), "max_gb", gb(f.store.MaxBytes()))
		return r.sum, nil
	}
	return r.sum, err
}

func (r *run) all(ctx context.Context) error {
	lib, err := r.f.q.ImageLibraryPictures(ctx)
	if err != nil {
		return err
	}
	for _, t := range lib {
		if err := r.title(ctx, t.PosterPath, t.BackdropPath, libraryBackdropSizes); err != nil {
			return err
		}
	}
	known, err := r.f.q.ImageKnownPictures(ctx)
	if err != nil {
		return err
	}
	for _, t := range known {
		if err := r.title(ctx, t.PosterPath, t.BackdropPath, backdropSizes); err != nil {
			return err
		}
	}
	if r.f.catalog == nil {
		return nil
	}
	return r.catalog(ctx)
}

// catalog walks the search catalog from the saved position, saving it
// after each page. Meilisearch lists documents in its own stable order; a
// title the weekly build adds while a walk is under way may land before the
// position and be missed until the next walk, or until someone opens it.
func (r *run) catalog(ctx context.Context) error {
	var p progress
	if _, err := r.f.settings.App(ctx, progressKey, &p); err != nil {
		return err
	}
	if p.CatalogOffset == 0 && p.CatalogDoneAt != nil && time.Since(*p.CatalogDoneAt) < catalogAgain {
		return nil
	}
	for {
		docs, total, err := r.f.catalog.Documents(ctx, clients.CatalogIndex, []string{"poster_path", "backdrop_path"}, p.CatalogOffset, catalogPage)
		if err != nil {
			return err
		}
		for _, d := range docs {
			poster, _ := d["poster_path"].(string)
			backdrop, _ := d["backdrop_path"].(string)
			if err := r.title(ctx, &poster, &backdrop, backdropSizes); err != nil {
				// The page is done again next time: its kept files are skipped.
				return err
			}
		}
		p.CatalogOffset += len(docs)
		if len(docs) == 0 || p.CatalogOffset >= total {
			now := time.Now()
			p = progress{CatalogDoneAt: &now}
		}
		if err := r.f.settings.SetApp(ctx, progressKey, p); err != nil {
			return err
		}
		if p.CatalogOffset == 0 {
			return nil
		}
	}
}

// title keeps one title's poster and backdrop at the fill-in's sizes.
func (r *run) title(ctx context.Context, poster, backdrop *string, backdrops []string) error {
	for _, pic := range []struct {
		path  *string
		sizes []string
	}{{poster, posterSizes}, {backdrop, backdrops}} {
		if pic.path == nil || *pic.path == "" {
			continue
		}
		for _, size := range pic.sizes {
			if err := r.one(ctx, size, strings.TrimPrefix(*pic.path, "/")); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *run) one(ctx context.Context, size, name string) error {
	if !Valid(size, name) {
		return nil // not a picture this server would serve (an SVG logo)
	}
	if r.f.store.Has(size, name) {
		r.sum.Kept++
		return nil
	}
	if r.f.store.Full() {
		return errFull
	}
	if err := r.pace.wait(ctx); err != nil {
		return err
	}
	_, err := r.f.store.Get(ctx, size, name)
	switch {
	case err == nil:
		r.sum.Fetched++
		r.failing = 0
	case errors.Is(err, ErrNoPicture):
		r.sum.Missing++
		r.failing = 0
	default:
		r.sum.Failed++
		r.failing++
		if r.failing >= failuresInARow {
			return fmt.Errorf("%d pictures in a row could not be fetched from TMDB; the next run tries again: %w", r.failing, err)
		}
	}
	return ctx.Err()
}

// pacer spaces the fetches every apart: at most one fetch per tick, and
// time spent skipping kept files is not made up for with a burst.
type pacer struct {
	every time.Duration
	next  time.Time
}

func (p *pacer) wait(ctx context.Context) error {
	now := time.Now()
	if d := p.next.Sub(now); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
		now = p.next
	}
	p.next = now.Add(p.every)
	return nil
}
