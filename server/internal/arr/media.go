// Package arr is requests through Radarr (films) and Sonarr (shows): adding
// a requested title to them (Service.Add), and how far every title is, as
// the cards and title pages show it (requested, downloading with progress,
// partly or wholly available).
//
// How far a title is comes from Radarr and Sonarr themselves, never from a
// copy Movie Night keeps: a film has a file or not, a season has so many
// files of the episodes Sonarr wants, and the queue says what is
// downloading. Who asked for what is Movie Night's own (the requests table,
// rw/request.go); this package knows nothing of people.
//
// Reading it never costs a page view an upstream call per card (Map):
//
//   - Radarr's films and Sonarr's shows, reduced to the few fields cards
//     need, sit in one Valkey hash shared by every replica, pulled whole by
//     one replica at a time every LibraryTTL;
//   - their queues, which change by the second while something downloads,
//     sit in a second, small hash pulled every QueueTTL;
//   - a page reads only its own titles' fields from both (HMGET), and a
//     stale map is refreshed in the background while the page is served
//     from the one before.
//
// The title page's polling button wants fresher numbers than that: Live
// reads one title from Radarr or Sonarr (two calls, shared by every poller
// for LiveTTL) and writes what it read back into the map, so the cards
// agree with the page.
package arr

import (
	"math"
	"sort"

	"movienight/server/internal/clients"
	"movienight/server/internal/rw/schema"
)

// The status words, as the API has always sent them (the apps read these
// exact strings; TitleState.request). "" is "nothing asked for": the title
// can be requested.
const (
	// Requested: Radarr or Sonarr wants it and is waiting for a release.
	Requested = "pending"
	// Downloading: something of it is in the queue.
	Downloading = "processing"
	// Partial: a show with some of its episodes here, not all.
	Partial = "partial"
	// Available: Radarr or Sonarr has the files (the library shows them by
	// its next scan).
	Available = "available"
)

// Media is one title as Radarr or Sonarr has it: its status, their id for
// it (to read it live, and to change it on a later request) and, for a
// show, each season's own status (a season page's Request, Up next's card
// for an episode). Progress is set only while it downloads. Stored as JSON
// in the map, so the field names are short.
type Media struct {
	Status   string           `json:"s,omitempty"`
	ID       int              `json:"i"`
	Seasons  map[int]string   `json:"n,omitempty"`
	Progress *schema.Progress `json:"p,omitempty"`
}

// Season is a season's status ("" when nothing of it is asked for or here).
func (m Media) Season(n int) string { return m.Seasons[n] }

// MovieMedia is a film's status: available once Radarr has its file (even
// while a better copy downloads), downloading while it is in the queue,
// requested while Radarr wants it, else nothing (Radarr has the film but
// stopped wanting it: a new request turns that back on).
func MovieMedia(m clients.RadarrMovie, queue []clients.QueueItem) Media {
	out := Media{ID: m.ID}
	switch {
	case m.HasFile:
		out.Status = Available
	case len(queue) > 0:
		out.Status, out.Progress = Downloading, Progress(queue)
	case m.Monitored:
		out.Status = Requested
	}
	return out
}

// SeriesMedia is a show's status, from each season's counts and the queue.
//
// A season (specials, season 0, count for nothing at the show's level) is:
// downloading while any of its episodes is in the queue; available when it
// has a file for every episode Sonarr wants and, if it is not monitored,
// for every episode it lists; requested when it is monitored, or some of
// its episodes are (single episodes asked for), and short of files;
// partial when it has some files and wants nothing more; else nothing.
//
// The show is downloading while anything of it is; available when every
// regular season is; partial when some season has files; requested when
// some season is wanted (or Sonarr lists no seasons yet but monitors the
// show); else nothing.
func SeriesMedia(s clients.SonarrSeries, queue []clients.QueueItem) Media {
	out := Media{ID: s.ID, Seasons: map[int]string{}}
	queued := map[int]bool{}
	for _, q := range queue {
		queued[q.SeasonNumber] = true
	}
	regular, available, some, wanted := 0, 0, false, false
	for _, season := range s.Seasons {
		st := season.Statistics
		have := st.EpisodeFileCount
		var word string
		switch {
		case queued[season.SeasonNumber]:
			word = Downloading
		case have > 0 && have >= st.EpisodeCount && (season.Monitored || have >= st.TotalEpisodeCount):
			word = Available
		case season.Monitored || st.EpisodeCount > have:
			// EpisodeCount counts the monitored episodes and those with a
			// file: more than the files is a wanted episode still missing.
			word = Requested
		case have > 0:
			word = Partial
		}
		if word != "" {
			out.Seasons[season.SeasonNumber] = word
		}
		if season.SeasonNumber == 0 {
			continue
		}
		regular++
		switch word {
		case Available:
			available++
			some = true
		case Partial:
			some = true
		case Requested, Downloading:
			wanted = true
			some = some || have > 0
		}
	}
	switch {
	case len(queue) > 0:
		out.Status, out.Progress = Downloading, Progress(queue)
	case regular > 0 && available == regular:
		out.Status = Available
	case some:
		out.Status = Partial
	case wanted || (regular == 0 && s.Monitored):
		out.Status = Requested
	}
	if len(out.Seasons) == 0 {
		out.Seasons = nil
	}
	return out
}

// EpisodeStatuses is each episode's status in a list of Sonarr's episodes
// (keyed by episode number; one season's list, so numbers don't repeat):
// available with its file, downloading while in the queue, requested while
// monitored. An episode with none is left out: it can be requested.
func EpisodeStatuses(eps []clients.SonarrEpisode, queue []clients.QueueItem) map[int]string {
	queued := make(map[int]bool, len(queue))
	for _, q := range queue {
		queued[q.EpisodeID] = true
	}
	out := make(map[int]string, len(eps))
	for _, e := range eps {
		switch {
		case e.HasFile:
			out[e.EpisodeNumber] = Available
		case queued[e.ID]:
			out[e.EpisodeNumber] = Downloading
		case e.Monitored:
			out[e.EpisodeNumber] = Requested
		}
	}
	return out
}

// Progress folds a title's queue into one figure: the share of all its
// downloads' bytes that is done, the soonest finish, and the status of the
// one furthest along. nil when nothing in it has a size yet (Radarr and
// Sonarr list a grab before the client reports one).
func Progress(items []clients.QueueItem) *schema.Progress {
	var size, left float64
	var eta, status *string
	sized := make([]clients.QueueItem, 0, len(items))
	for _, q := range items {
		if q.Size > 0 {
			sized = append(sized, q)
		}
	}
	if len(sized) == 0 {
		return nil
	}
	sort.SliceStable(sized, func(i, j int) bool {
		return sized[i].Sizeleft/sized[i].Size < sized[j].Sizeleft/sized[j].Size
	})
	for i, q := range sized {
		size, left = size+q.Size, left+q.Sizeleft
		if e := q.EstimatedCompletionTime; e != "" && (eta == nil || e < *eta) {
			eta = &e
		}
		if i == 0 && q.Status != "" {
			s := q.Status
			status = &s
		}
	}
	pct := int(math.Round(100 * (size - left) / size))
	return &schema.Progress{Percent: max(0, min(100, pct)), ETA: eta, Status: status}
}
