// Package spelling fixes typos in a search before it is embedded.
//
// Meilisearch's keyword search forgives a typo or two per word, but the
// meaning model reads "trasure" as noise, and a described plot full of typos
// ("kids seraching for trasure with a amp") finds nothing. Each word is
// checked against the catalog's own vocabulary (every title and plot, with
// how often each word appears) and replaced by the commonest word one or two
// letters away. A real but rare word is kept unless a far commoner one is a
// single letter away ("amp" -> "map"). Search then runs on both the original
// and the fixed wording, so a fix never loses anything.
//
// People's names are words too, and titles and plots hold few of them:
// "rogen" is a rare word of the plots and "roger" a common one, so "Seth
// Rogen" read as a typo of "seth roger". The catalog job therefore also
// keeps the words of the names of the people TMDB knows best (actors,
// directors, writers, crew: NamesKey, with how many of those people have
// each word in their name). A word of a name is never corrected, however
// rare, and counts as a candidate for typos. Names are a separate list, not
// more word counts, because a name is real however seldom it appears:
// Keep's "seen at least minCount times" would drop most of them, and a
// count would let a commoner lookalike win.
//
// The list also holds each name's neighbouring words as pairs ("seth
// rogen"), so a typo next to a name is read as the name it completes:
// "seth rogn" is "seth rogen", where by counts alone it is "seth run" (or
// "ron", a commoner name one letter away).
//
// Words are compared without accents: "Timothée" and "Timothee" are the
// one word "timothee" (fold), and a word that is not corrected keeps its
// accents in the fixed wording.
//
// Speed: the Python built every candidate string into a set (about 100,000
// for a 7-letter word's two-letter edits, ~50 ms on the event loop). Here
// the candidates are generated into one reused buffer and looked up in the
// vocabulary map as they are made, nothing kept; a query is at most
// SEARCH_MAX_CHARS long, so the work is bounded. Catalog words and name
// words are merged into one map when the vocabulary is read (NewDict), so
// each candidate is a single lookup.
//
// The vocabulary is built by the catalog job (AddWords and Keep, AddName
// and KeepNames, saved under VocabKey and NamesKey in app_settings; one
// definition of a word for both sides) and read here at most once an hour
// per process (Vocab), as the Python did.
package spelling

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	"movienight/server/internal/store"
)

const (
	// VocabKey is where the catalog job keeps the vocabulary of titles and
	// plots (app_settings): word -> times seen.
	VocabKey = "catalog_vocab"
	// NamesKey is where it keeps the words of people's names: word -> how
	// many of the people read have it in their name.
	NamesKey = "catalog_names"
)

const (
	minCount   = 3  // words seen fewer times are left out of the vocabulary
	minNameLen = 3  // shorter name words are left out (words that short are never corrected)
	maxWordLen = 30 // longer "words" are left out too
	common     = 30 // a word seen this often is never "corrected"
	rareRatio  = 20 // a rare real word gives way only to one this much commoner
	letters    = "abcdefghijklmnopqrstuvwxyz"
)

// spelledOut are the Latin letters that are not an accented a-z (so
// Unicode's decomposition leaves them as they are), written as people type
// them without the key: "Søren" -> "soren", "Łódź" -> "lodz".
var spelledOut = map[rune]string{'ø': "o", 'æ': "ae", 'œ': "oe", 'ß': "ss", 'ł': "l", 'đ': "d", 'ð': "d", 'þ': "th", 'ı': "i"}

// fold is r as a-z letters: lowercased, accent dropped ("É" -> "e"), or
// spelled out (spelledOut). part is false for anything that is not part
// of a word (a space, a digit, punctuation, another script: a word break);
// a combining accent on its own is part of the word and adds nothing.
func fold(r rune) (s string, part bool) {
	switch {
	case r >= 'a' && r <= 'z':
		return letters[r-'a' : r-'a'+1], true
	case r >= 'A' && r <= 'Z':
		return letters[r-'A' : r-'A'+1], true
	case r < utf8.RuneSelf:
		return "", false
	case unicode.Is(unicode.Mn, r):
		return "", true
	}
	r = unicode.ToLower(r)
	if s, ok := spelledOut[r]; ok {
		return s, true
	}
	// "é" decomposes into "e" and a combining accent; the accent goes.
	base, _ := utf8.DecodeRuneInString(norm.NFD.String(string(r)))
	if base >= 'a' && base <= 'z' {
		return letters[base-'a' : base-'a'+1], true
	}
	return "", false
}

