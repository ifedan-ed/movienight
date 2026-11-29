// Package agerating turns a title's certification (TMDB's release_dates for
// films, content_ratings for shows) into one number a kid profile's limit
// can be compared with: the youngest age the rating is meant for.
//
// Ratings differ by country, so the region's own rating is read first
// (WATCH_REGION, as the title page shows it), then the US one, which TMDB
// has for nearly every title. A rating this package does not know counts as
// no rating: a kid profile never sees an unrated title, so guessing an age
// for an unknown label would be the unsafe way round.
package agerating

import (
	"strconv"
	"strings"
)

// Limits are the ages a kid profile's limit can be set to (users.max_age), as
// the website offers them. 18 is never one: an adult rating is no kid's.
var Limits = []int{0, 7, 10, 13, 16}

// ValidLimit reports whether n is one of Limits.
func ValidLimit(n int) bool {
	for _, l := range Limits {
		if l == n {
			return true
		}
	}
	return false
}

// byCountry maps a country's ratings to ages. Labels are upper-cased and
// trimmed before the lookup. A country missing here, or a label missing
// from its map, falls through to plain numbers ("12", "16+") in Age.
var byCountry = map[string]map[string]int{
	// Films (MPA) and TV (the TV Parental Guidelines) share one map: their
	// labels never clash.
	"US": {"G": 0, "PG": 8, "PG-13": 13, "R": 17, "NC-17": 18,
		"TV-Y": 0, "TV-Y7": 7, "TV-Y7-FV": 7, "TV-G": 0, "TV-PG": 8, "TV-14": 14, "TV-MA": 17},
	"GB": {"U": 0, "UC": 0, "PG": 8, "12": 12, "12A": 12, "15": 15, "18": 18, "R18": 18},
	"IE": {"G": 0, "PG": 8, "12A": 12, "15A": 15, "16": 16, "18": 18},
	"CA": {"G": 0, "PG": 8, "14A": 14, "18A": 18, "R": 18, "A": 18, "C": 0, "C8": 8, "14+": 14, "18+": 18},
	"AU": {"G": 0, "PG": 8, "M": 15, "MA15+": 15, "MA 15+": 15, "R18+": 18, "X18+": 18, "C": 0, "P": 0, "AV15+": 15},
	"NZ": {"G": 0, "PG": 8, "M": 16, "R13": 13, "R15": 15, "R16": 16, "R18": 18, "RP13": 13, "RP16": 16, "RP18": 18},
	"NG": {"G": 0, "PG": 8, "12": 12, "12A": 12, "15": 15, "18": 18, "RE": 18},
	"FR": {"U": 0, "TP": 0, "10": 10, "12": 12, "16": 16, "18": 18},
	"NL": {"AL": 0, "6": 6, "9": 9, "12": 12, "14": 14, "16": 16, "18": 18},
	"BR": {"L": 0, "10": 10, "12": 12, "14": 14, "16": 16, "18": 18},
	"IN": {"U": 0, "UA": 12, "U/A": 12, "UA 7+": 7, "UA 13+": 13, "UA 16+": 16, "A": 18, "S": 18},
}

// Age is the age a certification is meant for in a country, and false when
// it is empty or unknown. Plain numbers ("6", "12", "16+", "FSK 16") read as
// that age in any country (Germany's FSK, Spain, Italy, the Nordics and many
// more number their ratings), within 0 to 21.
func Age(country, cert string) (int, bool) {
	c := strings.ToUpper(strings.TrimSpace(cert))
	if c == "" || c == "NR" || c == "NOT RATED" || c == "UNRATED" {
		return 0, false
	}
	if m, ok := byCountry[strings.ToUpper(country)]; ok {
		if a, ok := m[c]; ok {
			return a, true
		}
	}
	c = strings.TrimPrefix(c, "FSK")
	c = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(c, "+"), "+"))
	if n, err := strconv.Atoi(c); err == nil && n >= 0 && n <= 21 {
		return min(n, 18), true
	}
	return 0, false
}

// FromTMDB reads a title's age from TMDB's details answer. read is false when
// the answer carries no certifications at all (a list or search result, or
// a details call made without them): the caller then leaves what it stored
// alone. read true with age nil: TMDB has no rating this package knows for
// the region or the US.
func FromTMDB(d map[string]any, media, region string) (age *int, read bool) {
	key, field := "release_dates", "certification"
	if media == "tv" {
		key, field = "content_ratings", "rating"
	}
	block, ok := d[key].(map[string]any)
	if !ok {
		return nil, false
	}
	results, _ := block["results"].([]any)
	certs := map[string][]string{} // country -> its labels, in TMDB's order
	for _, x := range results {
		r, _ := x.(map[string]any)
		country, _ := r["iso_3166_1"].(string)
		if media == "tv" {
			if s, _ := r[field].(string); s != "" {
				certs[country] = append(certs[country], s)
			}
			continue
		}
		dates, _ := r["release_dates"].([]any)
		for _, y := range dates {
			rd, _ := y.(map[string]any)
			if s, _ := rd[field].(string); s != "" {
				certs[country] = append(certs[country], s)
			}
		}
	}
	for _, country := range []string{strings.ToUpper(region), "US"} {
		for _, c := range certs[country] {
			if a, ok := Age(country, c); ok {
				return &a, true
			}
		}
	}
	return nil, true
}

// Cert is the certification label the title page shows for the region,
// else nil (the region's first non-empty one, as TMDB lists them).
func Cert(d map[string]any, media, region string) *string {
	key, field := "release_dates", "certification"
	if media == "tv" {
		key, field = "content_ratings", "rating"
	}
	block, _ := d[key].(map[string]any)
	results, _ := block["results"].([]any)
	for _, x := range results {
		r, _ := x.(map[string]any)
		if r["iso_3166_1"] != region {
			continue
		}
		if media == "tv" {
			if s, _ := r[field].(string); s != "" {
				return &s
			}
			continue
		}
		dates, _ := r["release_dates"].([]any)
		for _, y := range dates {
			rd, _ := y.(map[string]any)
			if s, _ := rd[field].(string); s != "" {
				return &s
			}
		}
	}
	return nil
}

// Allowed reports whether a title of age (nil: no known rating) may be shown
// to a profile whose limit is maxAge (nil: no limit, an adult's profile).
func Allowed(maxAge *int16, age *int) bool {
	if maxAge == nil {
		return true
	}
	return age != nil && *age <= int(*maxAge)
}
