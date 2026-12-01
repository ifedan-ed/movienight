package mediasrv

// The public stream route: a library file's bytes for the browser, straight
// from here rather than through the API's proxy (the API's MEDIA_PUBLIC_URL
// is this service's public address). The API still decides who may play
// what: it signs the ticket in the path with the media key (package
// ticket), which is checked here with one HMAC and no database, exactly as
// the proxy checks it. The ticket names the file, the plan and the play;
// of the browser's query only an external subtitle's name is used, and the
// engine checks it is one of the file's own.
//
// The answers are the proxy's: the same status for a bad or expired ticket
// (403, so the player asks for a fresh one), the same Cache-Control, Range
// and HEAD for the file, the browser's own connection as the request's
// context (a seek or a closed tab stops the read and tells the engine the
// player moved on), and a browser that stops reading is dropped after
// writeIdle. The site's pages fetch these across origins, so every answer
// names the site (MEDIA_ALLOWED_ORIGIN) as the one origin allowed to read
// it; no cookies are involved, the ticket is the whole credential.

import (
	"io"
	"net/http"
	"strings"
	"time"

	"movienight/server/internal/media/protocol"
	"movienight/server/internal/ticket"
)

// sendChunk is how much of a file one sendfile call may send before the
// write deadline moves on: a browser must take this within writeIdle
// (about 9 KB/s), and the copy stays in the kernel.
const sendChunk = 1 << 20

// Cache-Control as the API's proxy sets it: a file or playlist is asked
// for again every time; a segment, subtitle or font never changes under
// its address (the ticket is part of it).
const (
	cacheNever = "private, no-store"
	cacheLong  = "private, max-age=21600"
)

func (s *Server) registerPublic(mux *http.ServeMux) {
	// The media service holds the media key only (never the API's), so a
	// ticket the API signed for its own proxy is refused here.
	tickets := ticket.NewSigner(ticket.Keys{Media: ticket.MediaMAC(s.Secret)}, nil)
	route := protocol.StreamPrefix + "{ticket}/{path...}"
	mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) { s.public(w, r, tickets) })
	mux.HandleFunc("OPTIONS "+route, s.preflight)
}

// publicHeaders go on every answer of the public route, errors included,
// so the player can read why a request failed.
func (s *Server) publicHeaders(h http.Header) {
	// One fixed origin, not the caller's echoed back: any other site's
	// page is refused by the browser, and caches need no Vary.
	h.Set("Access-Control-Allow-Origin", s.Origin)
	// hls.js and the subtitle loaders read the length and ranges.
	h.Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
	h.Set("X-Content-Type-Options", "nosniff")
	// Opened on its own (a link, a new tab), nothing here runs as a page:
	// no script, no origin. Fetches by the player are unaffected.
	h.Set("Content-Security-Policy", "sandbox")
}

// preflight answers the browser's CORS check before a request with Range
// (a seek in a file fetched by script). It opens nothing, so it needs no
// ticket check: the GET that follows has one.
func (s *Server) preflight(w http.ResponseWriter, _ *http.Request) {
	h := w.Header()
	s.publicHeaders(h)
	h.Set("Access-Control-Allow-Methods", "GET, HEAD")
	h.Set("Access-Control-Allow-Headers", "Range, If-Range")
	h.Set("Access-Control-Max-Age", "86400")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) public(w http.ResponseWriter, r *http.Request, tickets *ticket.Signer) {
	s.publicHeaders(w.Header())
	c, err := tickets.Verify(r.PathValue("ticket"))
	if err != nil {
		// One answer for a bad and an expired ticket, as the proxy gives:
		// the player asks for a fresh one either way.
		http.Error(w, "This stream link has expired", http.StatusForbidden)
		return
	}
	part, ok := protocol.ParsePart(r.PathValue("path"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	in := call{file: c.File, plan: c.Plan, play: c.Play, at: max(c.At, 0)}
	cache := cacheLong
	if part.Kind == protocol.PartFile || part.Kind == protocol.PartPlaylist {
		cache = cacheNever
	}
	pw := &publicWriter{ResponseWriter: w, rc: http.NewResponseController(w), cache: cache}
	switch part.Kind {
	case protocol.PartFile:
		s.file(pw, r, in)
	case protocol.PartPlaylist:
		s.playlist(pw, r, in)
	case protocol.PartInit:
		s.init(pw, r, in)
	case protocol.PartSegment:
		s.segment(pw, r, in, part.N)
	case protocol.PartSubtitle:
		if name := r.URL.Query().Get(protocol.KeyName); len(name) <= protocol.MaxNameLen {
			in.name = name
		}
		s.subtitle(pw, r, in, part.N, part.Format)
	case protocol.PartFont:
		s.font(pw, r, in, part.N)
	}
}

// logPath is a request's path for the log, without a ticket: a ticket
// opens its stream for hours, so it is never written down.
func logPath(r *http.Request) string {
	if strings.HasPrefix(r.URL.Path, protocol.StreamPrefix) {
		return protocol.StreamPrefix + "…/" + r.PathValue("path")
	}
	return r.URL.Path
}

// publicWriter is the public route's ResponseWriter: Cache-Control on a
// successful answer only (a 503 for "every transcode is busy" must never
// be kept for hours), and a write deadline moved forward with every write,
// so a long film is never cut off while a browser that stops taking bytes
// lets go after writeIdle, as through the API's proxy.
type publicWriter struct {
	http.ResponseWriter
	rc    *http.ResponseController
	cache string
	wrote bool
}

func (p *publicWriter) WriteHeader(code int) {
	if !p.wrote {
		p.wrote = true
		if code < 300 || code == http.StatusNotModified {
			p.Header().Set("Cache-Control", p.cache)
		} else {
			p.Header().Set("Cache-Control", "no-store")
		}
	}
	p.ResponseWriter.WriteHeader(code)
}

func (p *publicWriter) Write(b []byte) (int, error) {
	if !p.wrote {
		p.WriteHeader(http.StatusOK)
	}
	p.extend()
	return p.ResponseWriter.Write(b)
}

// ReadFrom keeps http.ServeContent's sendfile: it hands the file to the
// connection a chunk at a time (a chunk is still a *io.LimitedReader over
// the *os.File, which is what the kernel copy needs), moving the deadline
// before each. Anything else is copied through Write.
func (p *publicWriter) ReadFrom(src io.Reader) (int64, error) {
	if !p.wrote {
		p.WriteHeader(http.StatusOK)
	}
	lr, limited := src.(*io.LimitedReader)
	rf, direct := p.ResponseWriter.(io.ReaderFrom)
	if !limited || !direct {
		return io.Copy(writerOnly{p}, src)
	}
	var total int64
	for lr.N > 0 {
		p.extend()
		n := min(lr.N, sendChunk)
		got, err := rf.ReadFrom(&io.LimitedReader{R: lr.R, N: n})
		lr.N -= got
		total += got
		if err != nil || got < n {
			// An error, or the file ended early.
			return total, err
		}
	}
	return total, nil
}

// extend moves the write deadline. ErrNotSupported (a writer without
// deadlines, as in tests) is fine: that writer has no timeout to escape.
func (p *publicWriter) extend() { _ = p.rc.SetWriteDeadline(time.Now().Add(writeIdle)) }

// Unwrap lets http.ResponseController reach the real writer.
func (p *publicWriter) Unwrap() http.ResponseWriter { return p.ResponseWriter }

// writerOnly hides ReadFrom, so io.Copy uses Write.
type writerOnly struct{ io.Writer }
