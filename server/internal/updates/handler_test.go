package updates

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/andybalholm/brotli"

	"movienight/server/internal/testbase"
)

// A phone's update request, with the headers Android's client sends
// (FileDownloader.createRequestForRemoteUpdate) and the channel header a
// build carries.
func phoneRequest(t testing.TB, base, platform, runtime, channel string, extra map[string]string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("GET", base+ManifestPath, nil)
	req.Header.Set("Accept", "multipart/mixed,application/expo+json,application/json")
	req.Header.Set("expo-platform", platform)
	req.Header.Set("expo-protocol-version", "1")
	req.Header.Set("expo-runtime-version", runtime)
	req.Header.Set("expo-channel-name", channel)
	req.Header.Set("expo-expect-signature", `sig, keyid="main", alg="rsa-v1_5-sha256"`)
	for k, v := range extra {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

// onePart reads a multipart answer's single part: its name, its
// expo-signature and its exact body.
func onePart(t testing.TB, res *http.Response) (name, sig string, body []byte) {
	t.Helper()
	mt, params, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/mixed" {
		t.Fatalf("content type %q", res.Header.Get("Content-Type"))
	}
	raw, _ := io.ReadAll(res.Body)
	// iOS reads the part's signature with a case-sensitive key: it must be
	// written exactly "expo-signature" (Go's reader below canonicalises
	// names, so the raw bytes are checked).
	if !bytes.Contains(raw, []byte("\r\nexpo-signature: ")) {
		t.Fatalf("no lowercase expo-signature part header in %q", raw[:min(len(raw), 400)])
	}
	r := multipart.NewReader(bytes.NewReader(raw), params["boundary"])
	p, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	_, disp, _ := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
	if ct := p.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("part content type %q", ct)
	}
	body, _ = io.ReadAll(p)
	sig = p.Header.Get("expo-signature")
	if _, err := r.NextPart(); err != io.EOF {
		t.Fatalf("more than one part: %v", err)
	}
	return disp["name"], sig, body
}

