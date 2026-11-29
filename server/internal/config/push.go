package config

import (
	"encoding/base64"
	"regexp"
	"strings"
)

// Push is Apple's push service (APNs), for the native iPhone app's
// notifications (internal/push). Off while APNS_KEY_BASE64 is empty; with
// it, the other three are required (no value is borrowed or guessed).
type Push struct {
	// APNS_KEY_BASE64: the team's APNs auth key (the .p8 file Apple hands
	// out), base64-encoded on one line: `base64 -w0 AuthKey_XXXX.p8`.
	KeyPEM string
	// APNS_KEY_ID: the key's 10-character id (in its file name).
	KeyID string
	// APNS_TEAM_ID: the Apple team the key and the app belong to.
	TeamID string
	// APNS_TOPIC: the app's bundle id (com.example.movienight).
	Topic string
}

// On reports whether notifications are set up.
func (p Push) On() bool { return p.KeyPEM != "" }

var appleID = regexp.MustCompile(`^[A-Z0-9]{10}$`)

func (r *reader) push() Push {
	raw := r.optional("APNS_KEY_BASE64")
	p := Push{KeyID: r.optional("APNS_KEY_ID"), TeamID: r.optional("APNS_TEAM_ID"), Topic: r.optional("APNS_TOPIC")}
	if raw == "" {
		if p.KeyID != "" || p.TeamID != "" || p.Topic != "" {
			// Half set up: most likely the key's line is misspelt, which
			// "off" would hide.
			r.fail("APNS_KEY_ID, APNS_TEAM_ID or APNS_TOPIC is set but APNS_KEY_BASE64 is not")
		}
		return p
	}
	pemBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil || !strings.Contains(string(pemBytes), "PRIVATE KEY") {
		r.fail("APNS_KEY_BASE64 is not a base64-encoded .p8 key (base64 -w0 AuthKey_XXXX.p8)")
		return p
	}
	p.KeyPEM = string(pemBytes)
	if !appleID.MatchString(p.KeyID) {
		r.fail("APNS_KEY_ID must be the key's 10-character id")
	}
	if !appleID.MatchString(p.TeamID) {
		r.fail("APNS_TEAM_ID must be the 10-character Apple team id")
	}
	if p.Topic == "" {
		r.fail("APNS_TOPIC (the iPhone app's bundle id) is required with APNS_KEY_BASE64")
	}
	return p
}
