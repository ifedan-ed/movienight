package images

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

// Fetcher gets one picture from TMDB (clients.TMDBImages): its bytes and
// media type, or nil bytes and no error when TMDB has no such picture.
type Fetcher interface {
	Picture(ctx context.Context, size, name string) ([]byte, string, error)
}

// ErrNoPicture is TMDB answering that it has no such picture.
var ErrNoPicture = errors.New("TMDB has no such picture")

// recountEvery is how often the store's size on disk is counted again.
// Between counts, this process adds what it saved itself; what the other
// process (the api or the worker) saved meanwhile is picked up at the next
// count. The budget is a disk budget, not an exact quota: being an hour's
// browsing over it is harmless, and counting every file on each request
// would not be.
const recountEvery = time.Hour

// tempPrefix starts the name of a file being written; renamed into place
// once complete, so a reader never sees half a picture. One left behind by
// a crash is removed at the next count once it is older than staleTemp.
const (
	tempPrefix = ".part-"
	staleTemp  = time.Hour
)

// fetchTimeout bounds one shared fetch from TMDB. It runs detached from the
// request that started it (see Get), so it needs a bound of its own.
const fetchTimeout = 30 * time.Second

// Store is the pictures on disk: dir/<size>/<first two letters>/<name>.
// The two-letter folders keep any one folder to a few hundred files even
// with the whole catalog kept (about 200,000 titles), so listing or
// backing up a folder stays quick.
type Store struct {
	dir      string
	maxBytes int64
	fetcher  func() Fetcher
	log      *slog.Logger

	// flight makes concurrent misses of one picture a single TMDB fetch:
	// the first page of a new row asks for each poster from many browsers
	// at once.
	flight singleflight.Group

	used      atomic.Int64 // bytes on disk, as last counted plus own saves
	countedAt atomic.Int64 // when last counted (Unix ns); 0: never
	counting  atomic.Bool
	// passing is true while the budget is reached and pictures are passed
	// through unkept, so that is logged once when it starts, not per picture.
	passing atomic.Bool
}

// New makes the store on dir with a budget of maxBytes. fetcher is read at
// each fetch (the tests point it at a fake TMDB after the app is built).
// Nothing is touched on disk until Prepare.
func New(dir string, maxBytes int64, fetcher func() Fetcher, log *slog.Logger) *Store {
	return &Store{dir: dir, maxBytes: maxBytes, fetcher: fetcher, log: log}
}

// Prepare creates the folder if needed and checks that this process may
// write in it, so a volume that is missing or owned by another user stops
// the start instead of failing every poster later.
func (s *Store) Prepare() error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("IMAGE_DIR %s can't be created: %w", s.dir, err)
	}
	f, err := os.CreateTemp(s.dir, tempPrefix+"probe-*")
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return fmt.Errorf("IMAGE_DIR %s can't be written by this user (uid %d): give the folder that owner", s.dir, os.Getuid())
		}
		return fmt.Errorf("IMAGE_DIR %s can't be written: %w", s.dir, err)
	}
	f.Close()
	return os.Remove(f.Name())
}

// path is where size/name is kept (both already Valid).
func (s *Store) path(size, name string) string {
	return filepath.Join(s.dir, size, name[:2], name)
}

// Has reports whether size/name is kept.
func (s *Store) Has(size, name string) bool {
	_, err := os.Stat(s.path(size, name))
	return err == nil
}

// Open opens a kept picture; an fs.ErrNotExist error when it isn't kept.
func (s *Store) Open(size, name string) (*os.File, error) { return os.Open(s.path(size, name)) }

