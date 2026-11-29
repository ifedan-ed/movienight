package agerating

import "testing"

func TestAgeReadsEachCountrysLabelsAndPlainNumbers(t *testing.T) {
	cases := []struct {
		country, cert string
		age           int
		ok            bool
	}{
		{"US", "PG-13", 13, true},
		{"US", "tv-y7", 7, true},
		{"US", "R", 17, true},
		{"GB", "12A", 12, true},
		{"DE", "16", 16, true},
		{"DE", "FSK 6", 6, true},
		{"ES", "+13", 13, true},
		{"SE", "15+", 15, true},
		{"AU", "MA15+", 15, true},
		{"NG", "RE", 18, true},
		{"US", "", 0, false},
		{"US", "NR", 0, false},
		{"XX", "Banned", 0, false},
		{"US", "99", 0, false},
	}
	for _, c := range cases {
		got, ok := Age(c.country, c.cert)
		if got != c.age || ok != c.ok {
			t.Errorf("Age(%q, %q) = %d, %v; want %d, %v", c.country, c.cert, got, ok, c.age, c.ok)
		}
	}
}

func movie(byCountry map[string]string) map[string]any {
	var results []any
	for c, cert := range byCountry {
		results = append(results, map[string]any{"iso_3166_1": c,
			"release_dates": []any{map[string]any{"certification": ""}, map[string]any{"certification": cert}}})
	}
	return map[string]any{"release_dates": map[string]any{"results": results}}
}

func TestFromTMDBPrefersTheRegionThenTheUS(t *testing.T) {
	a, read := FromTMDB(movie(map[string]string{"DE": "12", "US": "R"}), "movie", "DE")
	if !read || a == nil || *a != 12 {
		t.Fatalf("DE first: %v %v", a, read)
	}
	a, read = FromTMDB(movie(map[string]string{"US": "PG"}), "movie", "DE")
	if !read || a == nil || *a != 8 {
		t.Fatalf("US fallback: %v %v", a, read)
	}
	// Ratings only elsewhere: read, but no age (a kid never sees it).
	a, read = FromTMDB(movie(map[string]string{"JP": "G"}), "movie", "DE")
	if !read || a != nil {
		t.Fatalf("no usable rating: %v %v", a, read)
	}
	// No certifications in the answer at all: not read.
	if _, read = FromTMDB(map[string]any{"id": 1.0}, "movie", "US"); read {
		t.Fatal("an answer without release_dates counted as read")
	}
	show := map[string]any{"content_ratings": map[string]any{"results": []any{
		map[string]any{"iso_3166_1": "US", "rating": "TV-Y7"}}}}
	if a, read = FromTMDB(show, "tv", "US"); !read || a == nil || *a != 7 {
		t.Fatalf("show: %v %v", a, read)
	}
}

func TestAllowed(t *testing.T) {
	ten := int16(10)
	pg, r := 8, 17
	if !Allowed(nil, nil) || !Allowed(nil, &r) {
		t.Fatal("an adult's profile has no limit")
	}
	if !Allowed(&ten, &pg) || Allowed(&ten, &r) || Allowed(&ten, nil) {
		t.Fatal("a kid's limit: PG in, R and unrated out")
	}
	if !ValidLimit(13) || ValidLimit(18) || ValidLimit(12) {
		t.Fatal("limits")
	}
}
