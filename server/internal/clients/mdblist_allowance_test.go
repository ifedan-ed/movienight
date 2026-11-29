package clients_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"movienight/server/internal/clients"
	"movienight/server/internal/testbase"
)

// A refusal leaves MDBList alone until the time MDBList names (Retry-After,
// else X-RateLimit-Reset), at least MDBListDownFor and at most a day; the
// allowance it stated comes with the error.
func TestAMDBListRefusalWaitsAsLongAsMDBListSays(t *testing.T) {
	_, kv := testbase.Conns(t)
	ctx := context.Background()
	reset := time.Now().Add(5 * time.Hour).Unix()
	for _, c := range []struct {
		name    string
		headers map[string]string
		min     time.Duration
		max     time.Duration
	}{
		{"nothing named", nil, clients.MDBListDownFor - time.Minute, clients.MDBListDownFor},
		{"Retry-After", map[string]string{"Retry-After": "3600"}, 59 * time.Minute, time.Hour},
		{"reset header", map[string]string{"X-RateLimit-Limit": "1000", "X-RateLimit-Remaining": "0",
			"X-RateLimit-Reset": fmt.Sprint(reset)}, 4*time.Hour + 58*time.Minute, 5 * time.Hour},
		{"over a day", map[string]string{"Retry-After": "999999"}, clients.MaxRefusedFor - time.Minute, clients.MaxRefusedFor},
		{"sooner than the usual wait", map[string]string{"Retry-After": "5"}, clients.MDBListDownFor - time.Minute, clients.MDBListDownFor},
	} {
		_ = kv.Do(ctx, kv.B().Flushdb().Build()).Error()
		s := upstream(t, func(w http.ResponseWriter, r *http.Request) {
			for k, v := range c.headers {
				w.Header().Set(k, v)
			}
			w.WriteHeader(http.StatusTooManyRequests)
		})
		m := clients.NewMDBList(http.DefaultClient, s.URL, "k", kv, quiet)
		_, a, err := m.MediaInfoBatch(ctx, "movie", []int{1})
		var refused *clients.MDBListRefused
		if !errors.As(err, &refused) {
			t.Fatal(c.name, err)
		}
		ttl, _ := kv.Do(ctx, kv.B().Pttl().Key("breaker:mdblist").Build()).AsInt64()
		if d := time.Duration(ttl) * time.Millisecond; d < c.min || d > c.max {
			t.Errorf("%s: left alone for %s", c.name, d)
		}
		if c.name == "reset header" && (a.Limit != 1000 || a.Remaining != 0 || refused.Allowance.Reset.Unix() != reset) {
			t.Errorf("allowance %+v / %+v", a, refused.Allowance)
		}
	}
}

// The batch lookup: one POST of the ids as text, the answer keyed by TMDB
// id, titles MDBList left out missing, the allowance from the headers; and
// more than MaxBatch titles refused before any request.
func TestMDBListBatchLookup(t *testing.T) {
	_, kv := testbase.Conns(t)
	var got string
	s := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 200)
		n, _ := r.Body.Read(buf)
		got = r.Method + " " + r.URL.Path + " " + string(buf[:n])
		w.Header().Set("X-RateLimit-Limit", "1000")
		w.Header().Set("X-RateLimit-Remaining", "998")
		w.Header().Set("X-RateLimit-Reset", "1795564800")
		fmt.Fprint(w, `[{"ids": {"tmdb": 1399}, "score": 80, "ratings": [{"source": "popcorn", "score": 91}]}]`)
	})
	m := clients.NewMDBList(http.DefaultClient, s.URL, "k", kv, quiet)
	infos, a, err := m.MediaInfoBatch(context.Background(), "tv", []int{1399, 5})
	if err != nil || got != `POST /tmdb/show {"ids":["1399","5"]}` {
		t.Fatal(got, err)
	}
	if len(infos) != 1 || clients.RatingsOf(infos[1399])["rt_audience"] != 91 || infos[5] != nil {
		t.Fatal(infos)
	}
	if a.Limit != 1000 || a.Remaining != 998 || a.Reset.Unix() != 1795564800 {
		t.Fatal(a)
	}
	if _, _, err := m.MediaInfoBatch(context.Background(), "tv", make([]int, clients.MaxBatch+1)); err == nil {
		t.Fatal("201 titles in a batch")
	}
}
