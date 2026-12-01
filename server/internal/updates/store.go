package updates

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is the updates' tables (migration 0036). Plain pgx rather than
// sqlc: the queries are few, live only here, and two of them pick a column
// by the request's encoding.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore builds the store on an open pool.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Row is one app_updates row: an update or a directive, as signed.
type Row struct {
	ID        string
	Channel   string
	Platform  string
	Runtime   string
	Kind      string
	Body      []byte
	Signature string
	Message   string
	Commit    string
	CreatedAt time.Time
}

// StoredFile is a file to keep with its compressed copies (publish.go
// makes them).
type StoredFile struct {
	Hash        string
	ContentType string
	Body        []byte
	Gzip        []byte
	Brotli      []byte
}

// Save stores a row and its files in one transaction, so a phone can never
// see a manifest whose files are not there yet. A file already stored (the
// same hash from an earlier update) is kept as it is: its bytes are the
// same by definition.
func (s *Store) Save(ctx context.Context, row Row, files []StoredFile) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, f := range files {
			if _, err := tx.Exec(ctx, `
				INSERT INTO app_update_assets (hash, content_type, size, body, body_gzip, body_br)
				VALUES ($1, $2, $3, $4, $5, $6)
				ON CONFLICT (hash) DO NOTHING`,
				f.Hash, f.ContentType, len(f.Body), f.Body, f.Gzip, f.Brotli); err != nil {
				return fmt.Errorf("storing %s: %w", f.Hash, err)
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO app_updates (id, channel, platform, runtime_version, kind, body, signature, message, git_commit, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			row.ID, row.Channel, row.Platform, row.Runtime, row.Kind, row.Body, row.Signature, row.Message, row.Commit, row.CreatedAt); err != nil {
			return err
		}
		for _, f := range files {
			if _, err := tx.Exec(ctx, `INSERT INTO app_update_files (update_id, hash) VALUES ($1, $2) ON CONFLICT DO NOTHING`, row.ID, f.Hash); err != nil {
				return err
			}
		}
		return nil
	})
}

// Latest is the newest row for a channel, platform and runtime: what a
// phone asking with them is told. ok is false when nothing was published.
func (s *Store) Latest(ctx context.Context, channel, platform, runtime string) (Row, bool, error) {
	var r Row
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, kind, body, signature, created_at
		FROM app_updates
		WHERE channel = $1 AND platform = $2 AND runtime_version = $3
		ORDER BY created_at DESC, id DESC
		LIMIT 1`, channel, platform, runtime).Scan(&r.ID, &r.Kind, &r.Body, &r.Signature, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Row{}, false, nil
	}
	r.Channel, r.Platform, r.Runtime = channel, platform, runtime
	return r, err == nil, err
}

// Encodings of a stored file.
const (
	EncIdentity = ""
	EncGzip     = "gzip"
	EncBrotli   = "br"
)

// Asset reads one file in the encoding asked for. ok is false for a hash
// nothing published.
func (s *Store) Asset(ctx context.Context, hash, enc string) (contentType string, body []byte, ok bool, err error) {
	col := map[string]string{EncIdentity: "body", EncGzip: "body_gzip", EncBrotli: "body_br"}[enc]
	if col == "" {
		return "", nil, false, fmt.Errorf("encoding %q", enc)
	}
	// col comes from the fixed map above, never from the request.
	err = s.pool.QueryRow(ctx, `SELECT content_type, `+col+` FROM app_update_assets WHERE hash = $1`, hash).Scan(&contentType, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, false, nil
	}
	return contentType, body, err == nil, err
}

// Asked records that a phone asked about a runtime. It writes at most
// once every ten minutes per channel, platform and runtime, so a busy app
// costs a read, not a write, on most starts.
func (s *Store) Asked(ctx context.Context, channel, platform, runtime string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO app_update_runtimes (channel, platform, runtime_version) VALUES ($1, $2, $3)
		ON CONFLICT (channel, platform, runtime_version) DO UPDATE SET last_seen = now()
		WHERE app_update_runtimes.last_seen < now() - interval '10 minutes'`, channel, platform, runtime)
	return err
}

