package stream

import (
	"net/http"
	"net/url"
	"strconv"

	"movienight/server/internal/apierr"
	"movienight/server/internal/media/protocol"
	"movienight/server/internal/ticket"
)

// HLSQuery is what the media service's HLS routes (and Prepare) are told
// of a play, all from its ticket: the file, the plan, the play and where
// the player is expected to start.
func HLSQuery(c ticket.Claims) url.Values {
	hls := url.Values{protocol.KeyFile: {c.File}, protocol.KeyPlan: {c.Plan}, protocol.KeyPlay: {c.Play}}
	if c.At > 0 {
		hls.Set(protocol.KeyAt, strconv.Itoa(c.At))
	}
	return hls
}

// libraryTarget maps a path under a library ticket (protocol.ParsePart,
// the same shapes the media service's public route takes) to the media
// service's route for it. The file, the plan and the play come from the
// ticket alone; of the browser's query only an external subtitle's name is
// passed on, and the media service checks it is one of the file's own.
func (p *Proxy) libraryTarget(c ticket.Claims, rel string, query url.Values) (*url.URL, kind, bool) {
	part, ok := protocol.ParsePart(rel)
	if !ok {
		return nil, 0, false
	}
	file := url.Values{protocol.KeyFile: {c.File}}
	hls := HLSQuery(c)
	switch part.Kind {
	case protocol.PartFile:
		return p.media.Target(protocol.File, file), kindFile, true
	case protocol.PartPlaylist:
		return p.media.Target(protocol.Playlist, hls), kindPlaylist, true
	case protocol.PartInit:
		return p.media.Target(protocol.Init, hls), kindSegment, true
	case protocol.PartSegment:
		return p.media.Target(protocol.SegmentDir+strconv.Itoa(part.N)+".m4s", hls), kindSegment, true
	case protocol.PartSubtitle:
		if name := query.Get(protocol.KeyName); name != "" && len(name) <= protocol.MaxNameLen {
			file.Set(protocol.KeyName, name)
		}
		return p.media.Target(protocol.SubtitleDir+strconv.Itoa(part.N)+"."+part.Format, file), kindSubtitle, true
	case protocol.PartFont:
		return p.media.Target(protocol.FontDir+strconv.Itoa(part.N), file), kindAttachment, true
	}
	return nil, 0, false
}

// library serves a library ticket from the media service, as the Jellyfin
// side does from Jellyfin: Range passed through, the browser's own
// context, so a closed tab or a seek stops the upstream read at once.
func (p *Proxy) library(w http.ResponseWriter, r *http.Request, c ticket.Claims) {
	if p.media == nil {
		apierr.Write(w, apierr.NotFound())
		return
	}
	target, k, ok := p.libraryTarget(c, r.PathValue("path"), r.URL.Query())
	if !ok {
		apierr.Write(w, apierr.NotFound())
		return
	}
	method := http.MethodGet
	if r.Method == http.MethodHead && k == kindFile {
		method = http.MethodHead
	}
	req, err := http.NewRequestWithContext(r.Context(), method, target.String(), nil)
	if err != nil {
		apierr.Write(w, apierr.Internal())
		return
	}
	p.media.Authorize(req)
	for _, h := range []string{"Range", "If-Range"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	resp, err := p.client.Do(req)
	if err != nil {
		if r.Context().Err() == nil {
			p.log.WarnContext(r.Context(), "stream: the media service didn't answer", "err", err)
		}
		apierr.Write(w, apierr.New(http.StatusBadGateway, "The media service didn't answer"))
		return
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		apierr.Write(w, apierr.NotFound())
		return
	case resp.StatusCode == http.StatusServiceUnavailable:
		// Every transcode slot is taken (MEDIA_MAX_TRANSCODES).
		w.Header().Set("Retry-After", "10")
		apierr.Write(w, apierr.New(http.StatusServiceUnavailable, "Too many films are being converted right now. Try again in a moment."))
		return
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		p.log.WarnContext(r.Context(), "stream: the media service refused the call (MEDIA_SECRET, or a folder outside MEDIA_LIBRARIES)",
			"status", resp.StatusCode)
		apierr.Write(w, apierr.New(http.StatusBadGateway, "The media service refused the stream"))
		return
	case resp.StatusCode >= 400:
		p.log.WarnContext(r.Context(), "stream: the media service failed", "status", resp.StatusCode, "path", target.Path)
		apierr.Write(w, apierr.New(http.StatusBadGateway, "The media service couldn't send the stream (HTTP "+strconv.Itoa(resp.StatusCode)+")"))
		return
	}
	p.pass(w, r, resp, k, method)
}

// LibraryPrefix is where a library play's addresses start: the media
// service's public route when publicURL (MEDIA_PUBLIC_URL) is set, so the
// browser fetches the bytes straight from the machine with the files,
// else this proxy (Prefix). The paths after the ticket are the same.
func LibraryPrefix(publicURL string) string {
	if publicURL == "" {
		return Prefix
	}
	return publicURL + protocol.StreamPrefix
}

// LibraryHLSURL is a library file's HLS playlist under a ticket.
func LibraryHLSURL(prefix, tk string) string { return prefix + tk + "/main.m3u8" }

// ExternalSubtitleURL is a library file's external subtitle under a ticket:
// its track index, and its name next to the video for the media service.
func ExternalSubtitleURL(prefix, tk string, index int, format, name string) string {
	return SubtitleURL(prefix, tk, index, format) + "?" + url.Values{protocol.KeyName: {name}}.Encode()
}
