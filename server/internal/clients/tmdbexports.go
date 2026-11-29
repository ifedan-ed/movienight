package clients

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// TMDBExportsURL is where TMDB publishes its daily lists of every id
// (https://developer.themoviedb.org/docs/daily-id-exports).
const TMDBExportsURL = "https://files.tmdb.org/p/exports"

// exportTimeout bounds one export download: the people list is about 80 MB
// gzipped (5 million people), read as it arrives.
const exportTimeout = 10 * time.Minute

// maxExportLine caps one line of an export (one person, well under 1 KB):
// a longer one is a broken file, not a person.
const maxExportLine = 64 << 10

// TMDBExports reads TMDB's daily id exports. They are plain files on
// another host, with no key and no rate limit, so they are a separate
// client from TMDB's API: one download instead of thousands of calls.
type TMDBExports struct {
	http *http.Client
	base string
}

// NewTMDBExports makes the client. base is TMDBExportsURL outside tests.
func NewTMDBExports(c *http.Client, base string) *TMDBExports {
	return &TMDBExports{http: c, base: base}
}

// ExportPerson is one line of TMDB's people export.
type ExportPerson struct {
	Name       string  `json:"name"`
	Popularity float64 `json:"popularity"`
	Adult      bool    `json:"adult"`
}

// People reads yesterday's people export (a day's file appears around
// 08:00 UTC that day, so today's may not be there yet; yesterday's always
// is), calling fn for
// each person as the file streams in: nothing but the line being read is
// held. Any failure, a broken line included, is an error: a partial list
// must not replace a whole one.
func (e *TMDBExports) People(ctx context.Context, fn func(ExportPerson)) error {
	day := time.Now().UTC().AddDate(0, 0, -1)
	url := fmt.Sprintf("%s/person_ids_%s.json.gz", e.base, day.Format("01_02_2006"))
	ctx, cancel := context.WithTimeout(ctx, exportTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := e.http.Do(req)
	if err != nil {
		return fmt.Errorf("TMDB's people export didn't answer: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("TMDB's people export for %s answered HTTP %d", day.Format(time.DateOnly), resp.StatusCode)
	}
	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return fmt.Errorf("TMDB's people export isn't gzip: %w", err)
	}
	defer gz.Close()
	lines := bufio.NewScanner(gz)
	lines.Buffer(make([]byte, 0, 4096), maxExportLine)
	for n := 1; lines.Scan(); n++ {
		var p ExportPerson
		if err := json.Unmarshal(lines.Bytes(), &p); err != nil {
			return fmt.Errorf("TMDB's people export, line %d: %w", n, err)
		}
		fn(p)
	}
	if err := lines.Err(); err != nil {
		return fmt.Errorf("reading TMDB's people export: %w", err)
	}
	return nil
}
