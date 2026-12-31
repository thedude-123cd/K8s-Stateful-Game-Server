// Package token issues and verifies HMAC-SHA256 JoinTokens with key rotation (kid)
// and single-use anti-replay nonces (jti) so clients never hold Kubernetes credentials.
//
// Format: base64url(kid|playerID|roomID|expUnix|jti) "." base64url(hmac_sha256)
package token

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrWeakSecret = errors.New("token: secret must be at least 16 bytes")
	ErrUnknownKey = errors.New("token: unknown key id")
	ErrMalformed  = errors.New("token: malformed token")
	ErrSignature  = errors.New("token: invalid hmac signature")
	ErrExpired    = errors.New("token: token expired")
	ErrReplayed   = errors.New("token: jti nonce already consumed")
)

// Claims represents the verified JoinToken fields returned after authentication.
type Claims struct {
	KeyID    string
	PlayerID string
	RoomID   string
	ExpUnix  int64
	JTI      string
}

// KeyRing stores active HMAC secrets keyed by kid for zero-downtime rotation.
type KeyRing struct {
	activeKID string
	keys      map[string][]byte

	mu       sync.Mutex
	seenJTIs map[string]int64 // jti -> expiry unix seconds
}

// NewKeyRing validates and copies the provided HMAC secrets (never hardcoded).
func NewKeyRing(activeKID string, keys map[string][]byte) (*KeyRing, error) {
	if _, ok := keys[activeKID]; !ok {
		return nil, ErrUnknownKey
	}
	cp := make(map[string][]byte, len(keys))
	for k, v := range keys {
		if len(v) < 16 {
			return nil, ErrWeakSecret
		}
		buf := make([]byte, len(v))
		copy(buf, v)
		cp[k] = buf
	}
	return &KeyRing{
		activeKID: activeKID,
		keys:      cp,
		seenJTIs:  make(map[string]int64),
	}, nil
}

// Rotate switches the signing key while keeping prior keys valid for verification.
func (kr *KeyRing) Rotate(newKID string, secret []byte) error {
	if len(secret) < 16 {
		return ErrWeakSecret
	}
	buf := make([]byte, len(secret))
	copy(buf, secret)
	kr.mu.Lock()
	kr.keys[newKID] = buf
	kr.activeKID = newKID
	kr.mu.Unlock()
	return nil
}

// Issue signs a single-use JoinToken valid until now+ttl.
func (kr *KeyRing) Issue(playerID, roomID string, ttl time.Duration, now time.Time) (string, Claims, error) {
	nonce := make([]byte, 8)
	if _, err := rand.Read(nonce); err != nil {
		return "", Claims{}, err
	}
	jti := hex.EncodeToString(nonce)
	exp := now.Add(ttl).Unix()

	kr.mu.Lock()
	kid := kr.activeKID
	secret := kr.keys[kid]
	kr.mu.Unlock()

	payload := strings.Join([]string{kid, playerID, roomID, strconv.FormatInt(exp, 10), jti}, "|")
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(payload))
	sig := mac.Sum(nil)

	tok := base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." +
		base64.RawURLEncoding.EncodeToString(sig)
	return tok, Claims{KeyID: kid, PlayerID: playerID, RoomID: roomID, ExpUnix: exp, JTI: jti}, nil
}

// VerifyAndConsume checks structure, key ID, constant-time HMAC, expiry, and single-use jti.
func (kr *KeyRing) VerifyAndConsume(tok string, now time.Time) (Claims, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 2 {
		return Claims{}, ErrMalformed
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, ErrMalformed
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(sigBytes) != sha256.Size {
		return Claims{}, ErrMalformed
	}
	fields := strings.Split(string(payloadBytes), "|")
	if len(fields) != 5 {
		return Claims{}, ErrMalformed
	}
	exp, err := strconv.ParseInt(fields[3], 10, 64)
	if err != nil {
		return Claims{}, ErrMalformed
	}

	kr.mu.Lock()
	defer kr.mu.Unlock()

	secret, ok := kr.keys[fields[0]]
	if !ok {
		return Claims{}, ErrUnknownKey
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(payloadBytes)
	if !hmac.Equal(mac.Sum(nil), sigBytes) {
		return Claims{}, ErrSignature
	}
	nowUnix := now.Unix()
	if nowUnix > exp {
		return Claims{}, ErrExpired
	}
	// Prune expired JTIs opportunistically to keep memory tightly bounded.
	for k, e := range kr.seenJTIs {
		if nowUnix > e {
			delete(kr.seenJTIs, k)
		}
	}
	jti := fields[4]
	if _, used := kr.seenJTIs[jti]; used {
		return Claims{}, ErrReplayed
	}
	kr.seenJTIs[jti] = exp

	return Claims{
		KeyID:    fields[0],
		PlayerID: fields[1],
		RoomID:   fields[2],
		ExpUnix:  exp,
		JTI:      jti,
	}, nil
}
