package homecfg

import (
	"testing"

	"movienight/server/internal/store"
)

func TestMergeDropsUnknownAndRepeatsAndAppendsNewRowsOff(t *testing.T) {
	avail := []string{"continue", "recent", "list:5"}
	got := Merge([]Row{{"recent", true}, {"list:9", true}, {"recent", false}}, "for_you", avail)
	if len(got) != 3 || got[0] != (Row{"recent", true}) || got[1] != (Row{"continue", false}) || got[2] != (Row{"list:5", false}) {
		t.Fatal(got)
	}
	// Nothing saved: the tab's defaults, on.
	def := Merge(nil, "movies", Catalog("movies", nil))
	if def[0] != (Row{"continue", true}) || def[len(def)-1].On {
		t.Fatal(def)
	}
}

// A list's by-line: the person's own and MDBList's say so; the install's
// shared copies of curated lists have none (no "Shared list").
func TestListByLine(t *testing.T) {
	owner, user, trakt, mdb := int32(1), "alice", "trakt", "mdblist"
	cases := []struct {
		l    store.List
		want string
	}{
		{store.List{OwnerID: &owner, Kind: "list"}, "Your list"},
		{store.List{OwnerID: &owner, Kind: "smart"}, "Smart list"},
		{store.List{Source: "follow", Origin: &mdb, OriginUser: &user}, "MDBList · alice"},
		{store.List{Source: "follow", Origin: &mdb}, "MDBList"},
		{store.List{Source: "copy", Origin: &trakt}, ""},
	}
	for _, c := range cases {
		if got := ListByLine(&c.l); got != c.want {
			t.Errorf("%+v: %q, want %q", c.l, got, c.want)
		}
	}
	shared := store.List{Source: "copy", Origin: &trakt}
	if OptionalByLine(&shared) != nil {
		t.Fatal("a shared copy's Home row has a subtitle")
	}
	if by := OptionalByLine(&cases[0].l); by == nil || *by != "Your list" {
		t.Fatal(by)
	}
}
