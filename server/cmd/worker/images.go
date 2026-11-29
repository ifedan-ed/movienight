package main

import (
	"log/slog"

	"movienight/server/internal/clients"
	"movienight/server/internal/config"
	"movienight/server/internal/images"
	"movienight/server/internal/settings"
	"movienight/server/internal/store"
)

// imageFiller is the image-fill job's work: the same picture store the api
// serves (one folder, IMAGE_DIR, mounted into both), filled in from the
// library, the titles Movie Night keeps and, with CATALOG_ENABLED, the
// search catalog. Its folder is checked at each run (Filler.Fill), so a
// missing volume shows in the job's run record and the log.
func imageFiller(cfg *config.Config, q *store.Queries, st *settings.Service, cl *clients.Set, log *slog.Logger) *images.Filler {
	pics := images.New(cfg.Images.Dir, cfg.Images.MaxBytes, func() images.Fetcher { return cl.TMDBImages }, log)
	var catalog images.Catalog
	if cfg.CatalogEnabled {
		catalog = cl.Meili
	}
	return images.NewFiller(pics, q, st, catalog, cfg.Images.FillPerSecond, log)
}
