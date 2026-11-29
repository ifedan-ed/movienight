package arr

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/valkey-io/valkey-go"
	"golang.org/x/sync/errgroup"

	"movienight/server/internal/clients"
	"movienight/server/internal/rw/schema"
	"movienight/server/internal/titles"
)

// LibraryTTL is how old the films-and-shows map may get before a page view
// refreshes it. A pull reads Radarr's and Sonarr's whole lists (megabytes
// for a big library), so it is not done often; what changes quickly is the
// queue (QueueTTL), and a request made here, or a title page read live,
// updates its own title at once (Put).
const LibraryTTL = 2 * time.Minute

// QueueTTL is how old the queue map may get. Two small calls, so often.
const QueueTTL = 20 * time.Second

// lockTTL bounds a pull that died half way: another replica may pull after.
const lockTTL = 2 * time.Minute

// part is one of the two maps: its hash, the hash a pull fills before it
// replaces the map in one step (so a page never reads half a pull), the
// time of the last complete pull, and the lock one puller holds.
type part struct{ hash, fresh, at, lock string }

var (
	libraryPart = part{hash: "arr:library", fresh: "arr:library:new", at: "arr:library:at", lock: "arr:library:lock"}
	queuePart   = part{hash: "arr:queue", fresh: "arr:queue:new", at: "arr:queue:at", lock: "arr:queue:lock"}
)

// queued is one title's downloads in the queue map: the folded progress and
// the seasons being downloaded.
type queued struct {
	Progress *schema.Progress `json:"p,omitempty"`
	Seasons  []int            `json:"n,omitempty"`
}

// Map is the shared status of every title Radarr and Sonarr have (see the
// package comment). Its clients are read per call: tests swap them.
type Map struct {
	kv      valkey.Client
	clients *clients.Set
	log     *slog.Logger
	now     func() time.Time
	// LibraryTTL and QueueTTL are the two maps' ages (the constants; a
	// test sets 0 to pull on every read).
	LibraryTTL, QueueTTL time.Duration
}

// NewMap makes the map.
func NewMap(kv valkey.Client, cl *clients.Set, log *slog.Logger) *Map {
	return &Map{kv: kv, clients: cl, log: log, now: time.Now, LibraryTTL: LibraryTTL, QueueTTL: QueueTTL}
}

func (m *Map) enabled() bool { return m.clients.Radarr.Enabled() || m.clients.Sonarr.Enabled() }

// Get is the status of the titles with these keys ("movie:603"); a title
// neither has is left out. Either map older than its TTL is pulled again by
// one replica: in the background when a map exists (this page is served
// from the one before), now when there is none yet. Radarr, Sonarr or
// Valkey trouble leaves cards without a status (logged): the page still
// loads.
func (m *Map) Get(ctx context.Context, keys []string) map[string]Media {
	out := map[string]Media{}
	if !m.enabled() || len(keys) == 0 {
		return out
	}
	m.maybeRefresh(ctx, libraryPart, m.LibraryTTL, m.pullLibrary)
	m.maybeRefresh(ctx, queuePart, m.QueueTTL, m.pullQueue)
	cmds := valkey.Commands{
		m.kv.B().Hmget().Key(libraryPart.hash).Field(keys...).Build(),
		m.kv.B().Hmget().Key(queuePart.hash).Field(keys...).Build(),
	}
	res := m.kv.DoMulti(ctx, cmds...)
	lib, err := res[0].ToArray()
	if err != nil {
		m.log.WarnContext(ctx, "title status read failed", "err", err)
		return out
	}
	q, qerr := res[1].ToArray()
	for i, v := range lib {
		s, err := v.ToString()
		if err != nil {
			continue // nil: neither has the title
		}
		var md Media
		if json.Unmarshal([]byte(s), &md) != nil {
			continue
		}
		if qerr == nil {
			if qs, err := q[i].ToString(); err == nil {
				md = withQueue(md, qs)
			}
		}
		out[keys[i]] = md
	}
	return out
}

