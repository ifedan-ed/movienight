package config

import (
	"fmt"
	"strconv"
	"strings"
)

// Arr is Radarr's or Sonarr's settings (<NAME>_URL, _API_KEY,
// _ROOT_FOLDER, _QUALITY_PROFILE): all four or none. Requests for films
// need Radarr, for shows Sonarr; either may be left out, and that kind of
// title then can't be requested.
//
// The root folder and the quality profile are named outright, with no
// default and no "the first one Radarr lists": a request must land where
// the owner said, and `admin arr check` lists the choices.
type Arr struct {
	URL            string
	APIKey         string
	RootFolder     string // the path as Radarr/Sonarr shows it, e.g. /data/movies
	QualityProfile int    // the profile's id
}

// Enabled reports whether the service is set up.
func (a Arr) Enabled() bool { return a.URL != "" }

func (r *reader) arr(prefix string) Arr {
	a := Arr{
		URL:        strings.TrimRight(r.optional(prefix+"_URL"), "/"),
		APIKey:     r.optional(prefix + "_API_KEY"),
		RootFolder: r.optional(prefix + "_ROOT_FOLDER"),
	}
	profile := r.optional(prefix + "_QUALITY_PROFILE")
	names := fmt.Sprintf("%[1]s_URL, %[1]s_API_KEY, %[1]s_ROOT_FOLDER and %[1]s_QUALITY_PROFILE", prefix)
	if set := countSet(a.URL, a.APIKey, a.RootFolder, profile); set != 0 && set != 4 {
		r.fail(names + " must be set together (or all left out)")
		return Arr{}
	}
	if a.URL == "" {
		return a
	}
	r.absoluteURL(prefix+"_URL", a.URL)
	if !strings.HasPrefix(a.RootFolder, "/") && !strings.Contains(a.RootFolder, `:\`) {
		r.fail(fmt.Sprintf("%s_ROOT_FOLDER must be a folder path as %s shows it (e.g. /data/media), not %q", prefix, title(prefix), a.RootFolder))
	}
	n, err := strconv.Atoi(profile)
	if err != nil || n < 1 {
		r.fail(fmt.Sprintf("%s_QUALITY_PROFILE must be the profile's id (a whole number; `admin arr check` lists them), not %q", prefix, profile))
	}
	a.QualityProfile = n
	return a
}

// title is "Radarr" for "RADARR".
func title(prefix string) string { return prefix[:1] + strings.ToLower(prefix[1:]) }
