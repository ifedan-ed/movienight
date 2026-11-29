package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Media is the API's and the worker's side of the media libraries: where
// the media service is and the secret both ends share. Both empty: there
// are no libraries on this install (Jellyfin may still be).
type Media struct {
	// MEDIA_URL: the media service's address as the API reaches it
	// (http://media:8100 in the shipped compose file, or another machine's).
	URL string
	// MEDIA_SECRET: shared with the media service; every call carries it.
	Secret string
	// MEDIA_PUBLIC_URL: the media service's public address (an origin, such
	// as https://media.example.com) when the browser fetches library files
	// straight from it; the API still signs every play's ticket. Empty:
	// library files pass through the API's stream proxy.
	PublicURL string
}

// Enabled reports whether libraries are on.
func (m Media) Enabled() bool { return m.URL != "" }

// Direct reports whether the browser fetches library files straight from
// the media service (MEDIA_PUBLIC_URL).
func (m Media) Direct() bool { return m.PublicURL != "" }

// PublicOrigin is MEDIA_PUBLIC_URL's origin as a browser names it (for the
// site's Content-Security-Policy); "" when unset.
func (m Media) PublicOrigin() string {
	if m.PublicURL == "" {
		return ""
	}
	o, _ := origin(m.PublicURL) // checked when read
	return o
}

func (r *reader) media() Media {
	m := Media{URL: strings.TrimRight(r.optional("MEDIA_URL"), "/"), Secret: r.optional("MEDIA_SECRET")}
	if (m.URL == "") != (m.Secret == "") {
		r.fail("MEDIA_URL and MEDIA_SECRET must be set together (or both left out for no media libraries)")
	}
	r.absoluteURL("MEDIA_URL", m.URL)
	if m.Secret != "" && len(m.Secret) < 16 {
		r.fail("MEDIA_SECRET must be at least 16 characters")
	}
	m.PublicURL = strings.TrimRight(r.optional("MEDIA_PUBLIC_URL"), "/")
	if m.PublicURL != "" {
		if m.URL == "" {
			r.fail("MEDIA_PUBLIC_URL needs MEDIA_URL and MEDIA_SECRET (it is the same media service's public address)")
		}
		if _, err := origin(m.PublicURL); err != nil {
			r.fail("MEDIA_PUBLIC_URL " + err.Error())
		}
	}
	return m
}

// origin checks v is a bare http(s) origin (scheme://host[:port], no path,
// query or user) and returns it in lower case, as a browser writes it in
// Origin and as CSP and CORS compare it.
func origin(v string) (string, error) {
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("must be an http(s) address, not %q", v)
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", fmt.Errorf("must be an origin only (scheme://host[:port], no path), not %q", v)
	}
	return strings.ToLower(u.Scheme + "://" + u.Host), nil
}

// MediaService is the media command's own settings (cmd/media). It reads
// nothing else: it runs next to the files, often on another machine, and
// needs neither the database nor Valkey.
type MediaService struct {
	// MEDIA_SECRET: the same value as the API's.
	Secret string
	// MEDIA_LIBRARIES: the folders the service may read, as it sees them
	// (comma-separated full paths, e.g. /media). A library's folders must be
	// inside one of them; nothing outside is ever opened.
	Libraries []string
	// MEDIA_CACHE_DIR: transcoded segments and extracted subtitles and
	// fonts. Default: movienight-media in the system's temporary folder.
	CacheDir string
	// MEDIA_MAX_TRANSCODES: transcodes at once (a picture encoded again);
	// one more is refused with "try again in a moment". Default 2.
	MaxTranscodes int
	// MEDIA_PROBE_WORKERS: files ffprobe reads at once while scanning.
	// Default 4.
	ProbeWorkers int
	// MEDIA_HWACCEL: none (default), vaapi, qsv or nvenc.
	HWAccel string
	// MEDIA_HWACCEL_DEVICE: the GPU render node for vaapi and qsv.
	// Default /dev/dri/renderD128.
	HWDevice string
	// MEDIA_ALLOWED_ORIGIN: the site's origin (the API's PUBLIC_URL, e.g.
	// https://movies.example.com) when browsers fetch library files
	// straight from here (the API's MEDIA_PUBLIC_URL). Set, the public
	// stream route (/stream/) is served and answers that origin only;
	// empty, it is not served and only the API's calls are.
	AllowedOrigin string
}

// LoadMediaService reads the media command's settings through lookup.
func LoadMediaService(lookup func(string) (string, bool)) (*MediaService, error) {
	r := reader{lookup: lookup}
	m := &MediaService{Secret: r.required("MEDIA_SECRET")}
	if m.Secret != "" && len(m.Secret) < 16 {
		r.fail("MEDIA_SECRET must be at least 16 characters")
	}
	for _, d := range r.list("MEDIA_LIBRARIES", false) {
		if !filepath.IsAbs(d) {
			r.fail(fmt.Sprintf("MEDIA_LIBRARIES: %q is not a full path", d))
			continue
		}
		m.Libraries = append(m.Libraries, filepath.Clean(d))
	}
	if len(m.Libraries) == 0 {
		r.fail("MEDIA_LIBRARIES is required and not set (the folders the media service may read, e.g. /media)")
	}
	m.CacheDir = r.withDefault("MEDIA_CACHE_DIR", filepath.Join(os.TempDir(), "movienight-media"))
	m.MaxTranscodes = r.positive("MEDIA_MAX_TRANSCODES", 2)
	m.ProbeWorkers = r.positive("MEDIA_PROBE_WORKERS", 4)
	m.HWAccel = strings.ToLower(r.withDefault("MEDIA_HWACCEL", "none"))
	if !slices.Contains([]string{"none", "vaapi", "qsv", "nvenc"}, m.HWAccel) {
		r.fail(fmt.Sprintf("MEDIA_HWACCEL must be none, vaapi, qsv or nvenc, not %q", m.HWAccel))
	}
	m.HWDevice = r.withDefault("MEDIA_HWACCEL_DEVICE", "/dev/dri/renderD128")
	if v := strings.TrimRight(r.optional("MEDIA_ALLOWED_ORIGIN"), "/"); v != "" {
		o, err := origin(v)
		if err != nil {
			r.fail("MEDIA_ALLOWED_ORIGIN " + err.Error())
		}
		m.AllowedOrigin = o
	}
	if len(r.problems) > 0 {
		return nil, errors.New("settings are not usable:\n  - " + strings.Join(r.problems, "\n  - "))
	}
	return m, nil
}
