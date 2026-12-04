// Package mediasrv is the media service's HTTP side (cmd/media): scans,
// the file itself, HLS, subtitles and fonts, and the play stop, each on a
// route of package protocol behind the shared secret; and, when
// MEDIA_ALLOWED_ORIGIN is set, the same bytes for the browser under a
// ticket the API signed (public.go).
//
// It reads only files inside its media folders (MEDIA_LIBRARIES), whatever
// a caller asks for: the secret or the ticket proves the API sent the
// call, the folders bound what even the API can reach.
package mediasrv

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"movienight/server/internal/media/engine"
	"movienight/server/internal/media/plan"
	"movienight/server/internal/media/protocol"
	"movienight/server/internal/media/scan"
)

// Server serves the media service's routes.
type Server struct {
	Secret  string
	Allowed []string // MEDIA_LIBRARIES
	// Origin is MEDIA_ALLOWED_ORIGIN: the site (the API's PUBLIC_URL
	// origin) whose pages fetch library files straight from here. Empty:
	// the public stream route is not served, and every byte goes through
	// the API's proxy.
	Origin  string
	Scanner *scan.Scanner
	Engine  *engine.Engine
	Log     *slog.Logger
}

// maxScanRequest caps a scan's body: the known files of a big library
// (100,000 files at ~200 bytes each is 20 MB).
const maxScanRequest = 64 << 20

// writeIdle: a scan line the API does not take for this long ends the
// scan, and a browser on the public route that takes no bytes for this
// long is dropped, as the API's proxy drops one (the server itself has no
// write timeout: a film is a long answer).
const writeIdle = 2 * time.Minute

var (
	segmentRe  = regexp.MustCompile(`^(\d{1,6})\.m4s$`)
	subtitleRe = regexp.MustCompile(`^(\d{1,5})\.(vtt|ass)$`)
	fontRe     = regexp.MustCompile(`^(\d{1,5})$`)
)

// call is one request's inputs: from the query on the API's routes, from
// the ticket on the browser's (public.go). The file is checked against the
// media folders either way.
type call struct {
	file string // the video's path
	plan string // plan.Plan.String()
	play string // the Movie Night play
	name string // an external subtitle's name; "" for an embedded one
	at   int    // where the player is expected to start, seconds (ticket.Claims.At)
}

func queryCall(r *http.Request) call {
	q := r.URL.Query()
	at, _ := strconv.Atoi(q.Get(protocol.KeyAt))
	return call{file: q.Get(protocol.KeyFile), plan: q.Get(protocol.KeyPlan), play: q.Get(protocol.KeyPlay), name: q.Get(protocol.KeyName), at: max(at, 0)}
}

// Handler is every route.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+protocol.Health, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("POST "+protocol.Scan, s.auth(s.scan))
	mux.HandleFunc("GET "+protocol.File, s.auth(func(w http.ResponseWriter, r *http.Request) { s.file(w, r, queryCall(r)) }))
	mux.HandleFunc("GET "+protocol.Playlist, s.auth(func(w http.ResponseWriter, r *http.Request) { s.playlist(w, r, queryCall(r)) }))
	mux.HandleFunc("GET "+protocol.Init, s.auth(func(w http.ResponseWriter, r *http.Request) { s.init(w, r, queryCall(r)) }))
	mux.HandleFunc("GET "+protocol.SegmentDir+"{name}", s.auth(func(w http.ResponseWriter, r *http.Request) {
		m := segmentRe.FindStringSubmatch(r.PathValue("name"))
		if m == nil {
			http.NotFound(w, r)
			return
		}
		n, _ := strconv.Atoi(m[1])
		s.segment(w, r, queryCall(r), n)
	}))
	mux.HandleFunc("GET "+protocol.SubtitleDir+"{name}", s.auth(func(w http.ResponseWriter, r *http.Request) {
		m := subtitleRe.FindStringSubmatch(r.PathValue("name"))
		if m == nil {
			http.NotFound(w, r)
			return
		}
		index, _ := strconv.Atoi(m[1])
		s.subtitle(w, r, queryCall(r), index, m[2])
	}))
	mux.HandleFunc("GET "+protocol.FontDir+"{name}", s.auth(func(w http.ResponseWriter, r *http.Request) {
		m := fontRe.FindStringSubmatch(r.PathValue("name"))
		if m == nil {
			http.NotFound(w, r)
			return
		}
		index, _ := strconv.Atoi(m[1])
		s.font(w, r, queryCall(r), index)
	}))
	mux.HandleFunc("POST "+protocol.Prepare, s.auth(func(w http.ResponseWriter, r *http.Request) { s.prepare(w, r, queryCall(r)) }))
	mux.HandleFunc("POST "+protocol.Stop, s.auth(s.stop))
	mux.HandleFunc("GET "+protocol.Status, s.auth(func(w http.ResponseWriter, _ *http.Request) {
		// The folders too: the Libraries page offers them when adding one.
		writeJSON(w, struct {
			engine.Status
			Folders []string `json:"folders"`
		}{s.Engine.Status(), s.Allowed})
	}))
	if s.Origin != "" {
		s.registerPublic(mux)
	}
	return mux
}

func (s *Server) auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !protocol.Authorized(r, s.Secret) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h(w, r)
	}
}

// fileParam is the call's video, refused unless it is a file inside the
// media folders.
func (s *Server) fileParam(w http.ResponseWriter, c call) (string, bool) {
	f := c.file
	if f == "" || !filepath.IsAbs(f) {
		http.Error(w, "no file", http.StatusBadRequest)
		return "", false
	}
	f = filepath.Clean(f)
	inside := false
	for _, a := range s.Allowed {
		if scan.Under(f, a) {
			inside = true
		}
	}
	if !inside || !scan.VideoExts[strings.ToLower(filepath.Ext(f))] {
		http.Error(w, "outside the media folders", http.StatusForbidden)
		return "", false
	}
	return f, true
}

