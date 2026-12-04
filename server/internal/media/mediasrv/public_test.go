package mediasrv

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"movienight/server/internal/media/engine"
	"movienight/server/internal/media/mediatest"
	"movienight/server/internal/media/probe"
	"movienight/server/internal/media/protocol"
	"movienight/server/internal/media/scan"
	"movienight/server/internal/ticket"
)

const (
	testSecret = "test-media-secret-0123"
	siteOrigin = "https://movies.example"
)

// apiMAC stands in for the API's own key (crypto.Keys.StreamMAC), which
// the media service never holds.
func apiMAC(b []byte) []byte {
	m := hmac.New(sha256.New, []byte("the API's SECRET_KEY"))
	m.Write(b)
	return m.Sum(nil)
}

type fixture struct {
	srv    *httptest.Server
	folder string
	mp4    string // H.264/AAC MP4: the file itself
	mkv    string // H.264 in Matroska, a German SRT beside it: a remux
	hevc   string // embedded SRT and ASS, an attached font
	// api signs as the API does with MEDIA_PUBLIC_URL set.
	api *ticket.Signer
}

func newFixture(t *testing.T, origin string) *fixture {
	t.Helper()
	mediatest.FFmpeg(t)
	folder := t.TempDir()
	f := &fixture{folder: folder, mp4: filepath.Join(folder, "Films", "A (2001).mp4"),
		mkv: filepath.Join(folder, "Films", "B (2002).mkv"), hevc: filepath.Join(folder, "Films", "C (2003).mkv")}
	mediatest.H264MP4(t, f.mp4)
	mediatest.H264MKV(t, f.mkv)
	mediatest.Sidecar(t, f.mkv, "de")
	mediatest.HEVCWithTracks(t, f.hevc)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng, err := engine.New(engine.Config{Prober: probe.Runner{}, CacheDir: t.TempDir(), MaxTranscodes: 2, HW: engine.HW{Kind: "none"}, Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(eng.Close)
	s := &Server{Secret: testSecret, Allowed: []string{folder}, Origin: origin, Engine: eng, Log: quiet,
		Scanner: &scan.Scanner{Prober: probe.Runner{}, Workers: 1, Allowed: []string{folder}}}
	f.srv = httptest.NewServer(s.Handler())
	t.Cleanup(f.srv.Close)
	f.api = ticket.NewSigner(ticket.Keys{API: apiMAC, Media: ticket.MediaMAC(testSecret), SignLibraryWithMedia: true}, nil)
	return f
}

func (f *fixture) ticket(file, plan string) string {
	return f.api.Sign(ticket.Claims{Member: 1, Item: "lib-1", Source: "lib-1", Play: "play-" + filepath.Base(file), File: file, Plan: plan})
}

func do(t *testing.T, method, u string, hdr ...string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, u, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

const remux = "a=1&ac=1&m=remux"

// The ticketed paths answer as the API's proxy does: Range on the file,
// HLS, subtitles embedded and beside the video, fonts; the proxy's
// Cache-Control; the site's origin allowed to read them.
func TestPublicServesTicketedPaths(t *testing.T) {
	f := newFixture(t, siteOrigin)
	base := f.srv.URL + protocol.StreamPrefix

	tk := f.ticket(f.mp4, "m=direct")
	resp, body := do(t, "GET", base+tk+"/stream.mp4", "Range", "bytes=0-99", "Origin", siteOrigin)
	if resp.StatusCode != 206 || len(body) != 100 || resp.Header.Get("Content-Type") != "video/mp4" ||
		!strings.HasPrefix(resp.Header.Get("Content-Range"), "bytes 0-99/") || resp.Header.Get("Cache-Control") != cacheNever {
		t.Fatalf("range: %d %d %v", resp.StatusCode, len(body), resp.Header)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != siteOrigin ||
		!strings.Contains(resp.Header.Get("Access-Control-Expose-Headers"), "Content-Range") {
		t.Fatalf("CORS headers %v", resp.Header)
	}
	// The whole file goes through the chunked sendfile copy.
	whole, all := do(t, "GET", base+tk+"/stream.mp4")
	if whole.StatusCode != 200 || int64(len(all)) != whole.ContentLength || len(all) < 10000 {
		t.Fatalf("whole file: %d %d of %d", whole.StatusCode, len(all), whole.ContentLength)
	}
	if resp, body := do(t, "HEAD", base+tk+"/stream.mp4"); resp.StatusCode != 200 || body != "" || resp.ContentLength != int64(len(all)) {
		t.Fatalf("HEAD: %d %q %d", resp.StatusCode, body, resp.ContentLength)
	}
	// A file of several sendfile chunks, whole and a range across chunks,
	// byte for byte (the file route reads no video, so any bytes do).
	big := make([]byte, 3*sendChunk+12345)
	for i := range big {
		big[i] = byte(i * 7)
	}
	bigPath := filepath.Join(f.folder, "Films", "Big (2004).mp4")
	if err := os.WriteFile(bigPath, big, 0o644); err != nil {
		t.Fatal(err)
	}
	btk := f.ticket(bigPath, "m=direct")
	if resp, b := do(t, "GET", base+btk+"/stream.mp4"); resp.StatusCode != 200 || b != string(big) {
		t.Fatalf("big file: %d, %d bytes of %d", resp.StatusCode, len(b), len(big))
	}
	from, to := sendChunk-10, 2*sendChunk+10
	if resp, b := do(t, "GET", base+btk+"/stream.mp4", "Range", fmt.Sprintf("bytes=%d-%d", from, to)); resp.StatusCode != 206 || b != string(big[from:to+1]) {
		t.Fatalf("big range: %d, %d bytes", resp.StatusCode, len(b))
	}
	// If-Range with another date: the whole file, not the range.
	if resp, _ := do(t, "GET", base+tk+"/stream.mp4", "Range", "bytes=0-9", "If-Range", "Mon, 02 Jan 2006 15:04:05 GMT"); resp.StatusCode != 200 {
		t.Fatalf("If-Range: %d", resp.StatusCode)
	}

	tk = f.ticket(f.mkv, remux)
	resp, list := do(t, "GET", base+tk+"/main.m3u8")
	if resp.StatusCode != 200 || !strings.Contains(list, "hls/1.m4s") || resp.Header.Get("Cache-Control") != cacheNever ||
		resp.Header.Get("Content-Type") != "application/vnd.apple.mpegurl" {
		t.Fatalf("playlist: %d %v %s", resp.StatusCode, resp.Header, list)
	}
	if resp, _ := do(t, "GET", base+tk+"/hls/init.mp4"); resp.StatusCode != 200 {
		t.Fatalf("init: %d", resp.StatusCode)
	}
	resp, seg := do(t, "GET", base+tk+"/hls/1.m4s")
	if resp.StatusCode != 200 || len(seg) < 1000 || resp.Header.Get("Cache-Control") != cacheLong ||
		resp.Header.Get("Content-Type") != "video/iso.segment" {
		t.Fatalf("segment: %d %d %v", resp.StatusCode, len(seg), resp.Header)
	}
	resp, sub := do(t, "GET", base+tk+"/subtitles/2.vtt?name="+strings.ReplaceAll("B (2002).de.srt", " ", "%20"))
	if resp.StatusCode != 200 || !strings.Contains(sub, "Hello there") || resp.Header.Get("Access-Control-Allow-Origin") != siteOrigin {
		t.Fatalf("external subtitle: %d %q", resp.StatusCode, sub)
	}
	// A name that is not one of the file's own.
	if resp, _ := do(t, "GET", base+tk+"/subtitles/2.vtt?name=..%2F..%2Fetc%2Fpasswd"); resp.StatusCode != 404 {
		t.Fatalf("a foreign name: %d", resp.StatusCode)
	}

	tk = f.ticket(f.hevc, "m=direct")
	if resp, b := do(t, "GET", base+tk+"/subtitles/3.vtt"); resp.StatusCode != 200 || !strings.Contains(b, "Hello there") ||
		resp.Header.Get("Content-Type") != "text/vtt; charset=utf-8" {
		t.Fatalf("embedded subtitle: %d %q", resp.StatusCode, b)
	}
	if resp, b := do(t, "GET", base+tk+"/subtitles/4.ass"); resp.StatusCode != 200 || !strings.Contains(b, "Styled line") {
		t.Fatalf("ASS: %d %q", resp.StatusCode, b)
	}
	if resp, b := do(t, "GET", base+tk+"/attachments/5"); resp.StatusCode != 200 || b != "not really a font, but bytes all the same" ||
		resp.Header.Get("Cache-Control") != cacheLong || resp.Header.Get("Content-Type") != "font/ttf" ||
		resp.Header.Get("Content-Security-Policy") != "sandbox" {
		t.Fatalf("font: %d %q %v", resp.StatusCode, b, resp.Header)
	}
	// The HTML attachment is not a font: never served, whatever its tag.
	if resp, b := do(t, "GET", base+tk+"/attachments/6"); resp.StatusCode != 404 || strings.Contains(b, "script") {
		t.Fatalf("HTML attachment: %d %q", resp.StatusCode, b)
	}
	for _, rel := range []string{"x", "hls/1.ts", "master.m3u8", "subtitles/3.srt", "attachments/x"} {
		if resp, _ := do(t, "GET", base+tk+"/"+rel); resp.StatusCode != 404 {
			t.Errorf("%s: %d, want 404", rel, resp.StatusCode)
		}
	}
}

// The ticket is checked before anything is opened: forged, expired,
// tampered and API-signed tickets get 403, as from the proxy, and so does
// a properly signed ticket for a file outside the media folders.
func TestPublicRefusesBadTickets(t *testing.T) {
	f := newFixture(t, siteOrigin)
	base := f.srv.URL + protocol.StreamPrefix
	claims := ticket.Claims{Member: 1, Item: "lib-1", Source: "lib-1", Play: "p", File: f.mp4, Plan: "m=direct"}
	good := f.api.Sign(claims)

	past := ticket.NewSigner(ticket.Keys{Media: ticket.MediaMAC(testSecret), SignLibraryWithMedia: true},
		func() time.Time { return time.Now().Add(-ticket.Life - time.Minute) })
	proxyMode := ticket.NewSigner(ticket.Keys{API: apiMAC, Media: ticket.MediaMAC(testSecret)}, nil)
	otherSecret := ticket.NewSigner(ticket.Keys{Media: ticket.MediaMAC("another-secret-4567"), SignLibraryWithMedia: true}, nil)
	outside := claims
	outside.File = "/etc/passwd.mkv"
	for name, tk := range map[string]string{
		"garbage":         "abc.def",
		"expired":         past.Sign(claims),
		"API's own key":   proxyMode.Sign(claims),
		"other secret":    otherSecret.Sign(claims),
		"tampered":        good[:len(good)-2] + "AA",
		"mark taken away": strings.TrimPrefix(good, "m."),
	} {
		resp, _ := do(t, "GET", base+tk+"/stream.mp4", "Origin", siteOrigin)
		if resp.StatusCode != 403 {
			t.Errorf("%s: %d, want 403", name, resp.StatusCode)
		}
		// The player reads the status across origins: the error carries
		// the CORS header too, and is never cached.
		if resp.Header.Get("Access-Control-Allow-Origin") != siteOrigin || resp.Header.Get("Cache-Control") == cacheLong {
			t.Errorf("%s: headers %v", name, resp.Header)
		}
	}
	if resp, _ := do(t, "GET", base+f.api.Sign(outside)+"/stream.mkv"); resp.StatusCode != 403 {
		t.Fatalf("outside the folders: %d", resp.StatusCode)
	}
	if resp, _ := do(t, "GET", base+good+"/stream.mp4"); resp.StatusCode != 200 {
		t.Fatalf("the good ticket: %d", resp.StatusCode)
	}
}

func TestPublicPreflight(t *testing.T) {
	f := newFixture(t, siteOrigin)
	resp, _ := do(t, "OPTIONS", f.srv.URL+protocol.StreamPrefix+"any/stream.mp4",
		"Origin", siteOrigin, "Access-Control-Request-Method", "GET", "Access-Control-Request-Headers", "range")
	h := resp.Header
	if resp.StatusCode != 204 || h.Get("Access-Control-Allow-Origin") != siteOrigin ||
		!strings.Contains(h.Get("Access-Control-Allow-Headers"), "Range") || !strings.Contains(h.Get("Access-Control-Allow-Methods"), "GET") {
		t.Fatalf("preflight: %d %v", resp.StatusCode, h)
	}
	// Another site's page is told the one allowed origin, which its
	// browser then refuses.
	resp, _ = do(t, "GET", f.srv.URL+protocol.StreamPrefix+f.ticket(f.mp4, "m=direct")+"/stream.mp4", "Origin", "https://evil.example")
	if resp.Header.Get("Access-Control-Allow-Origin") != siteOrigin {
		t.Fatalf("another origin: %v", resp.Header)
	}
}

// The API's routes still need the shared secret; a ticket opens nothing
// there, and the public route is off without MEDIA_ALLOWED_ORIGIN.
func TestPublicLeavesTheAPIRoutesBehindTheSecret(t *testing.T) {
	f := newFixture(t, siteOrigin)
	file := f.srv.URL + protocol.File + "?file=" + strings.ReplaceAll(f.mp4, " ", "%20")
	for _, path := range []string{file, f.srv.URL + protocol.Status} {
		if resp, _ := do(t, "GET", path); resp.StatusCode != 401 {
			t.Errorf("%s without the secret: %d", path, resp.StatusCode)
		}
		if resp, _ := do(t, "GET", path, "Authorization", "Bearer "+f.ticket(f.mp4, "m=direct")); resp.StatusCode != 401 {
			t.Errorf("%s with a ticket as the bearer: %d", path, resp.StatusCode)
		}
	}
	if resp, _ := do(t, "GET", file, "Authorization", "Bearer "+testSecret); resp.StatusCode != 200 {
		t.Fatalf("with the secret: %d", resp.StatusCode)
	}
	if resp, _ := do(t, "POST", f.srv.URL+protocol.Stop+"?play=p"); resp.StatusCode != 401 {
		t.Fatalf("stop without the secret: %d", resp.StatusCode)
	}

	off := newFixture(t, "")
	if resp, _ := do(t, "GET", off.srv.URL+protocol.StreamPrefix+off.ticket(off.mp4, "m=direct")+"/stream.mp4"); resp.StatusCode != 404 {
		t.Fatalf("public route without an origin: %d", resp.StatusCode)
	}
}

// An error answer (all transcodes busy, say) is never cached, whatever
// the route's Cache-Control for success.
func TestPublicWriterCachesSuccessOnly(t *testing.T) {
	for code, want := range map[int]string{200: cacheLong, 206: cacheLong, 304: cacheLong, 503: "no-store", 404: "no-store"} {
		rec := httptest.NewRecorder()
		pw := &publicWriter{ResponseWriter: rec, rc: http.NewResponseController(rec), cache: cacheLong}
		pw.WriteHeader(code)
		if got := rec.Header().Get("Cache-Control"); got != want {
			t.Errorf("%d: %q, want %q", code, got, want)
		}
	}
}

// POST /v1/prepare starts the play's ffmpeg for the API (behind the
// secret, as every /v1/ route) and answers at once with 204; the job is
// then running before any HLS request came. A direct plan has no ffmpeg
// and is refused.
func TestPrepareRoute(t *testing.T) {
	f := newFixture(t, "")
	q := "?file=" + url.QueryEscape(f.mkv) + "&plan=" + url.QueryEscape(remux) + "&play=early&at=7"
	if resp, _ := do(t, "POST", f.srv.URL+protocol.Prepare+q); resp.StatusCode != 401 {
		t.Fatalf("prepare without the secret: %d", resp.StatusCode)
	}
	resp, _ := do(t, "POST", f.srv.URL+protocol.Prepare+q, "Authorization", "Bearer "+testSecret)
	if resp.StatusCode != 204 {
		t.Fatalf("prepare: %d", resp.StatusCode)
	}
	_, st := do(t, "GET", f.srv.URL+protocol.Status, "Authorization", "Bearer "+testSecret)
	if !strings.Contains(st, `"jobs":1`) {
		t.Fatalf("status after prepare: %s", st)
	}
	direct := "?file=" + url.QueryEscape(f.mp4) + "&plan=m%3Ddirect&play=d"
	if resp, _ := do(t, "POST", f.srv.URL+protocol.Prepare+direct, "Authorization", "Bearer "+testSecret); resp.StatusCode != 400 {
		t.Fatalf("prepare of a direct plan: %d", resp.StatusCode)
	}
}
