package catalog

import (
	"context"
	"sort"
	"strconv"

	"movienight/server/internal/clients"
	"movienight/server/internal/titles"
)

// Keys is every title in the catalog index as Movie Night's title key
// ("movie:603", "tv:1399"), the most voted on at TMDB first: the scores
// fill's last phase (internal/scores) works through them in this order, so
// the titles likeliest to be opened get their scores first. Read from
// Meilisearch (the catalog lives only there), ids and vote counts only.
// Empty when the index doesn't exist yet.
func (s *Service) Keys(ctx context.Context) ([]string, error) {
	votes, err := s.cl.Meili.FieldValues(ctx, clients.CatalogIndex, "votes")
	if err != nil {
		return nil, err
	}
	type entry struct {
		key   string
		votes float64
	}
	all := make([]entry, 0, len(votes))
	for id, v := range votes {
		key, ok := keyOf(id)
		if !ok {
			continue // not a document this package wrote
		}
		n, _ := v.(float64)
		all = append(all, entry{key, n})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].votes != all[j].votes {
			return all[i].votes > all[j].votes
		}
		return all[i].key < all[j].key
	})
	out := make([]string, len(all))
	for i, e := range all {
		out[i] = e.key
	}
	return out, nil
}

// keyOf turns a document id ("m603", "t1399", Doc's) into a title key.
func keyOf(id string) (string, bool) {
	if len(id) < 2 {
		return "", false
	}
	n, err := strconv.Atoi(id[1:])
	if err != nil || n <= 0 {
		return "", false
	}
	switch id[0] {
	case 'm':
		return titles.Key("movie", n), true
	case 't':
		return titles.Key("tv", n), true
	}
	return "", false
}
