// Package images is Movie Night's own store of TMDB's pictures. Browsers,
// the phone app and the digest emails load posters, backdrops, stills,
// photos and logos from this server (/img/{size}/{file}) instead of from
// image.tmdb.org: a picture is fetched from TMDB the first time anyone
// asks for it, kept on disk, and served from there ever after, and the
// worker fills the store in ahead of time, slowly (Filler).
//
// TMDB's file names are content-addressed (a new picture gets a new name),
// so a kept file never goes stale and every answer can be cached by
// browsers for a year. Only TMDB's file names at the sizes Movie Night
// shows are accepted, so the route can be neither an open proxy nor a way
// to fill the disk: anything else is a 404 without a call to TMDB.
package images

import (
	"regexp"
	"strings"
)

// Route is where the pictures are served: Route + size + TMDB's path
// ("/img/w342" + "/kqjL17yufvn9OVLyXYpvtyrFfak.jpg").
const Route = "/img/"

// sizes are TMDB's sizes that something in Movie Night shows, and nothing
// else (TMDB has more, "original" among them, which can be 10 MB):
//
//   - w92: watch providers' logos (the title page);
//   - w154: small posters in lists (search, history, requests, profiles);
//   - w185: people's photos, posters in the digests, the lists page's
//     stacks, the finished-playing screen;
//   - w300: episode stills (the season page);
//   - w342: poster cards and the title page's poster;
//   - w780: landscape cards (Up next, Continue watching) and the title
//     page's hero without a backdrop;
//   - w1280: backdrops (Home's hero, the title page, the player);
//   - h632: a person's page photo.
//
// A size added to a client must be added here too, or its pictures 404
// (TestEveryImageSizeTheClientsUseIsServed checks the website's and the
// phone app's code).
var sizes = map[string]bool{"w92": true, "w154": true, "w185": true, "w300": true, "w342": true,
	"w780": true, "w1280": true, "h632": true}

// nameRe is a TMDB picture file name: letters and digits (TMDB's are 27
// to 32 of them) and .jpg or .png. No dots, slashes or anything else, so
// a name can never leave its folder. SVG (some logos at "original") is
// refused: served from this origin, an SVG could carry script.
var nameRe = regexp.MustCompile(`^[A-Za-z0-9]{2,64}\.(jpg|png)$`)

// Valid reports whether size/name is a picture this server serves.
func Valid(size, name string) bool { return sizes[size] && nameRe.MatchString(name) }

// URL is the address of TMDB's picture path ("/abc.jpg", as TMDB's
// answers and the titles table hold it) at size, on this server: a path
// for the website and the API, prefixed with base (PUBLIC_URL) for an
// email or a video element that needs a whole address. "" when there is no
// picture.
func URL(base, size, tmdbPath string) string {
	if tmdbPath == "" {
		return ""
	}
	return base + Route + size + "/" + strings.TrimPrefix(tmdbPath, "/")
}

// contentType is the media type a kept file is served with, from its
// extension (Valid allows only these two).
func contentType(name string) string {
	if strings.HasSuffix(name, ".png") {
		return "image/png"
	}
	return "image/jpeg"
}
