package home

// The row sets' rotation and
// "Because you watched" dealing, the line saying what the AI read, and
// Up next's merge.

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"movienight/server/internal/rw/schema"
)

func pool(n int, recent int, now time.Time) []seed {
	out := make([]seed, n)
	for i := range out {
		last := now.Add(-time.Duration(48+i) * time.Hour)
		if i < recent {
			last = now.Add(-time.Hour)
		}
		out[i] = seed{"movie", i, "", last}
	}
	return out
}

func ids(s []seed) []int {
	var out []int
	for _, x := range s {
		out = append(out, x.id)
	}
	return out
}

func TestBecauseSetsMixRecentAndOlderAndPinTheLastDay(t *testing.T) {
	now := time.Date(2026, 10, 2, 20, 0, 0, 0, time.UTC)
	p := pool(15, 0, now)
	want := [][]int{{0, 3, 6, 9, 12}, {1, 4, 7, 10, 13}, {2, 5, 8, 11, 14}}
	for k := 0; k < 3; k++ {
		if got := ids(becauseSet(p, k, now)); !slices.Equal(got, want[k]) {
			t.Fatal(k, got)
		}
	}
	p = pool(15, 1, now) // title 0 watched an hour ago leads every set
	for k := 0; k < 3; k++ {
		if got := becauseSet(p, k, now); got[0].id != 0 || len(got) != 5 {
			t.Fatal(k, ids(got))
		}
	}
}

func TestRotationMorningNoonNightMovesOnEachDay(t *testing.T) {
	ny, _ := time.LoadLocation("America/New_York")
	at := func(d, h int) time.Time { return time.Date(2026, 10, d, h, 0, 0, 0, ny) }
	var day1, day2 []int
	for _, h := range []int{8, 14, 21} {
		day1 = append(day1, rotationIndex(at(2, h), ny))
		day2 = append(day2, rotationIndex(at(3, h), ny))
	}
	s1, s2 := slices.Clone(day1), slices.Clone(day2)
	slices.Sort(s1)
	slices.Sort(s2)
	if !slices.Equal(s1, []int{0, 1, 2}) || !slices.Equal(s2, []int{0, 1, 2}) {
		t.Fatal(day1, day2)
	}
	for i := range day1 {
		if day2[i] != (day1[i]+1)%3 {
			t.Fatal(day1, day2)
		}
	}
	if rotationIndex(at(3, 2), ny) != rotationIndex(at(2, 23), ny) {
		t.Fatal("the small hours belong to the evening before")
	}
	nights := map[int]bool{}
	for _, d := range []int{2, 3, 4} {
		nights[rotationIndex(at(d, 21), ny)] = true
	}
	if len(nights) != 3 {
		t.Fatal(nights)
	}
	// The install's zone decides, not the server's: 03:00 UTC is still
	// the evening before in New York.
	if rotationIndex(time.Date(2026, 10, 3, 3, 0, 0, 0, time.UTC), ny) != rotationIndex(at(2, 23), ny) {
		t.Fatal("not the install's clock")
	}
}

func TestUpNextMergeIsNewestFirstOnePerTitleFirstWinsATie(t *testing.T) {
	now := time.Now()
	c := func(key string, at time.Time, own bool) upNext {
		u := upNext{at: at, own: own}
		if key != "" {
			u.item.Key = &key
		} else {
			id := "jf-only"
			u.item.JellyfinID = &id
		}
		return u
	}
	jf := []upNext{c("movie:1", now.Add(-time.Hour), false), c("movie:2", time.Time{}, false), c("", time.Time{}, false),
		c("movie:3", now.Add(-2*time.Hour), false)}
	own := []upNext{c("movie:1", now.Add(-time.Hour), true), c("movie:3", now, true), c("tv:9", now.Add(-3*time.Hour), true)}
	got := mergeUpNext(jf, own)
	var keys []string
	for _, x := range got {
		k := "jf"
		if x.item.Key != nil {
			k = *x.item.Key
		}
		keys = append(keys, k)
	}
	// Undated ones last, in the order they came.
	if want := []string{"movie:3", "movie:1", "tv:9", "movie:2", "jf"}; !slices.Equal(keys, want) {
		t.Fatal(keys)
	}
	if !got[0].own || got[1].own {
		t.Fatal("the newer one, or on a tie the first list's, is not kept")
	}
}

func TestTheWorkersNextEpisodeFoldsIntoTheRowOneCardPerShow(t *testing.T) {
	now := time.Now()
	ep := func(key string, s, e int, at time.Time, playable bool) upNext {
		u := upNext{at: at, item: schema.UpNextItem{Key: &key, Season: &s, Episode: &e, Playable: playable,
			Subtitle: episodeLine(&s, &e, nil)}}
		return u
	}
	named := func(u upNext, name string) upNext {
		u.item.Subtitle, u.named = episodeLine(u.item.Season, u.item.Episode, &name), true
		return u
	}
	inProgress := ep("tv:1", 1, 3, now.Add(-3*time.Hour), true)
	inProgress.resume = true
	merged := []upNext{
		inProgress,
		ep("tv:2", 1, 5, now.Add(-4*time.Hour), true), // a library's next: E5 (it lacks E4)
		ep("tv:3", 2, 1, now.Add(-5*time.Hour), true), // a library's next, the same as TMDB's
		ep("tv:4", 1, 2, now.Add(-6*time.Hour), true), // Jellyfin's next, E2
	}
	newOne := named(ep("tv:3", 2, 1, now.Add(-time.Hour), true), "Back")
	newOne.item.New = true
	stored := []upNext{
		named(ep("tv:1", 1, 4, now, false), "Four"),    // in progress stays
		named(ep("tv:2", 1, 4, now, false), "Missing"), // not playable: the library's card stays
		newOne, // same episode: named, marked, its activity
		named(ep("tv:4", 1, 3, now.Add(-7*time.Hour), true), "Three"), // playable too: TMDB's next replaces it
		named(ep("tv:5", 3, 1, now.Add(-2*time.Hour), false), "Ask"),  // nothing else: the request card
	}
	got := foldStored(merged, stored)
	var keys []string
	for _, c := range got {
		keys = append(keys, fmt.Sprintf("%s S%dE%d", *c.item.Key, *c.item.Season, *c.item.Episode))
	}
	want := []string{"tv:3 S2E1", "tv:5 S3E1", "tv:1 S1E3", "tv:2 S1E5", "tv:4 S1E3"}
	if !slices.Equal(keys, want) {
		t.Fatal(keys)
	}
	if c := got[0]; !c.item.New || *c.item.Subtitle != "S2 · E1 – Back" {
		t.Fatal(c.item)
	}
	if got[1].item.Playable || got[3].item.Playable != true || *got[4].item.Subtitle != "S1 · E3 – Three" {
		t.Fatal(got[1].item, got[3].item, got[4].item)
	}
}