func (s *Server) request(w http.ResponseWriter, c call) (engine.Request, bool) {
	f, ok := s.fileParam(w, c)
	if !ok {
		return engine.Request{}, false
	}
	p, err := plan.Parse(c.plan)
	if err != nil || p.Mode == plan.Direct {
		http.Error(w, "bad plan", http.StatusBadRequest)
		return engine.Request{}, false
	}
	if c.play == "" || len(c.play) > 64 {
		http.Error(w, "no play", http.StatusBadRequest)
		return engine.Request{}, false
	}
	return engine.Request{File: f, Plan: p, Play: c.play, At: float64(c.at)}, true
}

// scan streams a scan's events as JSON lines, flushed one by one.
func (s *Server) scan(w http.ResponseWriter, r *http.Request) {
	var req scan.Request
	if err := json.NewDecoder(io.LimitReader(r.Body, maxScanRequest)).Decode(&req); err != nil {
		http.Error(w, "the scan request isn't JSON", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	rc := http.NewResponseController(w)
	bw := bufio.NewWriter(w)
	enc := json.NewEncoder(bw)
	err := s.Scanner.Scan(r.Context(), req, func(e scan.Event) error {
		_ = rc.SetWriteDeadline(time.Now().Add(writeIdle))
		if err := enc.Encode(e); err != nil {
			return err
		}
		if err := bw.Flush(); err != nil {
			return err
		}
		return rc.Flush()
	})
	if err != nil && r.Context().Err() == nil {
		s.Log.Warn("media: scan stopped", "err", err)
	}
}

// file is the video itself, with Range (http.ServeContent): seeking in a
// direct play is the browser asking for another range.
func (s *Server) file(w http.ResponseWriter, r *http.Request, c call) {
	f, ok := s.fileParam(w, c)
	if !ok {
		return
	}
	fh, err := os.Open(f)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", contentType(f))
	// The writer is passed as it is, so the copy can use sendfile (the
	// public route's writer keeps that: publicWriter.ReadFrom).
	http.ServeContent(w, r, filepath.Base(f), st.ModTime(), fh)
}

func contentType(f string) string {
	switch strings.ToLower(filepath.Ext(f)) {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	case ".mkv":
		return "video/x-matroska"
	}
	return "application/octet-stream"
}

func (s *Server) playlist(w http.ResponseWriter, r *http.Request, c call) {
	req, ok := s.request(w, c)
	if !ok {
		return
	}
	body, err := s.Engine.Playlist(r.Context(), req)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body)
}

func (s *Server) init(w http.ResponseWriter, r *http.Request, c call) {
	req, ok := s.request(w, c)
	if !ok {
		return
	}
	path, err := s.Engine.Init(r.Context(), req)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	serveFile(w, r, path, "video/mp4")
}

func (s *Server) segment(w http.ResponseWriter, r *http.Request, c call, n int) {
	req, ok := s.request(w, c)
	if !ok {
		return
	}
	path, err := s.Engine.Segment(r.Context(), req, n)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	serveFile(w, r, path, "video/iso.segment")
}

// subtitle is an embedded track (index, as WebVTT or ASS), or with
// c.name the subtitle file of that name beside the video, which the
// engine checks is one of the video's own.
func (s *Server) subtitle(w http.ResponseWriter, r *http.Request, c call, index int, format string) {
	f, ok := s.fileParam(w, c)
	if !ok {
		return
	}
	ctype := "text/vtt; charset=utf-8"
	if format == "ass" {
		ctype = "text/x-ssa; charset=utf-8"
	}
	if c.name != "" {
		body, err := s.Engine.External(r.Context(), f, c.name, format)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = w.Write(body)
		return
	}
	path, err := s.Engine.Subtitle(r.Context(), f, index, format)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	serveFile(w, r, path, ctype)
}

func (s *Server) font(w http.ResponseWriter, r *http.Request, c call, index int) {
	f, ok := s.fileParam(w, c)
	if !ok {
		return
	}
	path, mime, err := s.Engine.Attachment(r.Context(), f, index)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	serveFile(w, r, path, mime)
}

// prepare starts a play's ffmpeg before its player asks (engine.Prepare):
// the API calls it as it hands out the ticket. It answers once ffmpeg has
// started, never waiting for a segment.
func (s *Server) prepare(w http.ResponseWriter, r *http.Request, c call) {
	req, ok := s.request(w, c)
	if !ok {
		return
	}
	if err := s.Engine.Prepare(r.Context(), req); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	play := r.URL.Query().Get(protocol.KeyPlay)
	if play == "" {
		http.Error(w, "no play", http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]int{"stopped": s.Engine.Stop(play)})
}

// fail answers an engine error: 404 for what is not there, 503 when the
// transcodes are all taken, 502 for ffmpeg failing (logged).
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, engine.ErrNotFound):
		http.Error(w, "not found", http.StatusNotFound)
	case errors.Is(err, engine.ErrBusy):
		w.Header().Set("Retry-After", "10")
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
	case errors.Is(err, context.Canceled) || r.Context().Err() != nil:
		// The player moved on (a seek cancels the segment in flight).
	default:
		// Logged here, not answered: ffmpeg's message names files and
		// folders, and on the public route the answer goes to a browser.
		s.Log.Warn("media: request failed", "path", logPath(r), "err", err)
		http.Error(w, "the media service couldn't make the stream", http.StatusBadGateway)
	}
}

func serveFile(w http.ResponseWriter, r *http.Request, path, ctype string) {
	fh, err := os.Open(path)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", ctype)
	http.ServeContent(w, r, "", st.ModTime(), fh)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
