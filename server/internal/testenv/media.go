package testenv

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"movienight/server/internal/media/engine"
	"movienight/server/internal/media/mediasrv"
	"movienight/server/internal/media/probe"
	"movienight/server/internal/media/scan"
	"movienight/server/internal/testbase"
)

// MediaSecret is the test media service's shared secret.
const MediaSecret = "test-media-secret-0123"

// NoJellyfin takes Jellyfin's settings out of env: a fresh install with
// only Movie Night's own libraries.
func NoJellyfin(env testbase.Env) {
	for _, k := range []string{"JELLYFIN_BASE_URL", "JELLYFIN_PUBLIC_URL", "JELLYFIN_API_KEY", "JELLYFIN_USER_ID"} {
		delete(env, k)
	}
}

// StartMedia serves a real media service (cmd/media's handler, with real
// ffmpeg) reading folder, and points env's MEDIA_URL and MEDIA_SECRET at it.
// Library files pass through the API's stream proxy.
func StartMedia(t testing.TB, env testbase.Env, folder string) *engine.Engine {
	t.Helper()
	return StartMediaWith(t, env, folder, MediaOptions{})
}

// StartMediaDirect is StartMedia with the browser fetching library files
// straight from the media service: its public route on for env's
// PUBLIC_URL (MEDIA_ALLOWED_ORIGIN), and MEDIA_PUBLIC_URL set to its own
// address, which is another origin (another port) than the site's.
func StartMediaDirect(t testing.TB, env testbase.Env, folder string) *engine.Engine {
	t.Helper()
	return StartMediaWith(t, env, folder, MediaOptions{Direct: true})
}

// MediaOptions are how a test's media service differs from the plain one.
type MediaOptions struct {
	Direct bool // as StartMediaDirect
	// FFmpeg is the ffmpeg the engine runs ("": ffmpeg itself), e.g. a
	// wrapper that keeps a run alive so a transcode slot stays taken.
	FFmpeg string
	// MaxTranscodes is MEDIA_MAX_TRANSCODES (0: 2, as in production).
	MaxTranscodes int
}

// StartMediaWith is StartMedia with options.
func StartMediaWith(t testing.TB, env testbase.Env, folder string, o MediaOptions) *engine.Engine {
	t.Helper()
	direct := o.Direct
	if o.MaxTranscodes == 0 {
		o.MaxTranscodes = 2
	}
	// Quiet in tests; the browser tests' server (E2E_SERVE) shows the media
	// service's log, which is what explains a play that doesn't start.
	var out io.Writer = io.Discard
	if os.Getenv("E2E_SERVE") == "1" {
		out = os.Stderr
	}
	quiet := slog.New(slog.NewTextHandler(out, nil))
	prober := probe.Runner{}
	eng, err := engine.New(engine.Config{FFmpeg: o.FFmpeg, Prober: prober, CacheDir: t.TempDir(), MaxTranscodes: o.MaxTranscodes,
		HW: engine.HW{Kind: "none"}, Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(eng.Close)
	ms := &mediasrv.Server{Secret: MediaSecret, Allowed: []string{folder}, Engine: eng, Log: quiet,
		Scanner: &scan.Scanner{Prober: prober, Workers: 2, Allowed: []string{folder}}}
	if direct {
		u, err := url.Parse(env["PUBLIC_URL"])
		if err != nil || u.Host == "" {
			t.Fatalf("StartMediaDirect needs env's PUBLIC_URL, not %q", env["PUBLIC_URL"])
		}
		ms.Origin = u.Scheme + "://" + u.Host
	}
	srv := httptest.NewServer(ms.Handler())
	t.Cleanup(srv.Close)
	env["MEDIA_URL"], env["MEDIA_SECRET"] = srv.URL, MediaSecret
	if direct {
		env["MEDIA_PUBLIC_URL"] = srv.URL
	}
	return eng
}
