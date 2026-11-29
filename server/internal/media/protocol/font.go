package protocol

import (
	"path/filepath"
	"strings"
)

// FontType says whether an attachment of a video (its mimetype and filename
// tags, both written by whoever made the file) is a font, and the
// Content-Type to serve it with. The type always comes from this fixed
// list, never from the tag itself: a file tagged text/html served as-is
// from the site's own address would be a page whose script the site's CSP
// lets run. Anything that isn't a font is not served at all (the player
// asks only for fonts, for styled subtitles).
func FontType(mime, name string) (string, bool) {
	m := strings.ToLower(strings.TrimSpace(mime))
	switch strings.ToLower(filepath.Ext(name)) {
	case ".ttf", ".ttc":
		return "font/ttf", true
	case ".otf":
		return "font/otf", true
	case ".woff":
		return "font/woff", true
	case ".woff2":
		return "font/woff2", true
	}
	switch m {
	case "font/ttf", "font/sfnt", "font/collection", "application/x-truetype-font", "application/x-font-ttf",
		"application/font-sfnt", "application/x-font-truetype":
		return "font/ttf", true
	case "font/otf", "application/vnd.ms-opentype", "application/x-font-otf", "application/x-font-opentype":
		return "font/otf", true
	case "font/woff", "application/font-woff":
		return "font/woff", true
	case "font/woff2":
		return "font/woff2", true
	}
	return "", false
}

// SafeFontType is the Content-Type a stream proxy sends a font attachment
// on with, from the upstream's own Content-Type: a font type from the list
// above, or a type no browser renders (application/octet-stream).
func SafeFontType(upstream string) string {
	if t, ok := FontType(strings.SplitN(upstream, ";", 2)[0], ""); ok {
		return t
	}
	return "application/octet-stream"
}
