package spelling

import (
	"testing"
	"time"
)

var vocab = map[string]int{"kids": 700, "searching": 500, "treasure": 800, "map": 900, "amp": 2, "for": 5000, "the": 9000,
	"thieves": 300, "house": 1200, "sold": 400, "goonies": 5, "alien": 600, "with": 8000}

func TestFixesTyposSplitWordsAndRareLookalikes(t *testing.T) {
	if got := Correct("kids seraching fo r trasure with a amp", vocab, nil); got != "kids searching for treasure with a map" {
		t.Fatal(got)
	}
	if got := Correct("alein", vocab, nil); got != "alien" {
		t.Fatal(got)
	}
}

func TestLeavesGoodAndUnknownWordsAlone(t *testing.T) {
	for q, want := range map[string]string{"The Goonies": "The Goonies", "zxqwv": "zxqwv"} {
		if got := Correct(q, vocab, nil); got != want {
			t.Errorf("%q: %q", q, got)
		}
	}
	if Correct("anything", map[string]int{}, nil) != "anything" {
		t.Fatal("no vocabulary changed a word")
	}
}

func TestKnowsAQueryWithAWordOfTheCatalog(t *testing.T) {
	d := NewDict(vocab, nil)
	for q, want := range map[string]bool{
		"treasure": true, "kids zzz": true, "zzzxqqwv": false, "the zzzxqqwv": false, "with a": false,
		"東京物語": true, // another script: no telling
	} {
		if got := d.Knows(q); got != want {
			t.Errorf("%q: %v", q, got)
		}
	}
	if !NewDict(map[string]int{}, nil).Knows("zzzxqqwv") {
		t.Fatal("no vocabulary judged a query")
	}
}

// Counts as in the live catalog's vocabulary (titles and plots): "rogen"
// is a rare word there, "roger" a common one; "timothee" and "chalamet"
// not there at all.
var plots = map[string]int{"seth": 128, "rogen": 5, "roger": 382, "ron": 237, "run": 4166, "timothy": 75, "denis": 103,
	"villeneuve": 6, "treasure": 1279, "dune": 160, "the": 9000, "with": 8000, "map": 900}

// The name words of the people the catalog job keeps (AddName, KeepNames).
func names(people ...string) map[string]int {
	n := map[string]int{}
	for _, p := range people {
		AddName(n, p)
	}
	return KeepNames(n)
}

var people = names("Seth Rogen", "Seth Green", "Seth MacFarlane", "Ron Howard", "Ron Perlman", "Ron Livingston",
	"Timothée Chalamet", "Timothy Olyphant", "Denis Villeneuve", "Denis Lavant", "Roger Deakins", "Søren Kierkegaard")

func TestANameIsNeverCorrected(t *testing.T) {
	// Without the names, the bug: a rare real word gives way to a far
	// commoner one a letter away.
	if got := Correct("Seth Rogen", plots, nil); got != "seth roger" {
		t.Fatal("the plots alone should read it as a typo:", got)
	}
	for _, q := range []string{"Seth Rogen", "Timothée Chalamet", "Timothee Chalamet", "TIMOTHÉE CHALAMET",
		"Denis Villeneuve", "Søren", "Soren"} {
		if got := Correct(q, plots, people); got != q {
			t.Errorf("%q: %q", q, got)
		}
	}
	// A name met once is as known as a common one.
	if people["chalamet"] != 1 || people["seth"] != 3 {
		t.Fatal(people)
	}
}

func TestTyposAreStillFixedAndAccentsKept(t *testing.T) {
	for q, want := range map[string]string{
		"trasure":                   "treasure",
		"Timothée Chalamet trasure": "timothée chalamet treasure", // the name as typed, accent and all
		"dune villenueve":           "dune villeneuve",            // a typo of a name: the name
		"chalamte":                  "chalamet",
	} {
		if got := Correct(q, plots, people); got != want {
			t.Errorf("%q: %q, want %q", q, got, want)
		}
	}
}