// withQueue lays a title's queue entry over its library entry: downloading
// with its progress, and so its seasons. A film that has a file stays
// available while a better copy downloads.
func withQueue(md Media, raw string) Media {
	var q queued
	if json.Unmarshal([]byte(raw), &q) != nil {
		return md
	}
	if md.Status != Available {
		md.Status, md.Progress = Downloading, q.Progress
	}
	if len(q.Seasons) > 0 {
		seasons := make(map[int]string, len(md.Seasons)+len(q.Seasons))
		for n, w := range md.Seasons {
			seasons[n] = w
		}
		for _, n := range q.Seasons {
			seasons[n] = Downloading
		}
		md.Seasons = seasons
	}
	return md
}

func (m *Map) maybeRefresh(ctx context.Context, p part, ttl time.Duration, pull func(context.Context) (map[string]string, error)) {
	at, err := m.kv.Do(ctx, m.kv.B().Get().Key(p.at).Build()).AsInt64()
	missing := err != nil
	if !missing && m.now().Sub(time.UnixMilli(at)) <= ttl {
		return
	}
	if missing {
		m.refresh(ctx, p, pull)
		return
	}
	go m.refresh(context.WithoutCancel(ctx), p, pull)
}

// refresh pulls one map, if no other replica is at it, into a new hash
// renamed over the old one when complete.
//
// The library map keeps one rule: a pull that brought nothing never
// replaces it. Radarr and Sonarr answering "nothing" while titles were
// known is far likelier a hiccup (a restart) than an emptied library, and
// the map also holds entries just written by Put (a request made here),
// which replacing it would lose. An empty queue is the normal case, so the
// queue map is simply emptied.
func (m *Map) refresh(ctx context.Context, p part, pull func(context.Context) (map[string]string, error)) {
	got, err := m.kv.Do(ctx, m.kv.B().Set().Key(p.lock).Value("1").Nx().Ex(lockTTL).Build()).ToString()
	if err != nil || got != "OK" {
		return // another replica is pulling (or Valkey is down: logged by the read)
	}
	defer m.kv.Do(context.WithoutCancel(ctx), m.kv.B().Del().Key(p.lock).Build())
	// Emptied before the pull, not after: Put writes into it while the lock
	// is held, and those entries must survive into the new map.
	_ = m.kv.Do(ctx, m.kv.B().Del().Key(p.fresh).Build()).Error()
	fields, err := pull(ctx)
	if err != nil {
		// Stamped as pulled anyway, so the next try waits a TTL: with
		// Radarr down, every page would otherwise wait on its timeout.
		m.log.WarnContext(ctx, "Radarr/Sonarr status pull failed; the map before is kept", "map", p.hash, "err", err)
		m.stamp(ctx, p)
		return
	}
	switch {
	case len(fields) > 0:
		cmd := m.kv.B().Hset().Key(p.fresh).FieldValue()
		for k, v := range fields {
			cmd = cmd.FieldValue(k, v)
		}
		res := m.kv.DoMulti(ctx,
			cmd.Build(),
			m.kv.B().Rename().Key(p.fresh).Newkey(p.hash).Build())
		for _, r := range res {
			if err := r.Error(); err != nil {
				m.log.WarnContext(ctx, "title status map write failed", "map", p.hash, "err", err)
				return
			}
		}
	case p == queuePart:
		if err := m.kv.Do(ctx, m.kv.B().Del().Key(p.hash).Build()).Error(); err != nil {
			m.log.WarnContext(ctx, "title status map write failed", "map", p.hash, "err", err)
			return
		}
	}
	m.stamp(ctx, p)
}

func (m *Map) stamp(ctx context.Context, p part) {
	_ = m.kv.Do(ctx, m.kv.B().Set().Key(p.at).Value(fmt.Sprint(m.now().UnixMilli())).Build()).Error()
}

// pullLibrary reads Radarr's films and Sonarr's shows, the two at once,
// into map fields. Either failing fails the pull (the map before is kept
// whole rather than losing one half). A show Sonarr has no TMDB id for
// can't be keyed, and is left out.
func (m *Map) pullLibrary(ctx context.Context) (map[string]string, error) {
	r, s := m.clients.Radarr, m.clients.Sonarr
	var movies []clients.RadarrMovie
	var series []clients.SonarrSeries
	g, gctx := errgroup.WithContext(ctx)
	if r.Enabled() {
		g.Go(func() (err error) { movies, err = r.Movies(gctx); return err })
	}
	if s.Enabled() {
		g.Go(func() (err error) { series, err = s.AllSeries(gctx); return err })
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(movies)+len(series))
	for _, mv := range movies {
		if mv.TMDBID > 0 {
			out[titles.Key("movie", mv.TMDBID)] = encode(MovieMedia(mv, nil))
		}
	}
	for _, sr := range series {
		if sr.TMDBID > 0 {
			out[titles.Key("tv", sr.TMDBID)] = encode(SeriesMedia(sr, nil))
		}
	}
	return out, nil
}

