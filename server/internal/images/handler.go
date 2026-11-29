package images

import (
	"bytes"
	"errors"
	"io/fs"
	"net/http"
	"time"

	"movienight/server/internal/apierr"
)

// Cache lifetimes of the answers. A picture is immutable (a changed one
// gets a new name at TMDB), so it is cached for a year without asking
// again. A name TMDB doesn't know stays unknown, but is cached only an
// hour in case TMDB was briefly wrong; a failed fetch is not cached at all,
// so the next page view tries again.
const (
	cacheKept    = "public, max-age=31536000, immutable"
	cacheMissing = "public, max-age=3600"
)

// Register adds GET /img/{size}/{name}. It needs no sign-in: TMDB's
// pictures are public, and the digest emails load them from mail clients
// that have no session.
func (s *Store) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+Route+"{size}/{name}", s.serve)
}

// serve answers from disk when the picture is kept: one open and one stat,
// no database, no Valkey. A miss fetches it from TMDB once (Get) and
// answers with those bytes.
func (s *Store) serve(w http.ResponseWriter, r *http.Request) {
	size, name := r.PathValue("size"), r.PathValue("name")
	if !Valid(size, name) {
		apierr.Write(w, apierr.NotFound())
		return
	}
	h := w.Header()
	if f, err := s.Open(size, name); err == nil {
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			apierr.Write(w, apierr.Internal())
			return
		}
		h.Set("Content-Type", contentType(name))
		h.Set("Cache-Control", cacheKept)
		// ServeContent answers conditional and range requests and copies the
		// file to the connection without reading it into memory.
		http.ServeContent(w, r, "", info.ModTime(), f)
		return
	} else if !errors.Is(err, fs.ErrNotExist) {
		s.log.ErrorContext(r.Context(), "a kept picture could not be read", "file", size+"/"+name, "err", err)
		apierr.Write(w, apierr.Internal())
		return
	}

	body, err := s.Get(r.Context(), size, name)
	switch {
	case errors.Is(err, ErrNoPicture):
		h.Set("Cache-Control", cacheMissing)
		apierr.Write(w, apierr.NotFound())
		return
	case err != nil:
		// No fallback to TMDB's own address: the page shows its "no picture"
		// look, and the next view asks again.
		s.log.WarnContext(r.Context(), "a picture could not be fetched from TMDB", "file", size+"/"+name, "err", err)
		h.Set("Cache-Control", "no-store")
		apierr.Write(w, apierr.New(http.StatusBadGateway, "TMDB didn't send this picture; try again later"))
		return
	}
	h.Set("Content-Type", contentType(name))
	h.Set("Cache-Control", cacheKept)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}
