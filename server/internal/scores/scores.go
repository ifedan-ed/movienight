// Package scores keeps MDBList's outside scores of titles (Rotten
// Tomatoes critics and audience, Metacritic, Letterboxd, Trakt, MDBList's
// own score, and IMDb for a title the IMDb file lacks) in title_extras:
// when they are due to be asked for again, how an answer is saved, and the
// background fill (fill.go) that asks for them ahead of time so a title page
// finds them kept.
//
// Two writers share this: the title page (internal/rw/title), which asks
// for one title when its kept scores are due, and the worker's scores-fill
// job. Both save through Save and MarkUnknown, so a title's row means the
// same whoever wrote it.
package scores

import (
	"context"
	"time"

	"movienight/server/internal/clients"
	"movienight/server/internal/store"
)

// Fresh is how long MDBList's scores of a title are kept before they are
// asked for again (by the fill, or by a title page opened after it).
const Fresh = 7 * 24 * time.Hour

// UnknownAgain is how long the fill leaves a title MDBList had no entry for
// before asking again. Most such titles are obscure ones MDBList will not
// learn about soon; asking each of them weekly would spend the allowance on
// nothing. A title page still asks after Fresh: someone is looking at it.
const UnknownAgain = 90 * 24 * time.Hour

// Save keeps the scores in MDBList's info for one title. A score the info
// leaves out keeps its stored value (TitleExtraSave), so an answer with
// fewer scores loses none.
func Save(ctx context.Context, q *store.Queries, key string, info clients.JSON) (store.TitleExtra, error) {
	v := clients.RatingsOf(info)
	return q.TitleExtraSave(ctx, store.TitleExtraSaveParams{Key: key,
		ImdbRating: fl(v["imdb_rating"]), ImdbVotes: in32(v["imdb_votes"]), RtCritics: in32(v["rt_critics"]),
		RtAudience: in32(v["rt_audience"]), RtUrl: str(v["rt_url"]), Metacritic: in32(v["metacritic"]),
		Letterboxd: fl(v["letterboxd"]), TraktRating: fl(v["trakt_rating"]), TraktVotes: in32(v["trakt_votes"]),
		MdblistScore: in32(v["mdblist_score"])})
}

// MarkUnknown records that MDBList has no entry for the title; scores kept
// from an earlier answer stay.
func MarkUnknown(ctx context.Context, q *store.Queries, key string) error {
	return q.TitleExtraUnknown(ctx, key)
}

func fl(v any) *float64 {
	if f, ok := v.(float64); ok {
		return &f
	}
	return nil
}

func in32(v any) *int32 {
	switch n := v.(type) {
	case float64:
		x := int32(n)
		return &x
	case int:
		x := int32(n)
		return &x
	}
	return nil
}

func str(v any) *string {
	if s, ok := v.(string); ok && s != "" {
		return &s
	}
	return nil
}
