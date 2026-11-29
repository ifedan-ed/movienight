package arr_test

import (
	"testing"

	"movienight/server/internal/arr"
	"movienight/server/internal/clients"
)

func season(n int, monitored bool, files, wanted, total int) clients.SonarrSeason {
	s := clients.SonarrSeason{SeasonNumber: n, Monitored: monitored}
	s.Statistics.EpisodeFileCount, s.Statistics.EpisodeCount, s.Statistics.TotalEpisodeCount = files, wanted, total
	return s
}

func TestAFilmsStatus(t *testing.T) {
	q := []clients.QueueItem{{Size: 100, Sizeleft: 25, Status: "downloading"}}
	for name, c := range map[string]struct {
		m     clients.RadarrMovie
		queue []clients.QueueItem
		want  string
	}{
		"has its file, even while a better copy downloads": {clients.RadarrMovie{HasFile: true, Monitored: true}, q, arr.Available},
		"downloading":      {clients.RadarrMovie{Monitored: true}, q, arr.Downloading},
		"wanted":           {clients.RadarrMovie{Monitored: true}, nil, arr.Requested},
		"no longer wanted": {clients.RadarrMovie{}, nil, ""},
	} {
		got := arr.MovieMedia(c.m, c.queue)
		if got.Status != c.want || (c.want == arr.Downloading) != (got.Progress != nil) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestAShowsStatusIsItsSeasons(t *testing.T) {
	show := clients.SonarrSeries{ID: 9, Monitored: true, Seasons: []clients.SonarrSeason{
		season(0, false, 0, 0, 4),    // specials count for nothing
		season(1, false, 10, 10, 10), // all here, not monitored any more
		season(2, true, 4, 10, 10),   // wanted, part here
		season(3, false, 2, 2, 10),   // some here, not wanted
		season(4, false, 0, 0, 8),    // nothing
	}}
	got := arr.SeriesMedia(show, nil)
	want := map[int]string{1: arr.Available, 2: arr.Requested, 3: arr.Partial}
	if got.Status != arr.Partial || got.ID != 9 || len(got.Seasons) != len(want) {
		t.Fatalf("%+v", got)
	}
	for n, w := range want {
		if got.Season(n) != w {
			t.Errorf("season %d: %q, want %q", n, got.Season(n), w)
		}
	}
	// A season in the queue is downloading, and so is the show.
	got = arr.SeriesMedia(show, []clients.QueueItem{{SeasonNumber: 2, Size: 10, Sizeleft: 5}})
	if got.Status != arr.Downloading || got.Season(2) != arr.Downloading || got.Progress.Percent != 50 {
		t.Fatalf("%+v", got)
	}
	// Every regular season here: available, whatever the specials.
	done := clients.SonarrSeries{Seasons: []clients.SonarrSeason{season(0, false, 0, 0, 3), season(1, true, 10, 10, 10)}}
	if got := arr.SeriesMedia(done, nil); got.Status != arr.Available {
		t.Fatalf("%+v", got)
	}
	// Just added, before Sonarr lists its seasons: requested.
	if got := arr.SeriesMedia(clients.SonarrSeries{Monitored: true}, nil); got.Status != arr.Requested || got.Seasons != nil {
		t.Fatalf("%+v", got)
	}
	// Wanted and nothing here yet: requested.
	wanted := clients.SonarrSeries{Seasons: []clients.SonarrSeason{season(1, true, 0, 10, 10)}}
	if got := arr.SeriesMedia(wanted, nil); got.Status != arr.Requested {
		t.Fatalf("%+v", got)
	}
}

func TestProgressIsTheShareOfAllBytesAndTheSoonestFinish(t *testing.T) {
	p := arr.Progress([]clients.QueueItem{
		{Size: 0, Status: "queued"}, // not started: no size yet, left out
		{Size: 300, Sizeleft: 300, Status: "queued", EstimatedCompletionTime: "2026-11-24T10:00:00Z"},
		{Size: 100, Sizeleft: 0, Status: "completed", EstimatedCompletionTime: "2026-11-23T10:00:00Z"},
	})
	if p == nil || p.Percent != 25 || *p.ETA != "2026-11-23T10:00:00Z" || *p.Status != "completed" {
		t.Fatalf("%+v", p)
	}
	if arr.Progress([]clients.QueueItem{{Status: "queued"}}) != nil {
		t.Fatal("a queue with no sizes has no progress")
	}
}
