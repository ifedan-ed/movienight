package arr_test

import (
	"context"
	"testing"
	"time"

	"movienight/server/internal/arr"
	"movienight/server/internal/testbase"
	"movienight/server/internal/testenv"
)

// A pull that brings nothing keeps the map, and the titles requested just
// before it.
func TestAnEmptyPullKeepsTheMapAndJustRequestedTitles(t *testing.T) {
	s, f := testenv.StartFaked(t, testbase.BaseEnv(t))
	f.Radarr.Have(603, false, true)
	ctx := context.Background()
	m := s.App.RW.Arr.Map
	m.LibraryTTL = 0 // every read pulls again (in the background once a map exists)
	if got := m.Get(ctx, []string{"movie:603"}); got["movie:603"].Status != arr.Requested {
		t.Fatalf("first pull: %v", got)
	}
	// A request made here, then Radarr answers with no films at all.
	m.Put(ctx, "movie:604", arr.Media{ID: 77, Status: arr.Requested})
	f.Radarr.Forget(603)
	before := f.Radarr.Count("GET /api/v3/movie")
	m.Get(ctx, []string{"movie:603"}) // starts a background pull
	for i := 0; i < 100 && f.Radarr.Count("GET /api/v3/movie") == before; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond) // the pull's writes after its read
	if got := m.Get(ctx, []string{"movie:603", "movie:604"}); len(got) != 2 {
		t.Fatalf("an empty pull dropped the map: %v", got)
	}
}

// The queue is its own, quicker map: a download that starts shows without
// the films being read again, and one that ends goes with the next pull.
func TestTheQueueIsPulledOnItsOwn(t *testing.T) {
	s, f := testenv.StartFaked(t, testbase.BaseEnv(t))
	f.Sonarr.Have(1399, []int{2}, []int{1})
	ctx := context.Background()
	m := s.App.RW.Arr.Map
	if got := m.Get(ctx, []string{"tv:1399"})["tv:1399"]; got.Status != arr.Partial || got.Season(2) != arr.Requested {
		t.Fatalf("%+v", got)
	}
	f.Sonarr.Download(1399, 2)
	m.QueueTTL = 0
	m.Get(ctx, []string{"tv:1399"}) // a background pull of the queue
	var got arr.Media
	for i := 0; i < 100; i++ {
		if got = m.Get(ctx, []string{"tv:1399"})["tv:1399"]; got.Status == arr.Downloading {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got.Status != arr.Downloading || got.Season(2) != arr.Downloading || got.Season(1) != arr.Available || got.Progress.Percent != 40 {
		t.Fatalf("%+v", got)
	}
	if n := f.Sonarr.Count("GET /api/v3/series"); n != 1 {
		t.Fatalf("the shows were read %d times; only the queue should be", n)
	}
}