// scan calls fn with each word of text: its folded a-z form (in buf,
// reused: valid only during the call) and where it is in text (bytes
// start to end), so a caller can keep the word as typed.
func scan(text string, buf []byte, fn func(word []byte, start, end int)) {
	start := -1
	for i, r := range text {
		s, part := fold(r)
		if !part {
			if len(buf) > 0 {
				fn(buf, start, i)
			}
			buf, start = buf[:0], -1
			continue
		}
		if start < 0 {
			start = i
		}
		buf = append(buf, s...)
	}
	if len(buf) > 0 {
		fn(buf, start, len(text))
	}
}

// token is one word of a query: folded (the vocabulary's form) and as
// typed (lowercased, accents kept).
type token struct{ word, typed string }

func tokens(text string) []token {
	var out []token
	lower := strings.ToLower(text)
	scan(lower, make([]byte, 0, 32), func(w []byte, start, end int) {
		out = append(out, token{word: string(w), typed: lower[start:end]})
	})
	return out
}

// AddWords counts the words of one text into counts (folded).
// TMDB's plots carry HTML entities ("&amp;"): read as text, not as words.
// The catalog build calls it for every catalog text, then Keep.
func AddWords(counts map[string]int, text string) {
	scan(html.UnescapeString(text), make([]byte, 0, 32), func(w []byte, _, _ int) {
		counts[string(w)]++
	})
}

// Keep is the vocabulary from counts: each word seen at least minCount
// times and at most maxWordLen letters (longer "words" are noise: URLs, run
// together text). counts is changed in place and returned.
func Keep(counts map[string]int) map[string]int {
	for w, n := range counts {
		if n < minCount || len(w) > maxWordLen {
			delete(counts, w)
		}
	}
	return counts
}

// AddName counts the words of one person's name into names, and each
// pair of neighbouring words ("seth rogen"; both at least minNameLen
// letters), each once per person ("Mary Mary" is one Mary). The catalog
// build calls it for every person it keeps, then KeepNames.
func AddName(names map[string]int, name string) {
	var ws []string
	scan(html.UnescapeString(name), make([]byte, 0, 32), func(w []byte, _, _ int) {
		ws = append(ws, string(w))
	})
	var counted []string
	count := func(k string) {
		for _, c := range counted {
			if c == k {
				return
			}
		}
		counted = append(counted, k)
		names[k]++
	}
	for i, w := range ws {
		count(w)
		if i > 0 && len(ws[i-1]) >= minNameLen && len(w) >= minNameLen {
			count(ws[i-1] + " " + w)
		}
	}
}

// KeepNames is the list of name words from names: every word, however
// few people have it (a name is real once), except those too short to be
// corrected anyway (initials, "Li") and over-long ones, and every pair.
// names is changed in place and returned.
func KeepNames(names map[string]int) map[string]int {
	for w := range names {
		if strings.IndexByte(w, ' ') < 0 && (len(w) < minNameLen || len(w) > maxWordLen) {
			delete(names, w)
		}
	}
	return names
}

// edits1 calls fn with every string one edit (delete, swap of neighbours,
// replace, insert of a-z) away from word, built in buf (reused: the bytes
// are only valid during the call; vocab[string(b)] looks them up without a
// copy). fn returns false to stop.
func edits1(word string, buf []byte, fn func([]byte) bool) []byte {
	n := len(word)
	for i := 0; i <= n; i++ {
		if i < n { // delete
			buf = append(append(buf[:0], word[:i]...), word[i+1:]...)
			if !fn(buf) {
				return buf
			}
		}
		if i+1 < n { // swap
			buf = append(append(append(buf[:0], word[:i]...), word[i+1], word[i]), word[i+2:]...)
			if !fn(buf) {
				return buf
			}
		}
		for c := 0; c < len(letters); c++ {
			if i < n { // replace
				buf = append(append(append(buf[:0], word[:i]...), letters[c]), word[i+1:]...)
				if !fn(buf) {
					return buf
				}
			}
			// insert
			buf = append(append(append(buf[:0], word[:i]...), letters[c]), word[i:]...)
			if !fn(buf) {
				return buf
			}
		}
	}
	return buf
}

// better reports whether candidate c (weighing n) beats the best so far:
// more common, ties broken alphabetically so the answer never depends on
// the order edits are made in.
func better(c string, n int, best string, bestN int) bool {
	return n > bestN || (n == bestN && n > 0 && c < best)
}

// entry is one word of the vocabulary: how often the catalog's titles and
// plots use it, and how many people read have it in their name.
type entry struct{ seen, people int32 }

