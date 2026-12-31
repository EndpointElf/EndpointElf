// Package license verifies offline Ed25519-signed EndpointElf license tokens.
//
// Verification is local only: stdlib crypto/ed25519, no network, no phone-home,
// and no third-party dependencies. Release builds inject one or more verifying
// public keys via
//
//	-ldflags "-X github.com/EndpointElf/EndpointElf/internal/license.DefaultPublicKeyBase64=..."
//
// Multiple keys are a comma-separated list with no spaces between entries
// (go -ldflags -X values cannot contain spaces). A token is accepted if any
// configured key verifies it. When the token payload includes "kid", only the
// matching key is used. Never commit a private key.
package license

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// DefaultFreeMaxOperations is the number of OpenAPI operations a process may
// emit when no valid license is present.
const DefaultFreeMaxOperations = 5

const (
	tokenVersion = "eelf1"
	tokenPrefix  = tokenVersion + "."
)

// DefaultPublicKeyBase64 is the verifying Ed25519 public key(s), encoded as
// standard base64 or raw-base64url of each 32-byte public key. Multiple keys
// are a comma-separated list with no spaces between entries (go -ldflags -X
// values cannot contain spaces). Release builds inject the production key(s)
// via -ldflags. Leave empty in source; never commit a private key.
var DefaultPublicKeyBase64 = ""

// Payload is the JSON body of an eelf1 license token.
type Payload struct {
	Subject       string `json:"sub,omitempty"`
	Plan          string `json:"plan,omitempty"`
	MaxOperations int    `json:"max_operations"`
	IssuedAt      int64  `json:"iat,omitempty"`
	ExpiresAt     int64  `json:"exp,omitempty"`
	KeyID         string `json:"kid,omitempty"`
}

// Status is the resolved license state for the current process.
type Status struct {
	Licensed      bool
	Plan          string
	Subject       string
	ExpiresAt     time.Time
	maxOperations int
}

// MaxOperations returns the operation cap. Unlicensed (including the
// zero-value Status) yields DefaultFreeMaxOperations. A licensed token with
// max_operations 0 is unlimited.
func (s Status) MaxOperations() int {
	if !s.Licensed {
		return DefaultFreeMaxOperations
	}
	return s.maxOperations
}

// KeyID returns the first 16 hex characters of SHA-256 over the raw 32-byte
// Ed25519 public key. Tokens may carry this value as payload "kid" to select
// a verifying key. An empty string is returned if pub is not 32 bytes.
func KeyID(pub ed25519.PublicKey) string {
	if len(pub) != ed25519.PublicKeySize {
		return ""
	}
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8])
}

// Resolve verifies key using DefaultPublicKeyBase64, which may be a single
// key or a comma-separated list. An empty or whitespace-only key returns an
// unlicensed Status and a nil error.
func Resolve(key string, now time.Time) (Status, error) {
	if strings.TrimSpace(key) == "" {
		return Status{}, nil
	}
	pubs, err := parsePublicKeys(DefaultPublicKeyBase64)
	if err != nil {
		return Status{}, err
	}
	return parseAndVerify(key, pubs, now)
}

// ResolveWithPublicKey verifies key using pub. An empty or whitespace-only key
// returns an unlicensed Status and a nil error. A non-empty key with no
// verifying public key is an error; the token is never silently accepted.
// If the token payload includes "kid", pub must have that key id.
func ResolveWithPublicKey(key string, pub ed25519.PublicKey, now time.Time) (Status, error) {
	if strings.TrimSpace(key) == "" {
		return Status{}, nil
	}
	if len(pub) != ed25519.PublicKeySize {
		return Status{}, fmt.Errorf("license key provided but no verifying public key is configured")
	}
	return parseAndVerify(key, []ed25519.PublicKey{pub}, now)
}

