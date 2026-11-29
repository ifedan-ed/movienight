package config

import (
	"fmt"
	"path/filepath"
)

// Images is Movie Night's own store of TMDB's pictures (internal/images):
// browsers and the apps load posters and backdrops from this server, which
// fetches each from TMDB once and keeps it on disk, and the worker slowly
// fills the store in ahead of time.
type Images struct {
	// IMAGE_DIR: the folder that holds the pictures, writable by the api and
	// the worker (docker-compose.yml sets /images, a named volume of its
	// own). Required, with no default: a guessed folder inside the
	// container would silently fill its writable layer and vanish with it.
	Dir string
	// IMAGE_STORE_MAX_GB: the store's disk budget, in GB (10^9 bytes).
	// Reached, the fill-in stops and browsing passes new pictures through
	// without keeping them. Default 50: the whole search catalog at the
	// fill-in's sizes is about 30 GB, the rest is room for the sizes only
	// browsing asks for.
	MaxBytes int64
	// IMAGE_FILL_ENABLED: the worker's background fill-in (default true).
	// Off, pictures are still kept as people browse.
	FillEnabled bool
	// IMAGE_FILL_PER_SECOND: the most pictures the fill-in fetches from TMDB
	// a second (default 3), so it never competes with people browsing.
	FillPerSecond int
}

// imagesMaxGB is IMAGE_STORE_MAX_GB's documented default (docs/limits.md).
const imagesMaxGB = 50

func (r *reader) images() Images {
	im := Images{
		Dir:           r.required("IMAGE_DIR"),
		MaxBytes:      int64(r.positive("IMAGE_STORE_MAX_GB", imagesMaxGB)) * 1_000_000_000,
		FillEnabled:   r.boolean("IMAGE_FILL_ENABLED", true),
		FillPerSecond: r.positive("IMAGE_FILL_PER_SECOND", 3),
	}
	if im.Dir != "" && !filepath.IsAbs(im.Dir) {
		// A relative folder would depend on the directory the process was
		// started in, which differs between the api, the worker and admin.
		r.fail(fmt.Sprintf("IMAGE_DIR must be an absolute folder path (e.g. /images), not %q", im.Dir))
	}
	return im
}