// weight is how strongly a word counts as a candidate fix: every use, in
// a plot or in a name.
func (e entry) weight() int { return int(e.seen) + int(e.people) }

// fixable reports whether w (its entry e) may be corrected at all: short
// words, common words and any word of a name stay as typed.
func fixable(w string, e entry) bool {
	return len(w) >= 3 && e.seen < common && e.people == 0
}

func correctWord(w string, vocab map[string]entry) string {
	own, known := vocab[w]
	if !fixable(w, own) {
		return w
	}
	best, bestN := "", 0
	buf := make([]byte, 0, len(w)+2)
	buf = edits1(w, buf, func(c []byte) bool {
		if n := vocab[string(c)].weight(); n > 0 && better(string(c), n, best, bestN) {
			best, bestN = string(c), n
		}
		return true
	})
	if known {
		if best != "" && bestN >= rareRatio*int(own.seen) {
			return best
		}
		return w
	}
	if len(w) > 12 {
		if best != "" {
			return best
		}
		return w
	}
	// Two letters away wins only by a wide margin ("thive": thieves over
	// thrive), and only a word of about the same length with the same
	// first letter: otherwise "the" would answer every short typo.
	far, farN := "", 0
	inner := make([]byte, 0, len(w)+4)
	edits1(w, buf, func(e []byte) bool {
		inner = edits1(string(e), inner, func(c []byte) bool {
			if len(c) >= len(w)-1 && len(c) > 0 && c[0] == w[0] {
				if n := vocab[string(c)].weight(); n > 0 && better(string(c), n, far, farN) {
					far, farN = string(c), n
				}
			}
			return true
		})
		return true
	})
	if best != "" && (far == "" || farN < 8*bestN) {
		return best
	}
	if far != "" {
		return far
	}
	return w
}

// Dict is a vocabulary with a memory of the words it has corrected: the
// two-letter search for one unknown word is the costly part (~8 ms for a
// 7-letter word), and the same typos come back again and again. The memory
// is bounded (memoMax words, then started afresh) and lives as long as the
// vocabulary it was made from.
type Dict struct {
	words map[string]entry
	// catalog is how many words the titles and plots have (Knows reads
	// only those).
	catalog int
	mu      sync.Mutex
	memo    map[string]string
}

const memoMax = 50_000

// NewDict merges a vocabulary (Keep) and its name words (KeepNames) into
// one map, so a candidate is one lookup. Either may be empty.
func NewDict(words, names map[string]int) *Dict {
	m := make(map[string]entry, max(len(words), len(names)))
	for w, n := range words {
		m[w] = entry{seen: clamp(n)}
	}
	for w, n := range names {
		e := m[w]
		e.people = clamp(n)
		m[w] = e
	}
	return &Dict{words: m, catalog: len(words), memo: map[string]string{}}
}

// clamp keeps a count in an int32 (the entries are kept small; no word is
// used two billion times).
func clamp(n int) int32 { return int32(min(max(n, 0), 1<<31-1)) }

// Len is how many words the vocabulary has, names (and their pairs)
// included.
func (d *Dict) Len() int { return len(d.words) }

func (d *Dict) word(w string) string {
	d.mu.Lock()
	got, ok := d.memo[w]
	d.mu.Unlock()
	if ok {
		return got
	}
	got = correctWord(w, d.words)
	d.mu.Lock()
	if len(d.memo) >= memoMax {
		d.memo = map[string]string{}
	}
	d.memo[w] = got
	d.mu.Unlock()
	return got
}

// Correct is Dict.Correct with a one-off dictionary.
func Correct(query string, vocab, names map[string]int) string {
	return NewDict(vocab, names).Correct(query)
}

// Correct is the query with its typos fixed (lowercase; a word left as it
// was keeps its accents), or as it was when nothing needed fixing or there
// is no vocabulary yet.
func (d *Dict) Correct(query string) string {
	vocab := d.words
	ts := tokens(query)
	if len(vocab) == 0 || len(ts) == 0 {
		return query
	}
	out := make([]string, 0, len(ts))
	changed := false
	for i := 0; i < len(ts); i++ {
		w := ts[i].word
		// A word split by a stray space: "fo r" -> "for".
		if i+1 < len(ts) && vocab[w].weight() < common && len(ts[i+1].word) <= 2 && vocab[w+ts[i+1].word].weight() >= common {
			out = append(out, w+ts[i+1].word)
			changed = true
			i++
			continue
		}
		got := ""
		if fixable(w, vocab[w]) {
			got = d.nameNext(ts, i)
		}
		if got == "" {
			got = d.word(w)
		}
		if got != w {
			out = append(out, got)
			changed = true
		} else {
			out = append(out, ts[i].typed)
		}
	}
	if !changed {
		return query
	}
	return strings.Join(out, " ")
}

