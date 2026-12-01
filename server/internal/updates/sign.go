package updates

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Signer signs manifests and directives with the app's private key.
//
// It is only ever built by the publish command, from the key file the
// operator hands it; the api never builds one (package comment).
type Signer struct {
	key   *rsa.PrivateKey
	keyID string
	// NotAfter is when the app's certificate stops being valid: a phone
	// refuses every update signed for it after that day, so publish says how
	// long is left.
	NotAfter time.Time
}

// NewSigner reads the PEM private key and the app's code signing
// certificate (the file app.json's updates.codeSigningCertificate names)
// and checks them the way the phone will: the certificate must be one
// expo-updates accepts (CheckCertificate), and the key must be its key.
// A mismatch is refused here, because an update signed with another key
// would be downloaded by every phone and thrown away by every phone, with
// nothing on the server to show it.
//
// keyID is app.json's updates.codeSigningMetadata.keyid. The phone refuses
// a signature whose keyid differs from its own, so it is required.
func NewSigner(keyPEM, certPEM []byte, keyID string, now time.Time) (*Signer, error) {
	if keyID == "" {
		return nil, errors.New("the key id is empty: it is app.json's updates.codeSigningMetadata.keyid")
	}
	if _, err := sfvString(keyID); err != nil {
		return nil, fmt.Errorf("key id: %w", err)
	}
	key, err := parsePrivateKey(keyPEM)
	if err != nil {
		return nil, err
	}
	cert, err := CheckCertificate(certPEM, now)
	if err != nil {
		return nil, err
	}
	pub, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok || !pub.Equal(key.Public()) {
		return nil, errors.New("the private key does not belong to the app's certificate: phones would refuse every update signed with it")
	}
	return &Signer{key: key, keyID: keyID, NotAfter: cert.NotAfter}, nil
}

// Sign returns the expo-signature header value for body: the RSA PKCS #1
// v1.5 signature of its SHA-256, in standard base64 (what the clients
// decode: Base64.DEFAULT on Android, Data(base64Encoded:) on iOS), with the
// key id and algorithm.
func (s *Signer) Sign(body []byte) (string, error) {
	sum := sha256.Sum256(body)
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return SignatureHeader(base64.StdEncoding.EncodeToString(sig), s.keyID)
}

// SignatureHeader is the expo-signature Expo SFV dictionary.
func SignatureHeader(sig, keyID string) (string, error) {
	sigItem, err := sfvString(sig)
	if err != nil {
		return "", err
	}
	keyItem, err := sfvString(keyID)
	if err != nil {
		return "", err
	}
	return `sig=` + sigItem + `, keyid=` + keyItem + `, alg="` + Algorithm + `"`, nil
}

// CheckCertificate parses a PEM certificate and applies the client's own
// rules (expo-updates, CertificateChain.kt): valid today, self-signed (it
// is the root the app embeds), Key Usage with Digital Signature, Extended
// Key Usage with Code Signing, and an RSA key.
func CheckCertificate(certPEM []byte, now time.Time) (*x509.Certificate, error) {
	block, _ := pem.Decode(certPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("the certificate is not a PEM CERTIFICATE")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("the certificate: %w", err)
	}
	if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
		return nil, fmt.Errorf("the certificate is valid from %s to %s only", cert.NotBefore.Format(time.DateOnly), cert.NotAfter.Format(time.DateOnly))
	}
	if !bytes.Equal(cert.RawIssuer, cert.RawSubject) {
		return nil, errors.New("the certificate is not self-signed; the app embeds it as its root")
	}
	if err := cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature); err != nil {
		return nil, fmt.Errorf("the certificate's own signature: %w", err)
	}
	if cert.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return nil, errors.New("the certificate lacks Key Usage: Digital Signature, which expo-updates requires")
	}
	codeSigning := false
	for _, u := range cert.ExtKeyUsage {
		codeSigning = codeSigning || u == x509.ExtKeyUsageCodeSigning
	}
	if !codeSigning {
		return nil, errors.New("the certificate lacks Extended Key Usage: Code Signing, which expo-updates requires")
	}
	if _, ok := cert.PublicKey.(*rsa.PublicKey); !ok {
		return nil, errors.New("the certificate's key is not RSA; expo-updates verifies RSA-SHA256 only")
	}
	return cert, nil
}

// Verify checks an expo-signature header against body with the
// certificate, as a phone does. The server never needs it to answer; the
// publish command uses it to check its own work before storing anything,
// and the tests to check what the server sends.
func Verify(certPEM []byte, header string, body []byte, keyID string, now time.Time) error {
	cert, err := CheckCertificate(certPEM, now)
	if err != nil {
		return err
	}
	fields, err := parseSignatureHeader(header)
	if err != nil {
		return err
	}
	if fields["keyid"] != keyID {
		return fmt.Errorf("the signature's keyid is %q, the app expects %q", fields["keyid"], keyID)
	}
	if alg, ok := fields["alg"]; ok && alg != Algorithm {
		return fmt.Errorf("the signature's alg is %q", alg)
	}
	sig, err := base64.StdEncoding.DecodeString(fields["sig"])
	if err != nil {
		return fmt.Errorf("the signature is not base64: %w", err)
	}
	sum := sha256.Sum256(body)
	return rsa.VerifyPKCS1v15(cert.PublicKey.(*rsa.PublicKey), crypto.SHA256, sum[:], sig)
}

// parseSignatureHeader reads the dictionary SignatureHeader writes: string
// items only. It is not a general SFV parser; it exists for Verify.
func parseSignatureHeader(h string) (map[string]string, error) {
	out := map[string]string{}
	for _, member := range strings.Split(h, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(member), "=")
		if !ok || len(v) < 2 || v[0] != '"' || v[len(v)-1] != '"' {
			return nil, fmt.Errorf("expo-signature: %q is not key=\"string\"", member)
		}
		out[k] = strings.ReplaceAll(strings.ReplaceAll(v[1:len(v)-1], `\"`, `"`), `\\`, `\`)
	}
	if out["sig"] == "" {
		return nil, errors.New("expo-signature has no sig")
	}
	return out, nil
}

// parsePrivateKey reads an RSA key in PKCS #8 ("PRIVATE KEY", what
// `npx expo-updates codesigning:generate` writes) or PKCS #1
// ("RSA PRIVATE KEY", what openssl genrsa wrote for years).
func parsePrivateKey(keyPEM []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(keyPEM)
	if block == nil {
		return nil, errors.New("the private key is not PEM")
	}
	switch block.Type {
	case "PRIVATE KEY":
		k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("the private key: %w", err)
		}
		rk, ok := k.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("the private key is not RSA")
		}
		return rk, nil
	case "RSA PRIVATE KEY":
		k, err := x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("the private key: %w", err)
		}
		return k, nil
	}
	return nil, fmt.Errorf("the private key is a PEM %q, not a PRIVATE KEY", block.Type)
}
