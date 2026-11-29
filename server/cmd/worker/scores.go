package main

import (
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"movienight/server/internal/catalog"
	"movienight/server/internal/clients"
	"movienight/server/internal/config"
	"movienight/server/internal/jobs"
	"movienight/server/internal/scores"
	"movienight/server/internal/settings"
)

// scoresFiller is the background fill of outside scores (internal/scores),
// with the search catalog as its last phase when there is a catalog.
func scoresFiller(cfg *config.Config, pool *pgxpool.Pool, cl *clients.Set, st *settings.Service, log *slog.Logger) *scores.Filler {
	var keys scores.CatalogKeys
	if cfg.CatalogEnabled {
		keys = catalog.New(cfg, pool, cl, log).Keys
	} else if cfg.MDBListEnabled() && cfg.ScoresFillShare > 0 {
		log.Info("scores fill: the search catalog is off (CATALOG_ENABLED false); the fill stops after the titles Movie Night keeps")
	}
	return scores.NewFiller(pool, cl.MDBList, st, cfg.ScoresFillShare, keys, log)
}

// scoresFillJob: hourly, the outside scores filled ahead of time. A run goes
// on until every title is fresh or the day's share of MDBList's allowance
// is used; MDBList's day starts at midnight UTC and the hourly runs are on
// UTC hours, so the first run of its new day is at 00:17 UTC. Caught up at
// start when the hour's run was missed: the share is spread over the day
// anyway, and a restart costs nothing (the count is kept in Postgres).
func scoresFillJob(cfg *config.Config, s *services, off func(name, why string)) []jobs.Job {
	switch {
	case !cfg.MDBListEnabled():
		off("scores-fill", "MDBLIST_API_KEY is not set")
	case cfg.ScoresFillShare == 0:
		off("scores-fill", "SCORES_FILL_SHARE is 0")
	default:
		return []jobs.Job{{Name: "scores-fill", Schedule: jobs.Every{Interval: time.Hour, Offset: 17 * time.Minute},
			MaxLate: time.Hour, Run: s.scores.Run}}
	}
	return nil
}