// LastAsked is when a phone last asked about this runtime; ok is false if
// none ever did.
func (s *Store) LastAsked(ctx context.Context, channel, platform, runtime string) (time.Time, bool, error) {
	var t time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT last_seen FROM app_update_runtimes
		WHERE channel = $1 AND platform = $2 AND runtime_version = $3`, channel, platform, runtime).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return t, err == nil, err
}

// Line is one channel, platform and runtime: its newest row (if any) and
// when phones last asked (if they did). `admin updates list` prints these.
type Line struct {
	Channel, Platform, Runtime string
	Latest                     *Row
	Updates                    int
	LastAsked                  *time.Time
}

// Lines lists every channel, platform and runtime that has an update or
// that phones asked about, newest activity first.
func (s *Store) Lines(ctx context.Context) ([]Line, error) {
	rows, err := s.pool.Query(ctx, `
		WITH latest AS (
			SELECT DISTINCT ON (channel, platform, runtime_version)
				channel, platform, runtime_version, id::text AS id, kind, message, git_commit, created_at,
				count(*) OVER (PARTITION BY channel, platform, runtime_version) AS n
			FROM app_updates
			ORDER BY channel, platform, runtime_version, created_at DESC, id DESC
		)
		SELECT coalesce(l.channel, r.channel), coalesce(l.platform, r.platform), coalesce(l.runtime_version, r.runtime_version),
			l.id, l.kind, l.message, l.git_commit, l.created_at, coalesce(l.n, 0), r.last_seen
		FROM latest l
		FULL JOIN app_update_runtimes r
			ON r.channel = l.channel AND r.platform = l.platform AND r.runtime_version = l.runtime_version
		ORDER BY greatest(l.created_at, r.last_seen) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Line
	for rows.Next() {
		var ln Line
		var id, kind, msg, commit *string
		var created *time.Time
		if err := rows.Scan(&ln.Channel, &ln.Platform, &ln.Runtime, &id, &kind, &msg, &commit, &created, &ln.Updates, &ln.LastAsked); err != nil {
			return nil, err
		}
		if id != nil {
			ln.Latest = &Row{ID: *id, Kind: *kind, Message: *msg, Commit: *commit, CreatedAt: *created,
				Channel: ln.Channel, Platform: ln.Platform, Runtime: ln.Runtime}
		}
		out = append(out, ln)
	}
	return out, rows.Err()
}

// Prune keeps the newest keep rows of every channel, platform and runtime,
// deletes the rest, then deletes the files no remaining update uses. It
// returns how many rows and files went. A phone only ever fetches the
// newest manifest's files, so files of older updates are safe to drop
// (the spec's "never change or remove an asset" is about a URL changing
// under a manifest a phone may still be reading, which a kept update's
// files never do).
func (s *Store) Prune(ctx context.Context, keep int) (updates, files int64, err error) {
	if keep < 1 {
		return 0, 0, errors.New("keep at least 1 update per line")
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			DELETE FROM app_updates WHERE id IN (
				SELECT id FROM (
					SELECT id, row_number() OVER (PARTITION BY channel, platform, runtime_version ORDER BY created_at DESC, id DESC) AS n
					FROM app_updates
				) ranked WHERE n > $1)`, keep)
		if err != nil {
			return err
		}
		updates = tag.RowsAffected()
		tag, err = tx.Exec(ctx, `
			DELETE FROM app_update_assets a
			WHERE NOT EXISTS (SELECT 1 FROM app_update_files f WHERE f.hash = a.hash)`)
		files = tag.RowsAffected()
		return err
	})
	return updates, files, err
}

// Delete removes one row by id (and, through Prune's second step on the
// next prune, its files). Deleting the newest update of a line makes the
// one before it current again; phones that already run the deleted one
// keep it until something newer comes (use rollback to take it away).
func (s *Store) Delete(ctx context.Context, id string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM app_updates WHERE id = $1::uuid`, id)
	return tag.RowsAffected() == 1, err
}