// nameNext is the fix for word i when it sits next to a word of a name
// and is one letter from a word that completes a known pair with it
// ("seth rogn": "rogen", from "seth rogen"), the pair most people have
// winning (ties alphabetically); "" when there is none. No memory is kept:
// it depends on the neighbours, and is only one letter's edits (a few
// hundred lookups).
func (d *Dict) nameNext(ts []token, i int) string {
	var prev, next string
	if i > 0 && d.words[ts[i-1].word].people > 0 {
		prev = ts[i-1].word
	}
	if i+1 < len(ts) && d.words[ts[i+1].word].people > 0 {
		next = ts[i+1].word
	}
	if prev == "" && next == "" {
		return ""
	}
	best, bestN := "", 0
	pair := make([]byte, 0, len(prev)+len(next)+len(ts[i].word)+4)
	edits1(ts[i].word, make([]byte, 0, len(ts[i].word)+2), func(c []byte) bool {
		if d.words[string(c)].people == 0 {
			return true
		}
		n := 0
		if prev != "" {
			pair = append(append(append(pair[:0], prev...), ' '), c...)
			n += int(d.words[string(pair)].people)
		}
		if next != "" {
			pair = append(append(append(pair[:0], c...), ' '), next...)
			n += int(d.words[string(pair)].people)
		}
		if n > 0 && better(string(c), n, best, bestN) {
			best, bestN = string(c), n
		}
		return true
	})
	return best
}

// stopWords carry no meaning of their own: "the zzzxqqwv" is as empty as
// "zzzxqqwv" (Knows).
var stopWords = map[string]bool{"a": true, "an": true, "the": true, "of": true, "and": true, "or": true, "in": true,
	"on": true, "at": true, "to": true, "for": true, "with": true, "by": true, "from": true, "is": true, "it": true}

// Knows reports whether the query has a word the catalog's titles and
// plots use (a stop word aside), so a search by meaning has something to
// go on. A name alone ("Chalamet") does not count: the plots don't name
// actors, so by meaning it would find unrelated titles; by keywords TMDB's
// search still finds the person. With no vocabulary yet, or a query in
// another script (the vocabulary is a-z words only), there is no telling:
// true. Search reads false as "keywords only": the embedder turns
// "zzzxqqwv" into a vector like any other, and its nearest neighbours are
// unrelated titles, not "nothing found".
func (d *Dict) Knows(query string) bool {
	ts := tokens(query)
	if d.catalog == 0 || len(ts) == 0 {
		return true
	}
	for _, t := range ts {
		if !stopWords[t.word] && d.words[t.word].seen > 0 {
			return true
		}
	}
	return false
}

// Vocab reads the vocabulary from app_settings at most once per TTL in this
// process (it changes once a week, with the catalog).
type Vocab struct {
	q   *store.Queries
	ttl time.Duration

	mu   sync.Mutex
	at   time.Time
	dict *Dict
}

// NewVocab makes the reader.
func NewVocab(q *store.Queries) *Vocab { return &Vocab{q: q, ttl: time.Hour} }

// Get is the vocabulary (empty when the catalog job has not built one). A
// database failure is returned; a stored value that is not JSON is too
// (the Python silently searched without corrections forever).
func (v *Vocab) Get(ctx context.Context) (*Dict, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.dict != nil && time.Since(v.at) < v.ttl {
		return v.dict, nil
	}
	words, err := v.read(ctx, VocabKey)
	if err != nil {
		return nil, err
	}
	names, err := v.read(ctx, NamesKey)
	if err != nil {
		return nil, err
	}
	v.dict, v.at = NewDict(words, names), time.Now()
	return v.dict, nil
}

// read is one saved word list (empty when it was never saved).
func (v *Vocab) read(ctx context.Context, key string) (map[string]int, error) {
	raw, err := v.q.GetAppSetting(ctx, key)
	words := map[string]int{}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal([]byte(raw), &words); err != nil {
			return nil, errors.New("the spelling word list (app_settings " + key + ") is not valid JSON")
		}
	}
	return words, nil
}

// Forget drops the copy in memory (after the catalog job saved a new one,
// and in tests).
func (v *Vocab) Forget() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.dict = nil
}
