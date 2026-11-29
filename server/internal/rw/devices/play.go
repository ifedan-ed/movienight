package devices

import (
	"context"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"movienight/server/internal/rw"
	"movienight/server/internal/rw/schema"
)

// optionalInt is a query parameter that may be left out (Huma's parameters
// cannot be pointers): IsSet tells a season 0 sent from none sent.
type optionalInt struct {
	Value int
	IsSet bool
}

func (o optionalInt) Schema(r huma.Registry) *huma.Schema {
	return huma.SchemaFromType(r, reflect.TypeOf(0))
}

func (o *optionalInt) Receiver() reflect.Value { return reflect.ValueOf(o).Elem().Field(0) }

func (o *optionalInt) OnParamSet(isSet bool, _ any) { o.IsSet = isSet }

func (o optionalInt) ptr() *int {
	if !o.IsSet {
		return nil
	}
	v := o.Value
	return &v
}

// PlayTitlePath is the path parameters of the play info and the watch
// routes. Exported: Huma fills parameters through reflection, which cannot
// set the fields of an unexported embedded struct (it left them empty).
type PlayTitlePath struct {
	Media  string `path:"media" enum:"movie,tv"`
	TMDBID int    `path:"tmdb_id" exclusiveMinimum:"0" maximum:"10000000000"`
}

// registerPlay adds the play info a Play button asks for first: whether
// the title plays, and which episode (a show's next one when none is
// named). Every Play then opens one of Movie Night's own players (the watch
// route, watch.go).
func registerPlay(d *rw.Deps) {
	huma.Register(d.Huma(), huma.Operation{
		OperationID: "play_info_api_v1_title__media___tmdb_id__play_get", Method: http.MethodGet,
		Path: "/api/v1/title/{media}/{tmdb_id}/play", Summary: "Play Info", Tags: []string{"titles"},
		Description: "Whether the title plays, and the episode a show's Play starts.",
	}, func(ctx context.Context, in *struct {
		PlayTitlePath
		Season  optionalInt `query:"season" minimum:"0" maximum:"2147483647"`
		Episode optionalInt `query:"episode" minimum:"0" maximum:"2147483647"`
	}) (*rw.Body[schema.PlayInfo], error) {
		id, err := d.User(ctx)
		if err != nil {
			return nil, err
		}
		info, err := d.Playback.PlayInfo(ctx, id.User, in.Media, in.TMDBID, in.Season.ptr(), in.Episode.ptr())
		if err != nil {
			return nil, d.Fail(ctx, err)
		}
		return rw.Out(schema.PlayInfo{Available: info.Available, InLibrary: info.InLibrary, Title: info.Title,
			Season: info.Season, Episode: info.Episode, Players: []string{}, Subtitles: []string{}}), nil
	})
}
