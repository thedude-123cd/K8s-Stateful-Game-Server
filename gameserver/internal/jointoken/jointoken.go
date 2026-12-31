// Package jointoken implements the HMAC-protected join token issued by the
// Nakama matchmaker. The token proves to the game server that Nakama (which
// owns the Agones allocation and holds all Kubernetes credentials) approved
// this player, so no K8s credential ever reaches the client.
//
// Token format: base64url(payload) "." base64url(truncated HMAC-SHA256)
// where payload = "<playerID>|<expireUnix>" and the signature uses a constant-time compare.
package jointoken

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrMalformed is returned when the token structure is invalid.
	ErrMalformed = errors.New("jointoken: malformed token")
	// ErrSignature is returned when the HMAC signature does not match.
	ErrSignature = errors.New("jointoken: signature mismatch")
	// ErrExpired is returned when the token has passed its expiry time.
	ErrExpired = errors.New("jointoken: token expired")
)

// sigLen is the number of HMAC bytes kept in the token (128-bit truncation).
const sigLen = 16

// Issuer signs and verifies join tokens with a shared secret.
type Issuer struct {
	secret []byte
}

// NewIssuer creates a token issuer. The secret must be non-empty and shared
// with the Nakama matchmaker (delivered via K8s Secret, never hardcoded).
func NewIssuer(secret []byte) (*Issuer, error) {
	if len(secret) < 16 {
		return nil, errors.New("jointoken: secret must be at least 16 bytes")
	}
	cp := make([]byte, len(secret))
	copy(cp, secret)
	return &Issuer{secret: cp}, nil
}

// Issue creates a signed token valid until now+ttl.
func (i *Issuer) Issue(playerID uint32, ttl time.Duration, now time.Time) string {
	payload := strconv.FormatUint(uint64(playerID), 10) + "|" +
		strconv.FormatInt(now.Add(ttl).Unix(), 10)
	mac := hmac.New(sha256.New, i.secret)
	mac.Write([]byte(payload))
	sig := mac.Sum(nil)[:sigLen]
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." +
		base64.RawURLEncoding.EncodeToString(sig)
}

// Verify validates structure, signature (constant-time) and expiry, returning
// the authenticated player ID.
func (i *Issuer) Verify(token string, now time.Time) (uint32, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return 0, ErrMalformed
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return 0, ErrMalformed
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(sigBytes) != sigLen {
		return 0, ErrMalformed
	}
	mac := hmac.New(sha256.New, i.secret)
	mac.Write(payloadBytes)
	expected := mac.Sum(nil)[:sigLen]
	if subtle.ConstantTimeCompare(expected, sigBytes) != 1 {
		return 0, ErrSignature
	}
	fields := strings.SplitN(string(payloadBytes), "|", 2)
	if len(fields) != 2 {
		return 0, ErrMalformed
	}
	pid, err := strconv.ParseUint(fields[0], 10, 32)
	if err != nil {
		return 0, ErrMalformed
	}
	expUnix, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return 0, ErrMalformed
	}
	if now.Unix() > expUnix {
		return 0, ErrExpired
	}
	return uint32(pid), nil
}

// FormatPlayerName derives a deterministic display name for a player ID.
func FormatPlayerName(playerID uint32) string {
	return fmt.Sprintf("player-%d", playerID)
}
