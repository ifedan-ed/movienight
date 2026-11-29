package catalog

import (
	"container/heap"
	"context"

	"movienight/server/internal/clients"
	"movienight/server/internal/spelling"
)

// MaxPeople is how many people's names go into the spelling vocabulary:
// TMDB's most popular, from its daily people export (5 million people,
// most with a credit or two). 150,000 reach well past the famous actors
// to the directors, writers and crew people search for (Roger Deakins is
// about the 13,000th, Kelly Reichardt the 55,000th), and come to about
// 60,000 distinct words. A count rather than a popularity floor: TMDB has
// rescaled popularity before, a rank means the same after it does.
const MaxPeople = 150_000

// names is the name words of TMDB's MaxPeople most popular people
// (spelling.AddName, spelling.KeepNames), read from the people export in
// one download: credits per title would be 200,000 calls. Adult performers
// are left out with HIDE_ADULT_TITLES, as their titles are.
func (s *Service) names(ctx context.Context) (map[string]int, error) {
	top := &byPopularity{}
	limit := s.maxPeople
	err := s.cl.TMDBExports.People(ctx, func(p clients.ExportPerson) {
		if p.Name == "" || (s.cfg.HideAdultTitles && p.Adult) {
			return
		}
		switch {
		case top.Len() < limit:
			heap.Push(top, p)
		case limit > 0 && p.Popularity > (*top)[0].Popularity:
			// The least popular kept gives way; most of the 5 million are
			// below it and cost only this comparison.
			(*top)[0] = p
			heap.Fix(top, 0)
		}
	})
	if err != nil {
		return nil, err
	}
	words := make(map[string]int, len(*top)/2)
	for _, p := range *top {
		spelling.AddName(words, p.Name)
	}
	return spelling.KeepNames(words), nil
}

// byPopularity is a min-heap of people, least popular on top, so the
// MaxPeople most popular are kept as the export streams by.
type byPopularity []clients.ExportPerson

func (h byPopularity) Len() int           { return len(h) }
func (h byPopularity) Less(i, j int) bool { return h[i].Popularity < h[j].Popularity }
func (h byPopularity) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *byPopularity) Push(x any)        { *h = append(*h, x.(clients.ExportPerson)) }
func (h *byPopularity) Pop() any {
	old := *h
	p := old[len(old)-1]
	*h = old[:len(old)-1]
	return p
}