func TestUpdateServerConformance(t *testing.T) {
	pool, _ := testbase.Conns(t)
	ctx := context.Background()
	store := NewStore(pool)
	mux := http.NewServeMux()
	NewHandler(store, slog.New(slog.NewTextHandler(io.Discard, nil))).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	k := makeKeys(t, nil)
	signer := k.signer(t)
	publish := func(bundle, runtime string, at time.Time) Row {
		ex, err := ReadExport(writeExport(t, bundle), "android")
		if err != nil {
			t.Fatal(err)
		}
		row, files, err := Publish(Publication{Export: ex, Channel: "production", Runtime: runtime,
			ExpoConfig: appConfig(srv.URL + ManifestPath), PublicURL: srv.URL, Message: "m", Commit: "c", Now: at}, signer)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Save(ctx, row, files); err != nil {
			t.Fatal(err)
		}
		return row
	}
	common := func(res *http.Response) {
		t.Helper()
		if res.Header.Get("expo-protocol-version") != "1" || res.Header.Get("expo-sfv-version") != "0" ||
			res.Header.Get("Cache-Control") != "private, max-age=0" {
			t.Fatalf("common headers: %v", res.Header)
		}
	}

	// Nothing published: 204, with the protocol header that makes the
	// client take it as "nothing new".
	// A check by hand (no embedded update named) is not an installed build
	// and is not recorded; a build's own request is.
	res := phoneRequest(t, srv.URL, "android", "rt1", "production", nil)
	common(res)
	if res.StatusCode != 204 {
		t.Fatalf("nothing published: %d", res.StatusCode)
	}
	if _, ok, _ := store.LastAsked(ctx, "production", "android", "rt1"); ok {
		t.Fatal("a request naming no embedded update was recorded as an installed build")
	}
	phoneRequest(t, srv.URL, "android", "rt1", "production", map[string]string{"expo-embedded-update-id": "e"})
	if _, ok, _ := store.LastAsked(ctx, "production", "android", "rt1"); !ok {
		t.Fatal("the runtime asked about was not recorded")
	}

	first := publish("bundle one", "rt1", time.Now().Add(-time.Minute))
	second := publish("bundle two", "rt1", time.Now())

	// The newest update, as one signed manifest part.
	res = phoneRequest(t, srv.URL, "android", "rt1", "production", nil)
	common(res)
	if res.StatusCode != 200 {
		t.Fatalf("manifest: %d", res.StatusCode)
	}
	name, sig, body := onePart(t, res)
	if name != "manifest" || !bytes.Equal(body, second.Body) {
		t.Fatalf("part %q: %s", name, body)
	}
	if err := Verify(k.certPEM, sig, body, "main", time.Now()); err != nil {
		t.Fatalf("the served signature: %v", err)
	}
	var m Manifest
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}

	// Every asset: its hash is what the manifest says, in every encoding.
	for _, a := range append([]Asset{m.LaunchAsset}, m.Assets...) {
		for _, enc := range []string{"", "gzip", "br, gzip"} {
			req, _ := http.NewRequest("GET", a.URL, nil)
			req.Header.Set("Accept-Encoding", enc)
			// The default transport would gunzip by itself and hide the
			// header; this asks and decodes by hand.
			tr := &http.Transport{DisableCompression: true}
			ar, err := (&http.Client{Transport: tr}).Do(req)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(ar.Body)
			ar.Body.Close()
			got := ar.Header.Get("Content-Encoding")
			switch got {
			case "gzip":
				zr, err := gzip.NewReader(bytes.NewReader(raw))
				if err != nil {
					t.Fatal(err)
				}
				raw, _ = io.ReadAll(zr)
			case "br":
				raw, _ = io.ReadAll(brotli.NewReader(bytes.NewReader(raw)))
			}
			want := map[string]string{"": "", "gzip": "gzip", "br, gzip": "br"}[enc]
			if ar.StatusCode != 200 || got != want || HashOf(raw) != a.Hash || ar.Header.Get("Content-Type") != a.ContentType ||
				ar.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
				t.Fatalf("asset %s (%q): %d %q %v", a.Key, enc, ar.StatusCode, got, ar.Header)
			}
		}
	}

	// A phone already on the newest update: 204. One on the older: the newest.
	if res := phoneRequest(t, srv.URL, "android", "rt1", "production", map[string]string{"expo-current-update-id": second.ID}); res.StatusCode != 204 {
		t.Fatalf("already current: %d", res.StatusCode)
	}
	if res := phoneRequest(t, srv.URL, "android", "rt1", "production", map[string]string{"expo-current-update-id": first.ID}); res.StatusCode != 200 {
		t.Fatalf("on the older update: %d", res.StatusCode)
	}

	// Another runtime, channel or platform gets nothing of it.
	for _, other := range [][3]string{{"android", "rt2", "production"}, {"android", "rt1", "preview"}, {"ios", "rt1", "production"}} {
		if res := phoneRequest(t, srv.URL, other[0], other[1], other[2], map[string]string{"expo-embedded-update-id": "e"}); res.StatusCode != 204 {
			t.Fatalf("%v: %d", other, res.StatusCode)
		}
	}

	// The plain JSON form: the manifest is the body, its signature a header.
	res = phoneRequest(t, srv.URL, "android", "rt1", "production", map[string]string{"Accept": "application/expo+json"})
	jbody, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !bytes.Equal(jbody, second.Body) ||
		Verify(k.certPEM, res.Header.Get("expo-signature"), jbody, "main", time.Now()) != nil {
		t.Fatalf("JSON form: %d %v", res.StatusCode, res.Header)
	}

	// What the spec says to refuse.
	refused := map[string]struct {
		h    map[string]string
		code int
	}{
		"protocol 0":      {map[string]string{"expo-protocol-version": "0"}, 406},
		"no protocol":     {map[string]string{"expo-protocol-version": ""}, 406},
		"web platform":    {map[string]string{"expo-platform": "web"}, 400},
		"no runtime":      {map[string]string{"expo-runtime-version": ""}, 400},
		"no channel":      {map[string]string{"expo-channel-name": ""}, 400},
		"accepts no form": {map[string]string{"Accept": "text/html"}, 406},
	}
	for what, c := range refused {
		if res := phoneRequest(t, srv.URL, "android", "rt1", "production", c.h); res.StatusCode != c.code {
			t.Errorf("%s: %d, want %d", what, res.StatusCode, c.code)
		}
	}
	if r, _ := http.Get(srv.URL + AssetPrefix + strings.Repeat("A", 43)); r.StatusCode != 404 {
		t.Fatalf("an unknown asset: %d", r.StatusCode)
	}
	if r, _ := http.Get(srv.URL + AssetPrefix + "..%2f..%2fetc"); r.StatusCode != 404 {
		t.Fatalf("a bad asset name: %d", r.StatusCode)
	}

	// Roll back: a signed rollBackToEmbedded directive.
	rb, err := RollBack("production", "android", "rt1", "broken", time.Now().Add(time.Second), signer)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(ctx, rb, nil); err != nil {
		t.Fatal(err)
	}
	res = phoneRequest(t, srv.URL, "android", "rt1", "production", map[string]string{"expo-current-update-id": second.ID, "expo-embedded-update-id": "e"})
	name, sig, body = onePart(t, res)
	var d Directive
	_ = json.Unmarshal(body, &d)
	if name != "directive" || d.Type != "rollBackToEmbedded" || d.Parameters["commitTime"] == nil ||
		Verify(k.certPEM, sig, body, "main", time.Now()) != nil {
		t.Fatalf("directive %q: %s", name, body)
	}
	// Already on the built-in update: nothing to do. JSON only: 406.
	if res := phoneRequest(t, srv.URL, "android", "rt1", "production", map[string]string{"expo-current-update-id": "e", "expo-embedded-update-id": "e"}); res.StatusCode != 204 {
		t.Fatalf("rolled back already: %d", res.StatusCode)
	}
	if res := phoneRequest(t, srv.URL, "android", "rt1", "production", map[string]string{"Accept": "application/json"}); res.StatusCode != 406 {
		t.Fatalf("a directive as JSON: %d", res.StatusCode)
	}

	// A new update after the rollback takes over again.
	third := publish("bundle three", "rt1", time.Now().Add(2*time.Second))
	_, _, body = onePart(t, phoneRequest(t, srv.URL, "android", "rt1", "production", nil))
	if !bytes.Equal(body, third.Body) {
		t.Fatalf("after the rollback: %s", body)
	}

	// Lines and prune: one kept, the others and their files go; the kept
	// update's files stay.
	lines, err := store.Lines(ctx)
	if err != nil || len(lines) != 4 { // rt1 production (updates), and the three asked-about lines
		t.Fatalf("lines: %v %+v", err, lines)
	}
	n, f, err := store.Prune(ctx, 1)
	if err != nil || n != 3 || f != 2 { // first, second, the rollback; bundles one and two
		t.Fatalf("prune: %d %d %v", n, f, err)
	}
	for _, a := range append([]Asset{}, m.Assets...) {
		if _, _, ok, _ := store.Asset(ctx, a.Hash, ""); !ok {
			t.Fatalf("a file the kept update uses went: %s", a.Key)
		}
	}
	if _, _, ok, _ := store.Asset(ctx, m.LaunchAsset.Hash, ""); ok {
		t.Fatal("bundle two is still kept")
	}
}
