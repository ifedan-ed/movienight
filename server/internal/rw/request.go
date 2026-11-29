package rw

import (
	"context"
	"errors"
	"net/http"

	"movienight/server/internal/arr"
	"movienight/server/internal/asked"
	"movienight/server/internal/clients"
	"movienight/server/internal/store"
)

// Requested is what a request did.
type Requested struct {
	// Already: Radarr or Sonarr wanted it all already; nothing new is kept.
	Already bool
	// DryRun: DRY_RUN is on; the request was kept and nothing was sent.
	DryRun bool
}

// Request sends a request to Radarr (a film) or Sonarr (a show: the whole
// show, some seasons or some single episodes, as ask says) and keeps who
// asked: the title page's Request, and
// a grown-up approving a kid's (askerID is then the kid's profile and
// approverID the grown-up's, so "who asked" stays the kid).
//
// Anyone signed in may request, with or without a Jellyfin link: a
// household's members are the install's people, and Radarr and Sonarr have
// no users of their own to answer to. A kid's profile is the one
// exception, handled before this (profiles.Ask).
//
// A request Radarr or Sonarr already had (Already) is not kept again: the
// person asked for nothing new. Of the asked episodes, only those Sonarr
// did not want yet are kept (one asked for already, or here already, is
// nobody's new request). Under DRY_RUN nothing is sent and the request is
// kept as dry_run, as asked.
func (d *Deps) Request(ctx context.Context, askerID int32, approverID *int32, media string, id int, ask asked.Ask) (Requested, error) {
	var out Requested
	if !d.Cfg.DryRun && !d.Arr.Ready(media) {
		what := "Films"
		if media == "tv" {
			what = "Shows"
		}
		return out, Err(http.StatusServiceUnavailable, what+" can't be requested on this install")
	}
	status := "requested"
	if d.Cfg.DryRun {
		out.DryRun, status = true, "dry_run"
	} else {
		added, err := d.Arr.Add(ctx, media, id, ask)
		var ae *clients.ArrError
		if errors.As(err, &ae) {
			d.Log.WarnContext(ctx, "request refused or failed", "user_id", askerID, "err", err)
			code, msg := arr.Message(ae)
			return out, Err(code, msg)
		}
		if err != nil {
			return out, err
		}
		out.Already = added.Already
		if len(ask.Episodes) > 0 {
			ask.Episodes = added.Episodes
		}
	}
	if !out.Already {
		ss := make([]int32, len(ask.Seasons))
		for i, n := range ask.Seasons {
			ss[i] = int32(n)
		}
		if err := d.Q.RecordRequest(ctx, store.RecordRequestParams{UserID: askerID, ApprovedBy: approverID,
			MediaType: media, TmdbID: int32(id), Seasons: ss, Episodes: asked.Encode(ask.Episodes), Status: status}); err != nil {
			return out, err
		}
	}
	// Who asked, by numeric id, never what (docs/limits.md, "Logs").
	d.Log.InfoContext(ctx, "request made", "user_id", askerID, "already", out.Already, "dry_run", out.DryRun)
	return out, nil
}
