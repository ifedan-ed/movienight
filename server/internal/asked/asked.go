// Package asked is what a request asks for of a title, shared by the
// request itself (rw.Deps.Request, arr.Service.Add), a kid's request waiting
// for a grown-up (internal/profiles) and the jobs that follow requests
// (internal/arrimports). It is a leaf: it imports nothing of Movie Night.
//
// A film asks for nothing more than itself. A show asks for one of:
//
//   - its whole run (no seasons and no episodes): every season but the
//     specials;
//   - some seasons;
//   - some single episodes, as [season, episode] pairs in TMDB's numbering;
//   - seasons and episodes together (a kid's asks merged into one).
//
// The requests and request_approvals tables keep the episodes as a JSON
// array of those pairs (migration 0034): Encode and Decode are that form.
package asked

import (
	"encoding/json"
	"slices"
)

// Ask is what of a title a request asks for.
type Ask struct {
	Seasons  []int
	Episodes [][2]int
}

// Whole reports whether the ask is for the whole title.
func (a Ask) Whole() bool { return len(a.Seasons) == 0 && len(a.Episodes) == 0 }

// Norm sorts episodes by season then episode and drops repeats, in place.
func Norm(eps [][2]int) [][2]int {
	slices.SortFunc(eps, func(a, b [2]int) int {
		if a[0] != b[0] {
			return a[0] - b[0]
		}
		return a[1] - b[1]
	})
	return slices.Compact(eps)
}

// Encode is episodes as the tables keep them: sorted, without repeats,
// "[]" for none.
func Encode(eps [][2]int) []byte {
	eps = Norm(slices.Clone(eps))
	if len(eps) == 0 {
		return []byte("[]")
	}
	raw, _ := json.Marshal(eps) // [][2]int always marshals
	return raw
}

// Decode reads that column back. Anything unreadable is none: the column's
// CHECK keeps it an array, so only a hand edit could make it otherwise.
func Decode(raw []byte) [][2]int {
	var out [][2]int
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

// Seasons is the season numbers the episodes are in, in order.
func Seasons(eps [][2]int) []int {
	var out []int
	for _, e := range eps {
		if !slices.Contains(out, e[0]) {
			out = append(out, e[0])
		}
	}
	slices.Sort(out)
	return out
}
