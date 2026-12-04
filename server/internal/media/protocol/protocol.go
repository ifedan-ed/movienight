// Package protocol is the contract between the API and the media service:
// the routes, the query keys and how a call proves it comes from the API.
// Both sides import it, so a route is spelled once.
//
// Every route under /v1/ takes "Authorization: Bearer <MEDIA_SECRET>". A
// browser reaches a library file's bytes in one of two ways, chosen by the
// API's MEDIA_PUBLIC_URL:
//
//   - through the API's stream proxy (unset): the proxy checks the ticket
//     and calls the /v1/ routes with the file, plan and play from it;
//   - straight from the media service (set): under StreamPrefix, the one
//     public part of the media service, which checks the ticket itself
//     (package ticket) and answers only the site's origin
//     (MEDIA_ALLOWED_ORIGIN).
//
// The paths under a ticket (Part) are the same either way, so the player
// sees the same addresses on another host.
package protocol

import (
	"crypto/subtle"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// Routes of the media service.
const (
	Health      = "/healthz"
	Scan        = "/v1/scan" // POST scan.Request -> NDJSON scan.Event lines
	File        = "/v1/file" // GET/HEAD the file itself, with Range
	Playlist    = "/v1/hls/main.m3u8"
	Init        = "/v1/hls/init.mp4"
	SegmentDir  = "/v1/hls/"         // + "<n>.m4s"
	SubtitleDir = "/v1/subtitles/"   // + "<stream index>.<vtt|ass>"; ?name= for an external file
	FontDir     = "/v1/attachments/" // + "<stream index>"
	Prepare     = "/v1/prepare"      // POST with Playlist's query: start the play's ffmpeg before the player asks
	Stop        = "/v1/stop"         // POST ?play=: end the play's ffmpeg jobs
	Status      = "/v1/status"       // GET engine.Status

	// StreamPrefix + "<ticket>/<part>": a library file's bytes for the
	// browser, checked by the ticket alone. The only prefix a reverse
	// proxy in front of the media service should pass on.
	StreamPrefix = "/stream/"
)

// Query keys.
const (
	KeyFile = "file" // the video's path on the media machine
	KeyPlan = "plan" // plan.Plan.String()
	KeyPlay = "play" // the Movie Night play (play_sessions.id)
	KeyName = "name" // an external subtitle's name next to the video
	KeyAt   = "at"   // where the player is expected to start, whole seconds (ticket.Claims.At)
)

// Authorize sets the shared secret on a request to the media service.
func Authorize(r *http.Request, secret string) { r.Header.Set("Authorization", "Bearer "+secret) }

// Authorized checks a request carries the shared secret, in constant time.
func Authorized(r *http.Request, secret string) bool {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && secret != "" && subtle.ConstantTimeCompare([]byte(got), []byte(secret)) == 1
}

// PartKind is what a path under a library ticket asks for.
type PartKind int

// The parts of a library play.
const (
	PartFile     PartKind = iota // "stream" or "stream.<ext>": the file itself, with Range
	PartPlaylist                 // "main.m3u8"
	PartInit                     // "hls/init.mp4"
	PartSegment                  // "hls/<n>.m4s"
	PartSubtitle                 // "subtitles/<index>.<vtt|ass>"; ?name= for a file beside the video
	PartFont                     // "attachments/<index>"
)

// Part is one parsed path under a library ticket. The media service
// writes its playlists with these relative names, so they need no
// rewriting on either route.
type Part struct {
	Kind   PartKind
	N      int    // the segment number, or the subtitle's or font's stream index
	Format string // a subtitle's: "vtt" or "ass"
}

var (
	partFileRe     = regexp.MustCompile(`^stream(\.[A-Za-z0-9]{1,8})?$`)
	partSegmentRe  = regexp.MustCompile(`^hls/(\d{1,6})\.m4s$`)
	partSubtitleRe = regexp.MustCompile(`^subtitles/(\d{1,4})\.(vtt|ass)$`)
	partFontRe     = regexp.MustCompile(`^attachments/(\d{1,4})$`)
)

// ParsePart reads a path under a library ticket. Only these shapes exist;
// anything else is not served.
func ParsePart(rel string) (Part, bool) {
	switch {
	case partFileRe.MatchString(rel):
		return Part{Kind: PartFile}, true
	case rel == "main.m3u8":
		return Part{Kind: PartPlaylist}, true
	case rel == "hls/init.mp4":
		return Part{Kind: PartInit}, true
	case partSegmentRe.MatchString(rel):
		n, _ := strconv.Atoi(partSegmentRe.FindStringSubmatch(rel)[1])
		return Part{Kind: PartSegment, N: n}, true
	case partSubtitleRe.MatchString(rel):
		m := partSubtitleRe.FindStringSubmatch(rel)
		n, _ := strconv.Atoi(m[1])
		return Part{Kind: PartSubtitle, N: n, Format: m[2]}, true
	case partFontRe.MatchString(rel):
		n, _ := strconv.Atoi(partFontRe.FindStringSubmatch(rel)[1])
		return Part{Kind: PartFont, N: n}, true
	}
	return Part{}, false
}

// MaxNameLen caps an external subtitle's name taken from a browser's query.
const MaxNameLen = 500
