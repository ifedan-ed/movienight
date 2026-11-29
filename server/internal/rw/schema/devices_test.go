package schema

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"movienight/server/internal/media/quality"
)

// The watch request's quality enum is written out in a struct tag (Huma
// reads its schema from tags): it must name exactly the presets, so the
// API refuses what the media service would and offers what it has.
func TestWatchQualityEnumIsThePresets(t *testing.T) {
	f, _ := reflect.TypeFor[WatchIn]().FieldByName("Quality")
	if got := strings.Split(f.Tag.Get("enum"), ","); !slices.Equal(got, quality.IDs()) {
		t.Fatalf("enum %v, presets %v", got, quality.IDs())
	}
}