// Get fetches size/name from TMDB and keeps it (unless the budget is
// reached), returning its bytes; ErrNoPicture when TMDB has none. size and
// name must be Valid. Concurrent calls for one picture share one fetch.
//
// The fetch is detached from ctx: when the browser that asked first goes
// away, the others waiting on the same picture still get it, and it is
// still kept for the next one.
func (s *Store) Get(ctx context.Context, size, name string) ([]byte, error) {
	v, err, _ := s.flight.Do(size+"/"+name, func() (any, error) {
		// Kept by a fetch that ended between this caller's miss and now
		// (singleflight forgets a key once its fetch is done).
		if b, err := os.ReadFile(s.path(size, name)); err == nil {
			return b, nil
		}
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fetchTimeout)
		defer cancel()
		body, _, err := s.fetcher().Picture(fctx, size, name)
		if err != nil {
			return nil, err
		}
		if body == nil {
			return nil, ErrNoPicture
		}
		s.keep(ctx, size, name, body)
		return body, nil
	})
	if err != nil {
		return nil, err
	}
	return v.([]byte), nil
}

// keep writes the picture under a temporary name and renames it into
// place, so a reader (another process included) sees all of it or none.
// A failed write is logged, not returned: the picture is still served from
// memory, and the next ask tries to keep it again.
func (s *Store) keep(ctx context.Context, size, name string, body []byte) {
	if s.Full() {
		if s.passing.CompareAndSwap(false, true) {
			s.log.WarnContext(ctx, "the picture store is at its budget (IMAGE_STORE_MAX_GB): new pictures are served but not kept",
				"used_gb", gb(s.used.Load()), "max_gb", gb(s.maxBytes))
		}
		return
	}
	s.passing.Store(false)
	final := s.path(size, name)
	if err := s.write(final, body); err != nil {
		s.log.ErrorContext(ctx, "a picture could not be kept", "file", size+"/"+name, "err", err)
		return
	}
	s.used.Add(int64(len(body)))
}

func (s *Store) write(final string, body []byte) error {
	dir := filepath.Dir(final)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, tempPrefix+"*")
	if err != nil {
		return err
	}
	_, werr := f.Write(body)
	cerr := f.Close()
	if err := errors.Join(werr, cerr, os.Chmod(f.Name(), 0o644)); err != nil {
		os.Remove(f.Name())
		return err
	}
	if err := os.Rename(f.Name(), final); err != nil {
		os.Remove(f.Name())
		return err
	}
	return nil
}

// Full reports whether the store has reached its budget. It never waits
// for a count: when the last one is older than recountEvery (or there has
// been none yet, just after start), a new one starts in the background and
// this answer uses what is known now. Until the first count is in (seconds
// after start) the store reads as empty; at worst a few pictures land over
// the budget.
func (s *Store) Full() bool {
	if time.Since(time.Unix(0, s.countedAt.Load())) > recountEvery && s.counting.CompareAndSwap(false, true) {
		go func() {
			defer s.counting.Store(false)
			if err := s.count(); err != nil {
				s.log.Error("the picture store's size could not be counted", "err", err)
			}
		}()
	}
	return s.used.Load() >= s.maxBytes
}

// Count counts the store's size now (the fill-in does before each run, so
// it starts from the true figure).
func (s *Store) Count() error {
	for !s.counting.CompareAndSwap(false, true) {
		time.Sleep(50 * time.Millisecond) // a background count is under way
	}
	defer s.counting.Store(false)
	return s.count()
}

// count walks the store, adding up the kept files and removing temporary
// files a crash left behind.
func (s *Store) count() error {
	var total int64
	err := filepath.WalkDir(s.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // removed while walking
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil // removed while walking
		}
		if strings.HasPrefix(d.Name(), tempPrefix) {
			if time.Since(info.ModTime()) > staleTemp {
				os.Remove(path)
			}
			return nil
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		return err
	}
	s.used.Store(total)
	s.countedAt.Store(time.Now().UnixNano())
	return nil
}

// Used is the store's size as last counted plus this process's saves since.
func (s *Store) Used() int64 { return s.used.Load() }

// MaxBytes is the budget (IMAGE_STORE_MAX_GB).
func (s *Store) MaxBytes() int64 { return s.maxBytes }

// gb is bytes in GB with one decimal, for the log.
func gb(b int64) float64 { return float64(b/100_000_000) / 10 }