// pullQueue reads both queues into map fields, keyed by title. The queues
// name Radarr's and Sonarr's own ids, so they are turned into TMDB keys
// through the library map (a download of a title added a moment ago, not
// in the map yet, shows from the next library pull).
func (m *Map) pullQueue(ctx context.Context) (map[string]string, error) {
	r, s := m.clients.Radarr, m.clients.Sonarr
	var rq, sq []clients.QueueItem
	g, gctx := errgroup.WithContext(ctx)
	if r.Enabled() {
		g.Go(func() (err error) { rq, err = r.Queue(gctx); return err })
	}
	if s.Enabled() {
		g.Go(func() (err error) { sq, err = s.Queue(gctx); return err })
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	if len(rq)+len(sq) == 0 {
		return nil, nil
	}
	ids, err := m.arrIDs(ctx)
	if err != nil {
		return nil, err
	}
	byKey := map[string][]clients.QueueItem{}
	for _, q := range rq {
		if k, ok := ids[arrID{"movie", q.MovieID}]; ok {
			byKey[k] = append(byKey[k], q)
		}
	}
	for _, q := range sq {
		if k, ok := ids[arrID{"tv", q.SeriesID}]; ok {
			byKey[k] = append(byKey[k], q)
		}
	}
	out := make(map[string]string, len(byKey))
	for k, items := range byKey {
		q := queued{Progress: Progress(items)}
		if strings.HasPrefix(k, "tv:") {
			seen := map[int]bool{}
			for _, it := range items {
				if !seen[it.SeasonNumber] {
					seen[it.SeasonNumber] = true
					q.Seasons = append(q.Seasons, it.SeasonNumber)
				}
			}
		}
		raw, _ := json.Marshal(q)
		out[k] = string(raw)
	}
	return out, nil
}

type arrID struct {
	media string
	id    int
}

// arrIDs maps Radarr's and Sonarr's ids to title keys, from the library
// map (one HGETALL of a hash of a few thousand short fields, once per
// queue pull, and only when something is downloading).
func (m *Map) arrIDs(ctx context.Context) (map[arrID]string, error) {
	all, err := m.kv.Do(ctx, m.kv.B().Hgetall().Key(libraryPart.hash).Build()).AsStrMap()
	if err != nil {
		return nil, err
	}
	out := make(map[arrID]string, len(all))
	for k, v := range all {
		var md Media
		if json.Unmarshal([]byte(v), &md) != nil || md.ID == 0 {
			continue
		}
		media, _, ok := titles.Split(k)
		if ok {
			out[arrID{media, md.ID}] = k
		}
	}
	return out, nil
}

func encode(md Media) string {
	md.Progress = nil // the queue map carries it
	b, _ := json.Marshal(md)
	return string(b)
}

// putScript writes one entry into the library map and, while a pull is
// under way (its lock is held), into the pull's new hash too: the pull may
// have read Radarr before the request was made, and renaming its hash over
// the map would otherwise drop the entry just written.
// KEYS: map, new hash, lock. ARGV: field, value.
var putScript = valkey.NewLuaScript(`
redis.call('HSET', KEYS[1], ARGV[1], ARGV[2])
if redis.call('EXISTS', KEYS[3]) == 1 then redis.call('HSET', KEYS[2], ARGV[1], ARGV[2]) end
return 1`)

// Put sets one title's library entry (after a request made here, or a live
// read on its page), so every card shows it at once rather than after the
// next pull.
func (m *Map) Put(ctx context.Context, key string, md Media) {
	p := libraryPart
	err := putScript.Exec(ctx, m.kv, []string{p.hash, p.fresh, p.lock}, []string{key, encode(md)}).Error()
	if err != nil {
		m.log.WarnContext(ctx, "title status map write failed", "err", err)
	}
}
