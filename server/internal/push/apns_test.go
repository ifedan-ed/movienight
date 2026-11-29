package push

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newKey makes a P-256 key as Apple's .p8 files hold one (PKCS#8 PEM).
func newKey(t *testing.T) (string, *ecdsa.PrivateKey) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), k
}

// A stand-in for Apple's gateway: it checks the request as Apple would and
// answers with status and reason.
func gateway(t *testing.T, key *ecdsa.PrivateKey, status int, reason string, got *map[string]any) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/3/device/") {
			t.Errorf("asked %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("apns-topic") != "com.example.movienight" || r.Header.Get("apns-push-type") != "alert" {
			t.Errorf("headers %v", r.Header)
		}
		// The provider token: an ES256 JWT signed with the key.
		jwt := strings.TrimPrefix(r.Header.Get("authorization"), "bearer ")
		parts := strings.Split(jwt, ".")
		if len(parts) != 3 {
			t.Fatalf("not a JWT: %q", jwt)
		}
		sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if len(sig) != 64 || !ecdsa.Verify(&key.PublicKey, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
			t.Error("the provider token's signature doesn't verify")
		}
		head, _ := base64.RawURLEncoding.DecodeString(parts[0])
		if !strings.Contains(string(head), `"kid":"ABCDE12345"`) {
			t.Errorf("header %s", head)
		}
		b, _ := io.ReadAll(r.Body)
		if got != nil {
			_ = json.Unmarshal(b, got)
		}
		w.WriteHeader(status)
		if reason != "" {
			_, _ = w.Write([]byte(`{"reason":"` + reason + `"}`))
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func TestSendSignsAndCarriesTheLinkAndButtons(t *testing.T) {
	pemKey, key := newKey(t)
	a, err := NewAPNs(pemKey, "ABCDE12345", "TEAM123456", "com.example.movienight")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	g := gateway(t, key, http.StatusOK, "", &got)
	a.UseGateways(g.URL, g.URL, g.Client())
	m := Message{Title: "Mia asked for", Body: "Turning Red", Link: "movienight://approvals", Category: "MN_APPROVAL", Data: map[string]any{"approval_id": 7}}
	if err := a.Send(context.Background(), "abc123", false, m); err != nil {
		t.Fatal(err)
	}
	aps := got["aps"].(map[string]any)
	if aps["category"] != "MN_APPROVAL" || got["link"] != "movienight://approvals" || got["approval_id"].(float64) != 7 {
		t.Errorf("payload %v", got)
	}
	if alert := aps["alert"].(map[string]any); alert["title"] != "Mia asked for" || alert["body"] != "Turning Red" {
		t.Errorf("alert %v", alert)
	}
}

func TestDeadTokensAreGoneOthersAreTriedAgain(t *testing.T) {
	pemKey, key := newKey(t)
	a, _ := NewAPNs(pemKey, "ABCDE12345", "TEAM123456", "com.example.movienight")
	for _, c := range []struct {
		status int
		reason string
		gone   bool
	}{{http.StatusGone, "Unregistered", true}, {http.StatusBadRequest, "BadDeviceToken", true}, {http.StatusInternalServerError, "InternalServerError", false}} {
		g := gateway(t, key, c.status, c.reason, nil)
		a.UseGateways(g.URL, g.URL, g.Client())
		err := a.Send(context.Background(), "abc", true, Message{Title: "x"})
		if errors.Is(err, ErrGone) != c.gone || err == nil {
			t.Errorf("%d %s: %v", c.status, c.reason, err)
		}
	}
}

func TestAKeyThatIsNotAnAPNsKeyIsRefused(t *testing.T) {
	if _, err := NewAPNs("not a key", "ABCDE12345", "TEAM123456", "x"); err == nil {
		t.Error("took a non-PEM key")
	}
}
