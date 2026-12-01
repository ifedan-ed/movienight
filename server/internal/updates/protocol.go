// Package updates is Movie Night's own over-the-air update server for the
// phone app (mobile/), speaking the Expo Updates protocol, version 1
// (https://docs.expo.dev/technical-specs/expo-updates-1/). It replaces
// Expo's hosted service (EAS Update) for the builds made after it went
// live; the builds already installed keep asking Expo until they are
// replaced (mobile/RELEASING.md).
//
// The parts:
//
//   - publish.go turns an `npx expo export` folder into a manifest, signs
//     it and stores it with its files (`admin updates publish`);
//   - sign.go is the code signing: RSA-SHA256 over the manifest's exact
//     bytes, the expo-signature header, and the checks that the private
//     key belongs to the certificate the app carries;
//   - store.go keeps updates, directives and files in Postgres
//     (migration 0036 says why there);
//   - handler.go answers phones: GET /updates/manifest and
//     GET /updates/assets/{hash}.
//
// Manifests and directives are signed when they are published, not when
// they are served: the private key stays in the operator's secrets and is
// only handed to the publish command, so the server, its database and its
// backups never hold anything that could sign an update.
package updates

import (
	"fmt"
	"regexp"
	"strings"
)

// The routes, outside /api/v1: they serve a multipart body and raw files,
// not the API's JSON, and the API prefix sends signed-out browsers to sign
// in, which a phone asking for an update must never get.
const (
	ManifestPath = "/updates/manifest"
	AssetPrefix  = "/updates/assets/"
)

// Protocol constants from the spec.
const (
	ProtocolVersion = "1"
	SFVVersion      = "0"
	// The only algorithm expo-updates verifies (CodeSigningConfiguration:
	// "For now only SHA256withRSA is supported").
	Algorithm = "rsa-v1_5-sha256"
	// DirectiveRollBack tells the phone to run the update built into the
	// app again, dropping every downloaded one.
	DirectiveRollBack = "rollBackToEmbedded"
)

// Kinds of row in app_updates.
const (
	KindUpdate   = "update"
	KindRollback = "rollback"
)

// Platforms the protocol knows. Anything else is refused with 400, as the
// spec asks.
var platforms = map[string]bool{"ios": true, "android": true}

// ValidPlatform says whether p is ios or android.
func ValidPlatform(p string) bool { return platforms[p] }

// A channel is what an EAS-style build sends in expo-channel-name
// (production, preview, ...). Kept to a plain shape: it is part of every
// lookup and is shown in `admin updates list`. The same rule is a CHECK in
// migration 0036.
var channelRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ValidChannel says whether c is a channel name this server accepts.
func ValidChannel(c string) bool { return channelRe.MatchString(c) }

// ValidRuntime accepts what expo-updates sends: a fingerprint hash, an app
// version, or any other printable string the app was built with.
func ValidRuntime(r string) bool {
	if r == "" || len(r) > 255 {
		return false
	}
	for _, c := range r {
		if c < 0x21 || c > 0x7e {
			return false
		}
	}
	return true
}

// hashRe is a SHA-256 in base64url without padding: 43 characters.
var hashRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// ValidHash says whether h can be an asset's hash (and so its address).
func ValidHash(h string) bool { return hashRe.MatchString(h) }

// Manifest is the manifest body of the spec. Field order here is the order
// in the signed JSON; nothing depends on it, since the exact bytes are
// stored and served as signed.
type Manifest struct {
	ID             string            `json:"id"`
	CreatedAt      string            `json:"createdAt"`
	RuntimeVersion string            `json:"runtimeVersion"`
	LaunchAsset    Asset             `json:"launchAsset"`
	Assets         []Asset           `json:"assets"`
	Metadata       map[string]string `json:"metadata"`
	Extra          map[string]any    `json:"extra"`
}

// Asset is one file of an update as the manifest names it.
type Asset struct {
	Hash        string `json:"hash"`
	Key         string `json:"key"`
	ContentType string `json:"contentType"`
	// Omitted for the launch asset, as the spec says; required by the iOS
	// client for every other asset (ExpoUpdatesUpdate.swift).
	FileExtension string `json:"fileExtension,omitempty"`
	URL           string `json:"url"`
}

// Directive is the directive body of the spec.
type Directive struct {
	Type       string         `json:"type"`
	Parameters map[string]any `json:"parameters,omitempty"`
	Extra      map[string]any `json:"extra,omitempty"`
}

// sfvString is an Expo SFV (RFC 8941) string item: quoted, with " and \
// escaped. Only printable ASCII is allowed in one, so anything else is an
// error rather than a header the client's parser would refuse.
func sfvString(s string) (string, error) {
	var b strings.Builder
	b.WriteByte('"')
	for _, c := range s {
		if c < 0x20 || c > 0x7e {
			return "", fmt.Errorf("%q can't go in a structured header", s)
		}
		if c == '"' || c == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	b.WriteByte('"')
	return b.String(), nil
}
