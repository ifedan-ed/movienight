package catalog_test

import (
	"context"
	"strings"
	"testing"
)

// Keys: every catalog title as a title key, the most voted on first (the
// scores fill's order); a document this package didn't write is skipped.
func TestKeysAreTheCatalogsTitlesMostVotedFirst(t *testing.T) {
	s, fm, _ := setup(t, env(t), &fakeTMDB{}, 1985)
	ctx := context.Background()
	if keys, err := s.Keys(ctx); err != nil || len(keys) != 0 {
		t.Fatal("before a build:", keys, err)
	}
	if _, err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	fm.docs["x1"] = map[string]any{"id": "x1", "votes": 1e9}
	keys, err := s.Keys(ctx)
	if err != nil || len(keys) != 14 {
		t.Fatal(keys, err)
	}
	last := -1.0
	for i, k := range keys {
		media, id, _ := strings.Cut(k, ":")
		prefix := "m"
		if media == "tv" {
			prefix = "t"
		} else if media != "movie" {
			t.Fatal("not a title key:", k)
		}
		v, _ := fm.docs[prefix+id]["votes"].(float64)
		if n, ok := fm.docs[prefix+id]["votes"].(int); ok {
			v = float64(n)
		}
		if i > 0 && v > last {
			t.Fatalf("%s (%v votes) after one with %v", k, v, last)
		}
		last = v
	}
}
