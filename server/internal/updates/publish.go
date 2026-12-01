package updates

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/andybalholm/brotli"
	"golang.org/x/sync/errgroup"
)

// timeFormat is createdAt's form: ISO 8601 in UTC with milliseconds, the
// form EAS sends and both clients parse (RCTConvert.nsDate on iOS).
const timeFormat = "2006-01-02T15:04:05.000Z"

// Publication is what `admin updates publish` hands over: one platform's
// export plus where it goes.
type Publication struct {
	Export  *Export
	Channel string
	Runtime string
	// ExpoConfig is `npx expo config --type public --json` of the checkout
	// the export was made from. It goes into the manifest as
	// extra.expoClient, which is what Constants.expoConfig reads in an app
	// running the update (the app reads its version from there for its
	// error reports), and it says where the app fetches updates
	// (CheckAppConfig).
	ExpoConfig map[string]any
	// PublicURL is the server's address (PUBLIC_URL); the asset URLs in
	// the signed manifest are built from it.
	PublicURL string
	Message   string
	Commit    string
	Now       time.Time
}

// CheckAppConfig checks that an app config (`npx expo config --type
// public --json`) is one for this server: updates.url must be this
// server's manifest address. A config for EAS (u.expo.dev) is refused: the
// builds made from it never ask here, so an update published from it would
// reach nobody.
//
// The code signing settings are not in the public config (Expo leaves
// updates.codeSigningCertificate and codeSigningMetadata out of it by
// design); mobile/scripts/publish-update.sh reads them from the full
// config and hands over the key id and the certificate file, which
// NewSigner checks.
func CheckAppConfig(expoConfig map[string]any, publicURL string) error {
	u, _ := expoConfig["updates"].(map[string]any)
	want := strings.TrimRight(publicURL, "/") + ManifestPath
	if got, _ := u["url"].(string); got != want {
		return fmt.Errorf("the app config's updates.url is %q, not this server's %q: builds from this checkout don't ask this server", got, want)
	}
	return nil
}

// Publish builds the signed manifest for p and its files, ready for
// Store.Save. It reads nothing and writes nothing itself.
func Publish(p Publication, signer *Signer) (Row, []StoredFile, error) {
	if err := checkLine(p.Channel, p.Export.Platform, p.Runtime); err != nil {
		return Row{}, nil, err
	}
	if err := CheckAppConfig(p.ExpoConfig, p.PublicURL); err != nil {
		return Row{}, nil, err
	}
	base := strings.TrimRight(p.PublicURL, "/") + AssetPrefix
	asset := func(f File) Asset {
		return Asset{Hash: f.Hash, Key: f.Key, ContentType: f.ContentType, FileExtension: f.Ext, URL: base + f.Hash}
	}
	id, err := newUUID()
	if err != nil {
		return Row{}, nil, err
	}
	m := Manifest{
		ID:             id,
		CreatedAt:      p.Now.UTC().Format(timeFormat),
		RuntimeVersion: p.Runtime,
		LaunchAsset:    asset(p.Export.Bundle),
		Assets:         make([]Asset, 0, len(p.Export.Assets)),
		Metadata:       map[string]string{},
		Extra:          map[string]any{"expoClient": p.ExpoConfig},
	}
	m.LaunchAsset.FileExtension = "" // the spec: ignored for the launch asset, SHOULD be omitted
	for _, f := range p.Export.Assets {
		m.Assets = append(m.Assets, asset(f))
	}
	body, err := json.Marshal(m)
	if err != nil {
		return Row{}, nil, err
	}
	sig, err := signer.Sign(body)
	if err != nil {
		return Row{}, nil, err
	}
	files, err := compressAll(append([]File{p.Export.Bundle}, p.Export.Assets...))
	if err != nil {
		return Row{}, nil, err
	}
	return Row{ID: id, Channel: p.Channel, Platform: p.Export.Platform, Runtime: p.Runtime, Kind: KindUpdate,
		Body: body, Signature: sig, Message: p.Message, Commit: p.Commit, CreatedAt: p.Now}, files, nil
}

// RollBack builds the signed rollBackToEmbedded directive for a line: the
// phones on it go back to the JavaScript built into the app, at their next
// start. Publishing an update to the line afterwards supersedes it.
func RollBack(channel, platform, runtime, message string, now time.Time, signer *Signer) (Row, error) {
	if err := checkLine(channel, platform, runtime); err != nil {
		return Row{}, err
	}
	id, err := newUUID()
	if err != nil {
		return Row{}, err
	}
	body, err := json.Marshal(Directive{Type: DirectiveRollBack,
		Parameters: map[string]any{"commitTime": now.UTC().Format(timeFormat)}})
	if err != nil {
		return Row{}, err
	}
	sig, err := signer.Sign(body)
	if err != nil {
		return Row{}, err
	}
	return Row{ID: id, Channel: channel, Platform: platform, Runtime: runtime, Kind: KindRollback,
		Body: body, Signature: sig, Message: message, CreatedAt: now}, nil
}

func checkLine(channel, platform, runtime string) error {
	switch {
	case !ValidChannel(channel):
		return fmt.Errorf("channel %q: lowercase letters, digits, dot, dash and underscore", channel)
	case !ValidPlatform(platform):
		return fmt.Errorf("platform %q: ios or android", platform)
	case !ValidRuntime(runtime):
		return fmt.Errorf("runtime version %q: 1 to 255 printable characters", runtime)
	}
	return nil
}

// compressAll makes each file's gzip and Brotli copies, in parallel (the
// bundle dominates: Brotli at its best level takes a few seconds on 4 MB,
// once per publish, and saves every phone that much download each time).
func compressAll(in []File) ([]StoredFile, error) {
	out := make([]StoredFile, len(in))
	var g errgroup.Group
	g.SetLimit(4)
	for i, f := range in {
		g.Go(func() error {
			gz, err := gzipBytes(f.Body)
			if err != nil {
				return err
			}
			br, err := brotliBytes(f.Body)
			if err != nil {
				return err
			}
			out[i] = StoredFile{Hash: f.Hash, ContentType: f.ContentType, Body: f.Body, Gzip: gz, Brotli: br}
			return nil
		})
	}
	return out, g.Wait()
}

func gzipBytes(b []byte) ([]byte, error) {
	var buf bytes.Buffer
	w, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(b); err != nil {
		return nil, err
	}
	err = w.Close()
	return buf.Bytes(), err
}

func brotliBytes(b []byte) ([]byte, error) {
	var buf bytes.Buffer
	w := brotli.NewWriterLevel(&buf, brotli.BestCompression)
	if _, err := w.Write(b); err != nil {
		return nil, err
	}
	err := w.Close()
	return buf.Bytes(), err
}

// newUUID is a random (version 4) UUID, which the spec requires of a
// manifest id.
func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