func TestATypoNextToANameIsReadAsTheName(t *testing.T) {
	// By counts alone "rogn" is "run" (two letters off, but far commoner)
	// or "ron" (a commoner name); next to "seth" it completes "seth rogen".
	if got := Correct("seth rogn", plots, nil); got != "seth run" {
		t.Fatal("the plots alone:", got)
	}
	for q, want := range map[string]string{
		"seth rogn":         "seth rogen",
		"seht rogen":        "seth rogen", // the first name, from the second
		"Seth Rogn trasure": "seth rogen treasure",
		"chalamte":          "chalamet", // no neighbour: the plain fix
		"timothée chalamte": "timothée chalamet",
		"ron howrd":         "ron howard",
	} {
		if got := Correct(q, plots, people); got != want {
			t.Errorf("%q: %q, want %q", q, got, want)
		}
	}
}

func TestWordsAreFoldedToPlainLetters(t *testing.T) {
	counts := map[string]int{}
	AddWords(counts, "Timothée, Kieślowski & Søren: CAFÉ café 東京 Łódź")
	for _, w := range []string{"timothee", "kieslowski", "soren", "lodz"} {
		if counts[w] != 1 {
			t.Errorf("%q: %v", w, counts)
		}
	}
	// Composed or decomposed, an accent is the same word; another script
	// is no word at all.
	if counts["cafe"] != 2 || len(counts) != 5 {
		t.Fatal(counts)
	}
}

func TestNamesKeepRareWordsButNotShortOnes(t *testing.T) {
	n := names("Li Gong", "Mary Mary", "J. K. Simmons", "Seth Rogen")
	if n["rogen"] != 1 || n["mary"] != 1 || n["simmons"] != 1 || n["gong"] != 1 {
		t.Fatal(n)
	}
	// Initials and two-letter words are never corrected, so not needed.
	if _, ok := n["li"]; ok {
		t.Fatal(n)
	}
	// And the pairs of neighbouring words, once per person too.
	if n["seth rogen"] != 1 || n["mary mary"] != 1 || len(n) != 7 {
		t.Fatal(n)
	}
}

func TestKnowsReadsOnlyTheCatalogsWords(t *testing.T) {
	// A name alone gives a search by meaning nothing to go on: the plots
	// don't name actors.
	d := NewDict(plots, people)
	if d.Knows("chalamet") || !d.Knows("dune chalamet") {
		t.Fatal("Knows read the names")
	}
	if !NewDict(nil, people).Knows("zzzxqqwv") {
		t.Fatal("names alone judged a query")
	}
}

func TestVocabularyCountsWordsSeenOftenEnough(t *testing.T) {
	counts := map[string]int{}
	for _, text := range []string{"A treasure map", "the treasure", "Treasure!", "rare word", "&amp; &amp; &amp;"} {
		AddWords(counts, text)
	}
	got := Keep(counts)
	if len(got) != 1 || got["treasure"] != 3 {
		t.Fatal(got)
	}
}

func TestALongQueryIsCorrectedQuickly(t *testing.T) {
	// The Python spent ~50 ms per described plot; a 200-character query of
	// unknown words is the worst case (two-letter edits of every word).
	q := "qwertyu asdfghj zxcvbnm poiuytr lkjhgfd mnbvcxz qazwsxe edcrfvt tgbyhnu ujmikol plokijn uhbygvt rfcedxw szaqwsx edcvfrt"
	d := NewDict(vocab, nil)
	start := time.Now()
	d.Correct(q)
	first := time.Since(start)
	start = time.Now()
	d.Correct(q)
	again := time.Since(start)
	// Bounded the first time (~140 ms here, more under -race); from memory
	// after that.
	if first > 1500*time.Millisecond || again > 5*time.Millisecond {
		t.Fatalf("first %v, again %v", first, again)
	}
}
