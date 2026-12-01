package updates

import (
	"bytes"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"

	"movienight/server/internal/apierr"
)

// Handler answers phones. It needs no sign-in: an app asks for updates
// before anyone signs in, and what it gets is signed, so nothing between
// the server and the phone can change it unnoticed. The bundle is the
// app's own code, published in full (AGPL).
type Handler struct {
	store *Store
	log   *slog.Logger
}

// NewHandler builds the handler on the store.
func NewHandler(store *Store, log *slog.Logger) *Handler { return &Handler{store: store, log: log} }

// Register adds GET /updates/manifest and GET /updates/assets/{hash}.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+ManifestPath, h.manifest)
	mux.HandleFunc("GET "+AssetPrefix+"{hash}", h.asset)
}

// Response formats a manifest request can get (content negotiation).
const (
	formatNone = iota
	formatMultipart
	formatJSON
)

// manifest answers the update request of the spec. The phone names its
// platform, runtime and channel in headers; it gets the newest update or
// directive published for exactly those, or 204 when there is nothing new
// for it.
func (h *Handler) manifest(w http.ResponseWriter, r *http.Request) {
	hdr := w.Header()
	// The common response headers go on every answer, the 204 included:
	// the client reads expo-protocol-version to accept a 204 as "nothing
	// new" (FileDownloader.parseRemoteUpdateResponse). A manifest must
	// never be cached: the next one would be missed.
	hdr.Set("expo-protocol-version", ProtocolVersion)
	hdr.Set("expo-sfv-version", SFVVersion)
	hdr.Set("Cache-Control", "private, max-age=0")
	hdr.Set("Vary", "Accept, expo-platform, expo-runtime-version, expo-channel-name, expo-current-update-id, expo-embedded-update-id")

	if v := r.Header.Get("expo-protocol-version"); v != ProtocolVersion {
		// Version 0 clients (SDK 45 and older) and anything else: the spec
		// says 406 for a protocol this server does not answer.
		apierr.Write(w, apierr.New(http.StatusNotAcceptable, "this server speaks expo-protocol-version 1"))
		return
	}
	platform := r.Header.Get("expo-platform")
	runtime := r.Header.Get("expo-runtime-version")
	// The channel is sent as a request header the build carries
	// (updates.requestHeaders, which `eas build` and our release lanes set
	// from the build's profile). There is no default channel: a build that
	// doesn't say which line it is on is a build mistake, and guessing
	// "production" would hand it updates made for other builds.
	channel := r.Header.Get("expo-channel-name")
	switch {
	case !ValidPlatform(platform):
		apierr.Write(w, apierr.New(http.StatusBadRequest, "expo-platform must be ios or android"))
		return
	case !ValidRuntime(runtime):
		apierr.Write(w, apierr.New(http.StatusBadRequest, "expo-runtime-version is missing or not printable"))
		return
	case !ValidChannel(channel):
		apierr.Write(w, apierr.New(http.StatusBadRequest, "expo-channel-name is missing or not a channel name"))
		return
	}
	format := negotiate(r.Header.Get("Accept"))
	if format == formatNone {
		apierr.Write(w, apierr.New(http.StatusNotAcceptable, "accept multipart/mixed, application/expo+json or application/json"))
		return
	}

	ctx := r.Context()
	current := strings.ToLower(r.Header.Get("expo-current-update-id"))
	embedded := strings.ToLower(r.Header.Get("expo-embedded-update-id"))
	// Recorded only for an installed build: expo-updates in a release build
	// always names the update built into it. A check by hand (curl,
	// scripts/check-update-server.mjs) names none, so it never makes a
	// runtime look installed and never unlocks a publish to it.
	if embedded != "" {
		if err := h.store.Asked(ctx, channel, platform, runtime); err != nil {
			// Only bookkeeping for `admin updates list`; the phone still gets
			// its answer.
			h.log.WarnContext(ctx, "updates: could not record the runtime asked about", "err", err)
		}
	}
	row, ok, err := h.store.Latest(ctx, channel, platform, runtime)
	if err != nil {
		h.log.ErrorContext(ctx, "updates: reading the latest update", "err", err)
		apierr.Write(w, apierr.Internal())
		return
	}
	switch {
	case !ok:
		// Nothing published for this build: it runs what it has.
		w.WriteHeader(http.StatusNoContent)
		return
	case row.Kind == KindUpdate && current == row.ID:
		// It runs this update already. A 204 instead of the same manifest
		// again saves the phone a download and a signature check.
		w.WriteHeader(http.StatusNoContent)
		return
	case row.Kind == KindRollback && current != "" && current == embedded:
		// Rolled back already: it runs the update built into the app.
		w.WriteHeader(http.StatusNoContent)
		return
	case row.Kind == KindRollback && format == formatJSON:
		// The plain JSON form carries a manifest only; the spec says 406
		// when what is due is a directive.
		apierr.Write(w, apierr.New(http.StatusNotAcceptable, "a directive is due: accept multipart/mixed"))
		return
	}

	if format == formatJSON {
		// The manifest is the whole body; its signature goes in the
		// response headers instead of a part's.
		hdr.Set("Content-Type", "application/json; charset=utf-8")
		hdr.Set("expo-signature", row.Signature)
		hdr.Set("Content-Length", strconv.Itoa(len(row.Body)))
		_, _ = w.Write(row.Body)
		return
	}

	name := "manifest"
	if row.Kind == KindRollback {
		name = "directive"
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="` + name + `"`},
		"Content-Type":        {"application/json; charset=utf-8"},
		"expo-signature":      {row.Signature},
	})
	if err == nil {
		// The exact signed bytes: the phone verifies the signature over the
		// part's body as received.
		_, err = part.Write(row.Body)
	}
	if err == nil {
		err = mw.Close()
	}
	if err != nil {
		apierr.Write(w, apierr.Internal())
		return
	}
	hdr.Set("Content-Type", "multipart/mixed; boundary="+mw.Boundary())
	hdr.Set("Content-Length", strconv.Itoa(buf.Len()))
	_, _ = w.Write(buf.Bytes())
}

// asset serves one file of an update, compressed as the phone accepts
// (Brotli, else gzip, else as it is; all made at publish), cached for a
// year: an asset's address is its hash, so it never changes.
func (h *Handler) asset(w http.ResponseWriter, r *http.Request) {
	hash := r.PathValue("hash")
	if !ValidHash(hash) {
		apierr.Write(w, apierr.NotFound())
		return
	}
	enc := pickEncoding(r.Header.Get("Accept-Encoding"))
	ctype, body, ok, err := h.store.Asset(r.Context(), hash, enc)
	switch {
	case err != nil:
		h.log.ErrorContext(r.Context(), "updates: reading an asset", "hash", hash, "err", err)
		apierr.Write(w, apierr.Internal())
		return
	case !ok:
		apierr.Write(w, apierr.NotFound())
		return
	}
	hdr := w.Header()
	hdr.Set("Content-Type", ctype)
	hdr.Set("Cache-Control", "public, max-age=31536000, immutable")
	hdr.Set("Vary", "Accept-Encoding")
	if enc != EncIdentity {
		hdr.Set("Content-Encoding", enc)
	}
	hdr.Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body)
}

// negotiate picks the manifest's form from Accept by its q values;
// multipart wins a tie, since it is the one that can carry a directive.
// No Accept at all means anything (RFC 9110), so multipart.
func negotiate(accept string) int {
	if strings.TrimSpace(accept) == "" {
		return formatMultipart
	}
	bestQ, best := 0.0, formatNone
	for _, item := range strings.Split(accept, ",") {
		mt, params, err := mime.ParseMediaType(strings.TrimSpace(item))
		if err != nil {
			continue
		}
		q := 1.0
		if v, ok := params["q"]; ok {
			if q, err = strconv.ParseFloat(v, 64); err != nil {
				continue
			}
		}
		f := formatNone
		switch mt {
		case "multipart/mixed", "multipart/*", "*/*":
			f = formatMultipart
		case "application/expo+json", "application/json":
			f = formatJSON
		}
		if f == formatNone || q <= 0 {
			continue
		}
		if q > bestQ || (q == bestQ && f == formatMultipart) {
			bestQ, best = q, f
		}
	}
	return best
}

// pickEncoding reads Accept-Encoding: br, then gzip, each only if not
// refused with q=0. Both clients send "br, gzip" or "gzip" (OkHttp adds
// gzip by itself; NSURLSession sends br and gzip).
func pickEncoding(accept string) string {
	ok := map[string]bool{}
	for _, item := range strings.Split(accept, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(item), ";")
		name = strings.ToLower(strings.TrimSpace(name))
		q := 1.0
		if k, v, found := strings.Cut(strings.TrimSpace(params), "="); found && strings.TrimSpace(k) == "q" {
			if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				q = f
			}
		}
		if name != "" && q > 0 {
			ok[name] = true
		}
	}
	switch {
	case ok["br"]:
		return EncBrotli
	case ok["gzip"]:
		return EncGzip
	}
	return EncIdentity
}
