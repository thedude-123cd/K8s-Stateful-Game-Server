// Package jointoken implements the HMAC-protected join token issued by the
// Nakama matchmaker. The token proves to the game server that Nakama (which
// owns the Agones allocation and holds all Kubernetes credentials) approved
// this player, so no K8s credential ever reaches the client.
//
// Token format: base64url(kid|playerID|expireUnix|jti) "." base64url(HMAC-SHA256[:16]).
// Verification uses a key ring for rotation, hmac.Equal for constant-time
// signature checks, and an in-memory single-use JTI cache with TTL eviction.
package jointoken

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// ErrMalformed is returned when the token structure is invalid.
	ErrMalformed = errors.New("jointoken: malformed token")
	// ErrSignature is returned when the HMAC signature does not match.
	ErrSignature = errors.New("jointoken: signature mismatch")
	// ErrExpired is returned when the token has passed its expiry time.
	ErrExpired = errors.New("jointoken: token expired")
	// ErrUnknownKey is returned when the token references an unknown kid.
	ErrUnknownKey = errors.New("jointoken: unknown key id")
	// ErrRevokedKey is returned when the token references a revoked kid.
	ErrRevokedKey = errors.New("jointoken: revoked key id")
	// ErrReplay is returned when a JTI has already been consumed.
	ErrReplay = errors.New("jointoken: jti already consumed")
	// ErrWeakSecret is returned when a key is shorter than 128 bits.
	ErrWeakSecret = errors.New("jointoken: secret must be at least 16 bytes")
	// ErrActiveKey is returned when attempting to revoke the active signing key.
	ErrActiveKey = errors.New("jointoken: cannot revoke active key")
)

const (
	// DefaultKeyID preserves compatibility with NewIssuer callers while still
	// producing a kid-bearing token that can participate in key rotation.
	DefaultKeyID = "k1"
	// sigLen is the number of HMAC bytes kept in the token (128-bit truncation).
	sigLen = 16
	// nonceBytes gives every issued token a 128-bit random JTI.
	nonceBytes = 16
)

// Issuer signs and verifies join tokens with a rotating set of shared secrets.
// A single mutex protects key rotation/revocation and the atomic
// check-and-set of consumed JTIs. No per-nonce goroutine is ever created.
type Issuer struct {
	mu        sync.Mutex
	activeKID string
	keys      map[string][]byte
	revoked   map[string]struct{}
	seenJTIs  map[string]int64 // jti -> expiry Unix seconds
}

// NewIssuer creates a single-key issuer compatible with the original API.
// New code that needs rotation should use NewKeyRing.
func NewIssuer(secret []byte) (*Issuer, error) {
	return NewKeyRing(DefaultKeyID, map[string][]byte{DefaultKeyID: secret})
}

// NewKeyRing validates and copies HMAC secrets keyed by kid. activeKID selects
// the key used for new tokens; other non-revoked keys remain valid for
// verification during zero-downtime rotation.
func NewKeyRing(activeKID string, keys map[string][]byte) (*Issuer, error) {
	if !validIdentifier(activeKID) {
		return nil, ErrMalformed
	}
	if _, ok := keys[activeKID]; !ok {
		return nil, ErrUnknownKey
	}
	if len(keys) == 0 {
		return nil, ErrUnknownKey
	}
	copied := make(map[string][]byte, len(keys))
	for kid, secret := range keys {
		if !validIdentifier(kid) || len(secret) < 16 {
			if !validIdentifier(kid) {
				return nil, ErrMalformed
			}
			return nil, ErrWeakSecret
		}
		buf := make([]byte, len(secret))
		copy(buf, secret)
		copied[kid] = buf
	}
	return &Issuer{
		activeKID: activeKID,
		keys:      copied,
		revoked:   make(map[string]struct{}),
		seenJTIs:  make(map[string]int64),
	}, nil
}

// Rotate adds newKID and makes it the active signing key. Existing non-revoked
// keys remain available for verifying previously issued tokens.
func (i *Issuer) Rotate(newKID string, secret []byte) error {
	if !validIdentifier(newKID) {
		return ErrMalformed
	}
	if len(secret) < 16 {
		return ErrWeakSecret
	}
	buf := make([]byte, len(secret))
	copy(buf, secret)
	i.mu.Lock()
	defer i.mu.Unlock()
	if _, denied := i.revoked[newKID]; denied {
		return ErrRevokedKey
	}
	i.keys[newKID] = buf
	i.activeKID = newKID
	return nil
}

