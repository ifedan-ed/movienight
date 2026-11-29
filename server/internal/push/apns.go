// Package push sends notifications to the native iPhone app straight to
// Apple's push service (APNs), signed with the team's APNs key: no push
// service in between, no Expo, nothing that learns what anyone requested.
//
// What is sent:
//   - ready: a request arrived (the title reached a library after it was
//     asked for); to the phones on the profile that asked;
//   - asked: a kid asked for a title (a kid's profile whose requests wait
//     for a grown-up); to the account's phones on a grown-up's profile,
//     with Request it and Say no on the notification itself;
//   - episodes: a new episode of a show the profile watches (the digest's
//     rule: the next episode, out since the profile last watched the show);
//   - tv: a TV asks to sign in to the account (it names the account it was
//     signed in to before); to the grown-ups' phones, with Sign it in.
//
// The worker sends the first three every minute (Notifier.Run); the API
// sends the fourth at once (Notifier.TVWantsIn). Each kind can be switched
// off per profile (push_prefs). Each news goes once (notified_at columns,
// push_told_episodes, migration 0035). A notification carries the title's
// name and a movienight:// link the app opens; nothing else.
package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Apple's gateways.
const (
	ProductionURL = "https://api.push.apple.com"
	SandboxURL    = "https://api.sandbox.push.apple.com"
)

// jwtLife is how long one signed provider token is used: Apple refuses one
// older than an hour and asks that it not be made again more often than
// every 20 minutes.
const jwtLife = 40 * time.Minute

// ErrGone means Apple says the token will never work again (the app was
// deleted, or the token is for another app): it is forgotten.
var ErrGone = errors.New("push: the device token is no longer valid")

// Message is one notification.
type Message struct {
	Title string
	Body  string
	// Link is the movienight:// address the app opens when it is tapped.
	Link string
	// Thread groups notifications on the lock screen ("requests").
	Thread string
	// Category names the buttons the app shows on it (MN_APPROVAL,
	// MN_TV); empty for none.
	Category string
	// Data is more for the app's buttons (the approval's id, the TV's code).
	Data map[string]any
}

// Sender sends one notification to one phone.
type Sender interface {
	Send(ctx context.Context, token string, sandbox bool, m Message) error
}

// APNs is Apple's push service, reached over HTTP/2 with token-based
// authentication (an ES256 JWT signed with the .p8 key).
type APNs struct {
	key        *ecdsa.PrivateKey
	keyID      string
	teamID     string
	topic      string
	client     *http.Client
	production string
	sandbox    string

	mu    sync.Mutex
	jwt   string
	jwtAt time.Time
	now   func() time.Time
}

// NewAPNs reads the .p8 key (PEM, as Apple hands it out) and makes the
// sender. topic is the app's bundle id.
func NewAPNs(keyPEM, keyID, teamID, topic string) (*APNs, error) {
	block, _ := pem.Decode([]byte(keyPEM))
	if block == nil {
		return nil, errors.New("APNS_KEY is not a PEM key (the .p8 file's contents)")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("APNS_KEY: %w", err)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("APNS_KEY is not an elliptic-curve key (an APNs .p8 key is)")
	}
	return &APNs{key: key, keyID: keyID, teamID: teamID, topic: topic,
		// The default transport speaks HTTP/2 to Apple (TLS ALPN), which
		// APNs requires; one client keeps its connection between sends.
		client:     &http.Client{Timeout: 20 * time.Second},
		production: ProductionURL, sandbox: SandboxURL, now: time.Now}, nil
}

// UseGateways points the sender elsewhere (tests).
func (a *APNs) UseGateways(production, sandbox string, client *http.Client) {
	a.production, a.sandbox = production, sandbox
	if client != nil {
		a.client = client
	}
}

// providerToken is the signed JWT, made again once it is jwtLife old.
func (a *APNs) providerToken(fresh bool) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !fresh && a.jwt != "" && a.now().Sub(a.jwtAt) < jwtLife {
		return a.jwt, nil
	}
	enc := base64.RawURLEncoding
	head, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": a.keyID})
	claims, _ := json.Marshal(map[string]any{"iss": a.teamID, "iat": a.now().Unix()})
	unsigned := enc.EncodeToString(head) + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(unsigned))
	r, s, err := ecdsa.Sign(rand.Reader, a.key, sum[:])
	if err != nil {
		return "", err
	}
	// JWS wants r and s as two 32-byte big-endian numbers, not ASN.1.
	sig := append(pad32(r), pad32(s)...)
	a.jwt = unsigned + "." + enc.EncodeToString(sig)
	a.jwtAt = a.now()
	return a.jwt, nil
}

func pad32(n *big.Int) []byte {
	b := n.Bytes()
	out := make([]byte, 32)
	copy(out[32-len(b):], b)
	return out
}

// Send delivers one notification. ErrGone when Apple says the token is
// dead; another error for anything worth trying again later.
func (a *APNs) Send(ctx context.Context, token string, sandbox bool, m Message) error {
	body, err := json.Marshal(payload(m))
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 2; attempt++ {
		jwt, err := a.providerToken(attempt > 0)
		if err != nil {
			return err
		}
		base := a.production
		if sandbox {
			base = a.sandbox
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/3/device/"+token, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("authorization", "bearer "+jwt)
		req.Header.Set("apns-topic", a.topic)
		req.Header.Set("apns-push-type", "alert")
		req.Header.Set("apns-priority", "10")
		// Kept by Apple for a day while the phone is off; older news isn't.
		req.Header.Set("apns-expiration", strconv.FormatInt(a.now().Add(24*time.Hour).Unix(), 10))
		res, err := a.client.Do(req)
		if err != nil {
			return fmt.Errorf("push: %w", err)
		}
		reason := readReason(res)
		switch {
		case res.StatusCode == http.StatusOK:
			return nil
		case res.StatusCode == http.StatusGone, reason == "BadDeviceToken", reason == "DeviceTokenNotForTopic", reason == "Unregistered":
			return ErrGone
		case res.StatusCode == http.StatusForbidden && reason == "ExpiredProviderToken" && attempt == 0:
			continue // a fresh provider token, once
		default:
			return fmt.Errorf("push: Apple answered %d %s", res.StatusCode, reason)
		}
	}
	return errors.New("push: Apple refused the provider token")
}

func readReason(res *http.Response) string {
	defer res.Body.Close()
	var out struct {
		Reason string `json:"reason"`
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	_ = json.Unmarshal(b, &out)
	return out.Reason
}

// payload is the notification as APNs reads it, with the app's link.
func payload(m Message) map[string]any {
	aps := map[string]any{
		"alert": map[string]string{"title": m.Title, "body": m.Body},
		"sound": "default",
	}
	if m.Thread != "" {
		aps["thread-id"] = m.Thread
	}
	if m.Category != "" {
		aps["category"] = m.Category
	}
	out := map[string]any{"aps": aps}
	for k, v := range m.Data {
		out[k] = v
	}
	if m.Link != "" {
		out["link"] = m.Link
	}
	return out
}