// Sign encodes payload as an eelf1 token signed by priv. Intended for tests
// and offline tooling; never persist priv in this repository.
func Sign(payload Payload, priv ed25519.PrivateKey) (string, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return "", fmt.Errorf("invalid Ed25519 private key")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encoding license payload: %w", err)
	}
	payloadB64 := base64.RawURLEncoding.EncodeToString(body)
	msg := tokenPrefix + payloadB64
	sig := ed25519.Sign(priv, []byte(msg))
	return msg + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func parseAndVerify(key string, pubs []ed25519.PublicKey, now time.Time) (Status, error) {
	if len(pubs) == 0 {
		return Status{}, fmt.Errorf("license key provided but no verifying public key is configured")
	}
	key = strings.TrimSpace(key)
	parts := strings.Split(key, ".")
	if len(parts) != 3 {
		return Status{}, fmt.Errorf("malformed license token: expected %s.<payload>.<signature>", tokenVersion)
	}
	if parts[0] != tokenVersion {
		return Status{}, fmt.Errorf("unsupported license token version %q", parts[0])
	}
	payloadB64, sigB64 := parts[1], parts[2]

	payloadJSON, err := base64.RawURLEncoding.DecodeString(payloadB64)
	if err != nil {
		return Status{}, fmt.Errorf("invalid license payload encoding: %w", err)
	}
	sig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil {
		return Status{}, fmt.Errorf("invalid license signature encoding: %w", err)
	}
	if len(sig) != ed25519.SignatureSize {
		return Status{}, fmt.Errorf("invalid license signature")
	}

	msg := []byte(tokenPrefix + payloadB64)
	if err := verifySignature(pubs, payloadJSON, msg, sig); err != nil {
		return Status{}, err
	}

	var payload Payload
	if err := json.Unmarshal(payloadJSON, &payload); err != nil {
		return Status{}, fmt.Errorf("invalid license payload JSON: %w", err)
	}
	if payload.MaxOperations < 0 {
		return Status{}, fmt.Errorf("invalid license max_operations %d", payload.MaxOperations)
	}
	if payload.ExpiresAt > 0 && now.Unix() >= payload.ExpiresAt {
		return Status{}, fmt.Errorf("license expired")
	}

	st := Status{
		Licensed:      true,
		Plan:          payload.Plan,
		Subject:       payload.Subject,
		maxOperations: payload.MaxOperations,
	}
	if payload.ExpiresAt > 0 {
		st.ExpiresAt = time.Unix(payload.ExpiresAt, 0).UTC()
	}
	return st, nil
}

func verifySignature(pubs []ed25519.PublicKey, payloadJSON, msg, sig []byte) error {
	var meta struct {
		Kid string `json:"kid"`
	}
	_ = json.Unmarshal(payloadJSON, &meta)
	if meta.Kid != "" {
		pub, ok := publicKeyByID(pubs, meta.Kid)
		if !ok {
			return fmt.Errorf("unknown license key id %q", meta.Kid)
		}
		if !ed25519.Verify(pub, msg, sig) {
			return fmt.Errorf("invalid license signature")
		}
		return nil
	}
	for _, pub := range pubs {
		if ed25519.Verify(pub, msg, sig) {
			return nil
		}
	}
	return fmt.Errorf("invalid license signature")
}

func publicKeyByID(pubs []ed25519.PublicKey, kid string) (ed25519.PublicKey, bool) {
	for _, pub := range pubs {
		if KeyID(pub) == kid {
			return pub, true
		}
	}
	return nil, false
}

// CheckReleasePublicKeys validates s as a release-time DefaultPublicKeyBase64
// value: a non-empty comma-separated list of 32-byte Ed25519 public keys with
// no whitespace. Each entry is decoded with the same encodings as
// parsePublicKey. The returned error does not include s.
func CheckReleasePublicKeys(s string) error {
	if strings.ContainsFunc(s, unicode.IsSpace) {
		return fmt.Errorf("invalid license public key list: whitespace is not allowed")
	}
	_, err := parsePublicKeys(s)
	return err
}

func parsePublicKeys(s string) ([]ed25519.PublicKey, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("license key provided but no verifying public key is configured")
	}
	parts := strings.Split(s, ",")
	keys := make([]ed25519.PublicKey, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("invalid license public key: expected 32-byte Ed25519 key")
		}
		pub, err := parsePublicKey(part)
		if err != nil {
			return nil, err
		}
		keys = append(keys, pub)
	}
	return keys, nil
}

func parsePublicKey(s string) (ed25519.PublicKey, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("license key provided but no verifying public key is configured")
	}
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		raw, err := enc.DecodeString(s)
		if err != nil {
			continue
		}
		if len(raw) == ed25519.PublicKeySize {
			return ed25519.PublicKey(raw), nil
		}
	}
	return nil, fmt.Errorf("invalid license public key: expected 32-byte Ed25519 key")
}