// Revoke permanently rejects tokens carrying kid. The active signing key cannot
// be revoked; rotate first, then revoke the old key.
func (i *Issuer) Revoke(kid string) error {
	if !validIdentifier(kid) {
		return ErrMalformed
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if kid == i.activeKID {
		return ErrActiveKey
	}
	if _, alreadyRevoked := i.revoked[kid]; alreadyRevoked {
		return nil
	}
	if _, exists := i.keys[kid]; !exists {
		return ErrUnknownKey
	}
	delete(i.keys, kid)
	i.revoked[kid] = struct{}{}
	return nil
}

// Issue creates a signed token with a random single-use JTI. It preserves the
// original signature; IssueToken is preferred when the caller needs the error.
func (i *Issuer) Issue(playerID uint32, ttl time.Duration, now time.Time) string {
	tok, err := i.IssueToken(playerID, ttl, now)
	if err != nil {
		// Failing closed is the only safe option: never emit a predictable nonce.
		return ""
	}
	return tok
}

// IssueToken creates a signed token with a fresh random JTI.
func (i *Issuer) IssueToken(playerID uint32, ttl time.Duration, now time.Time) (string, error) {
	nonce := make([]byte, nonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("jointoken: nonce generation failed: %w", err)
	}
	return i.issueWithNonce("", playerID, ttl, now, hex.EncodeToString(nonce))
}

// IssueWithKey signs with an explicit non-revoked verification key. It is
// useful during rotation tests and migrations; normal issuance uses the active key.
func (i *Issuer) IssueWithKey(kid string, playerID uint32, ttl time.Duration, now time.Time) (string, error) {
	if !validIdentifier(kid) {
		return "", ErrMalformed
	}
	nonce := make([]byte, nonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("jointoken: nonce generation failed: %w", err)
	}
	return i.issueWithNonce(kid, playerID, ttl, now, hex.EncodeToString(nonce))
}

// IssueWithNonce is deterministic for tests and protocol fixtures. Production
// callers must use Issue/IssueToken so JTIs are unpredictable.
func (i *Issuer) IssueWithNonce(playerID uint32, ttl time.Duration, now time.Time, jti string) (string, error) {
	if !validIdentifier(jti) {
		return "", ErrMalformed
	}
	return i.issueWithNonce("", playerID, ttl, now, jti)
}

func (i *Issuer) issueWithNonce(explicitKID string, playerID uint32, ttl time.Duration, now time.Time, jti string) (string, error) {
	if !validIdentifier(jti) {
		return "", ErrMalformed
	}
	i.mu.Lock()
	defer i.mu.Unlock()

	kid := explicitKID
	if kid == "" {
		kid = i.activeKID
	}
	if _, denied := i.revoked[kid]; denied {
		return "", ErrRevokedKey
	}
	secret, ok := i.keys[kid]
	if !ok {
		return "", ErrUnknownKey
	}
	exp := now.Add(ttl).Unix()
	payload := strconv.FormatUint(uint64(playerID), 10) + "|" +
		strconv.FormatInt(exp, 10) + "|" + jti
	payload = kid + "|" + payload
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(payload))
	sig := mac.Sum(nil)[:sigLen]
	token := base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." +
		base64.RawURLEncoding.EncodeToString(sig)
	return token, nil
}

// Verify validates structure, key state, signature (constant-time), expiry and
// atomically consumes the JTI. It returns only the authenticated player ID.
func (i *Issuer) Verify(token string, now time.Time) (uint32, error) {
	if len(token) == 0 || len(token) > 2048 {
		return 0, ErrMalformed
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return 0, ErrMalformed
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || len(payloadBytes) == 0 || len(payloadBytes) > 1024 {
		return 0, ErrMalformed
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(sigBytes) != sigLen {
		return 0, ErrMalformed
	}
	fields := strings.Split(string(payloadBytes), "|")
	if len(fields) != 4 {
		return 0, ErrMalformed
	}
	kid, player, expiryText, jti := fields[0], fields[1], fields[2], fields[3]
	if !validIdentifier(kid) || !validIdentifier(jti) {
		return 0, ErrMalformed
	}
	pid, err := strconv.ParseUint(player, 10, 32)
	if err != nil {
		return 0, ErrMalformed
	}
	expUnix, err := strconv.ParseInt(expiryText, 10, 64)
	if err != nil {
		return 0, ErrMalformed
	}

	i.mu.Lock()
	if _, denied := i.revoked[kid]; denied {
		i.mu.Unlock()
		return 0, ErrRevokedKey
	}
	secret, ok := i.keys[kid]
	if !ok {
		i.mu.Unlock()
		return 0, ErrUnknownKey
	}
	secretCopy := append([]byte(nil), secret...)
	i.mu.Unlock()

	mac := hmac.New(sha256.New, secretCopy)
	_, _ = mac.Write(payloadBytes)
	expected := mac.Sum(nil)[:sigLen]
	if !hmac.Equal(expected, sigBytes) {
		return 0, ErrSignature
	}
	nowUnix := now.Unix()
	if nowUnix > expUnix {
		return 0, ErrExpired
	}

	// Atomic check-and-set: two goroutines replaying one valid token can never
	// both pass. Expired entries are evicted opportunistically with no timer
	// goroutine, keeping the cache bounded by currently valid tokens.
	i.mu.Lock()
	defer i.mu.Unlock()
	if _, denied := i.revoked[kid]; denied {
		return 0, ErrRevokedKey
	}
	if _, ok := i.keys[kid]; !ok {
		return 0, ErrUnknownKey
	}
	for consumed, expiry := range i.seenJTIs {
		if nowUnix > expiry {
			delete(i.seenJTIs, consumed)
		}
	}
	if _, used := i.seenJTIs[jti]; used {
		return 0, ErrReplay
	}
	i.seenJTIs[jti] = expUnix
	return uint32(pid), nil
}

func validIdentifier(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	return !strings.ContainsAny(value, "|.\r\n\t ")
}

// FormatPlayerName derives a deterministic display name for a player ID.
func FormatPlayerName(playerID uint32) string {
	return fmt.Sprintf("player-%d", playerID)
}
