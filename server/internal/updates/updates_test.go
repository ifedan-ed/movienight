package updates

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testKeys is a key pair and a certificate shaped like the one
// `npx expo-updates codesigning:generate` makes: self-signed, Digital
// Signature, Code Signing.
type testKeys struct {
	keyPEM, certPEM []byte
}

func makeKeys(t testing.TB, mutate func(*x509.Certificate)) testKeys {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "Movie Night test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning},
	}
	if mutate != nil {
		mutate(tmpl)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	p8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return testKeys{
		keyPEM:  pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: p8}),
		certPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
	}
}

func (k testKeys) signer(t testing.TB) *Signer {
	t.Helper()
	s, err := NewSigner(k.keyPEM, k.certPEM, "main", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSignatureVerifiesWithTheCertificateOnly(t *testing.T) {
	k := makeKeys(t, nil)
	body := []byte(`{"id":"x"}`)
	h, err := k.signer(t).Sign(body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, `sig="`) || !strings.HasSuffix(h, `, keyid="main", alg="rsa-v1_5-sha256"`) {
		t.Fatalf("header: %s", h)
	}
	if err := Verify(k.certPEM, h, body, "main", time.Now()); err != nil {
		t.Fatal(err)
	}
	// One byte changed, another key id, another certificate: all refused.
	if Verify(k.certPEM, h, []byte(`{"id":"y"}`), "main", time.Now()) == nil {
		t.Fatal("a changed body verified")
	}
	if Verify(k.certPEM, h, body, "other", time.Now()) == nil {
		t.Fatal("another key id verified")
	}
	if Verify(makeKeys(t, nil).certPEM, h, body, "main", time.Now()) == nil {
		t.Fatal("another certificate verified")
	}
}

func TestSignerRefusesWhatPhonesWouldRefuse(t *testing.T) {
	good := makeKeys(t, nil)
	other := makeKeys(t, nil)
	cases := map[string]testKeys{
		"key of another certificate": {keyPEM: other.keyPEM, certPEM: good.certPEM},
		"no code signing usage": makeKeys(t, func(c *x509.Certificate) {
			c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		}),
		"no digital signature": makeKeys(t, func(c *x509.Certificate) { c.KeyUsage = x509.KeyUsageCertSign }),
		"expired": makeKeys(t, func(c *x509.Certificate) {
			c.NotBefore, c.NotAfter = time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour)
		}),
	}
	for name, k := range cases {
		if _, err := NewSigner(k.keyPEM, k.certPEM, "main", time.Now()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := NewSigner(good.keyPEM, good.certPEM, "", time.Now()); err == nil {
		t.Error("an empty key id was accepted")
	}
}

// writeExport makes an `npx expo export` folder: metadata.json, a bundle,
// a picture, a font and a source map that metadata.json doesn't list.
func writeExport(t testing.TB, bundle string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"_expo/static/js/android/entry-0123.hbc":     bundle,
		"_expo/static/js/android/entry-0123.hbc.map": "the source map",
		"assets/2d743919d3b5a055bfd99f0ce0f1469f":    "a font",
		"assets/0a328cd9c1afd0afe8e3b1ec5165b1b4":    strings.Repeat("a picture ", 200),
	}
	for rel, body := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	meta := `{"version":0,"bundler":"metro","fileMetadata":{"android":{"bundle":"_expo/static/js/android/entry-0123.hbc",
		"assets":[{"path":"assets/2d743919d3b5a055bfd99f0ce0f1469f","ext":"ttf"},{"path":"assets/0a328cd9c1afd0afe8e3b1ec5165b1b4","ext":"png"},
		{"path":"assets/0a328cd9c1afd0afe8e3b1ec5165b1b4","ext":"png"}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "metadata.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestReadExportTakesOnlyListedFiles(t *testing.T) {
	ex, err := ReadExport(writeExport(t, "the bundle"), "android")
	if err != nil {
		t.Fatal(err)
	}
	if string(ex.Bundle.Body) != "the bundle" || ex.Bundle.ContentType != "application/javascript" || ex.Bundle.Ext != "" {
		t.Fatalf("bundle: %+v", ex.Bundle)
	}
	if len(ex.Assets) != 2 {
		t.Fatalf("%d assets (the picture listed twice is one, the map is none)", len(ex.Assets))
	}
	font, pic := ex.Assets[0], ex.Assets[1]
	if font.Key != "2d743919d3b5a055bfd99f0ce0f1469f" || font.Ext != ".ttf" || font.ContentType != "font/ttf" ||
		pic.ContentType != "image/png" || font.Hash != HashOf([]byte("a font")) || len(font.Hash) != 43 {
		t.Fatalf("assets: %+v %+v", font, pic)
	}
	if _, err := ReadExport(writeExport(t, "b"), "ios"); err == nil {
		t.Fatal("an export without an ios bundle was read as one")
	}

	// A path out of the folder is refused.
	dir := writeExport(t, "b")
	bad := `{"version":0,"fileMetadata":{"android":{"bundle":"../../etc/passwd","assets":[]}}}`
	_ = os.WriteFile(filepath.Join(dir, "metadata.json"), []byte(bad), 0o644)
	if _, err := ReadExport(dir, "android"); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("path out of the export: %v", err)
	}
}

func appConfig(url string) map[string]any {
	return map[string]any{
		"name": "Movie Night", "version": "1.0.0",
		// As `npx expo config --type public` has it: the url, and no code
		// signing settings (Expo leaves those out of the public config).
		"updates": map[string]any{"url": url},
	}
}

func TestOnlyAConfigForThisServerIsPublished(t *testing.T) {
	if err := CheckAppConfig(appConfig("https://mn.test/updates/manifest"), "https://mn.test/"); err != nil {
		t.Fatal(err)
	}
	if err := CheckAppConfig(appConfig("https://u.expo.dev/00000000-0000-0000-0000-000000000000"), "https://mn.test"); err == nil {
		t.Fatal("a config that asks Expo for updates was accepted")
	}
	if err := CheckAppConfig(map[string]any{"name": "x"}, "https://mn.test"); err == nil {
		t.Fatal("a config without updates was accepted")
	}
}

func TestManifestShape(t *testing.T) {
	// A fixed publish time, so createdAt can be compared exactly. The
	// certificate is made valid around that time and the signer is built
	// at it, so the test does not depend on today's date (it failed from
	// 2026-11-30 while the certificate started at time.Now()-1h).
	now := time.Date(2026, 11, 29, 20, 1, 2, 345e6, time.UTC)
	k := makeKeys(t, func(c *x509.Certificate) {
		c.NotBefore, c.NotAfter = now.Add(-time.Hour), now.Add(24*time.Hour)
	})
	signer, err := NewSigner(k.keyPEM, k.certPEM, "main", now)
	if err != nil {
		t.Fatal(err)
	}
	ex, err := ReadExport(writeExport(t, "the bundle"), "android")
	if err != nil {
		t.Fatal(err)
	}
	row, files, err := Publish(Publication{Export: ex, Channel: "production", Runtime: "abc123",
		ExpoConfig: appConfig("https://mn.test/updates/manifest"), PublicURL: "https://mn.test", Now: now}, signer)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(row.Body, &m); err != nil {
		t.Fatal(err)
	}
	if m["createdAt"] != "2026-11-29T20:01:02.345Z" || m["runtimeVersion"] != "abc123" || m["id"] != row.ID ||
		len(row.ID) != 36 || row.ID[14] != '4' {
		t.Fatalf("manifest: %s", row.Body)
	}
	launch := m["launchAsset"].(map[string]any)
	if _, has := launch["fileExtension"]; has || launch["contentType"] != "application/javascript" ||
		launch["url"] != "https://mn.test/updates/assets/"+HashOf([]byte("the bundle")) {
		t.Fatalf("launch asset: %v", launch)
	}
	for _, a := range m["assets"].([]any) {
		if a.(map[string]any)["fileExtension"] == nil {
			t.Fatalf("asset without an extension (iOS refuses it): %v", a)
		}
	}
	extra := m["extra"].(map[string]any)
	if extra["expoClient"].(map[string]any)["version"] != "1.0.0" {
		t.Fatalf("extra.expoClient: %v", extra)
	}
	if len(files) != 3 || len(files[0].Gzip) == 0 || len(files[0].Brotli) == 0 {
		t.Fatalf("files: %d", len(files))
	}
	if err := Verify(k.certPEM, row.Signature, row.Body, "main", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}

func TestNegotiation(t *testing.T) {
	cases := map[string]int{
		"multipart/mixed,application/expo+json,application/json":               formatMultipart, // Android
		"application/expo+json;q=0.9, application/json;q=0.8, multipart/mixed": formatMultipart, // the spec's example
		"application/json": formatJSON,
		"application/expo+json;q=1, multipart/mixed;q=0.5": formatJSON,
		"text/html":                             formatNone,
		"multipart/mixed;q=0, application/json": formatJSON,
		"":                                      formatMultipart,
	}
	for accept, want := range cases {
		if got := negotiate(accept); got != want {
			t.Errorf("%q: %d, want %d", accept, got, want)
		}
	}
	enc := map[string]string{"br, gzip": EncBrotli, "gzip": EncGzip, "gzip, br;q=0": EncGzip, "": EncIdentity, "identity": EncIdentity}
	for accept, want := range enc {
		if got := pickEncoding(accept); got != want {
			t.Errorf("Accept-Encoding %q: %q, want %q", accept, got, want)
		}
	}
}
