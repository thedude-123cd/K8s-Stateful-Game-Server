package jointoken

import (
	"encoding/base64"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	testSecret       = []byte("0123456789abcdef-unit-test")
	rotatedSecret    = []byte("rotated-secret-key-0123456789")
	revokedOldSecret = []byte("retired-secret-key-0123456789")
)

func TestIssueVerifyRoundTrip(t *testing.T) {
	iss, err := NewIssuer(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	tok := iss.Issue(42, time.Minute, now)
	if tok == "" {
		t.Fatal("Issue returned an empty token")
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 2 {
		t.Fatalf("token must have two encoded parts: %q", tok)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	fields := strings.Split(string(payload), "|")
	if len(fields) != 4 || fields[0] != DefaultKeyID || fields[1] != "42" || fields[3] == "" {
		t.Fatalf("unexpected kid/player/jti payload: %q", payload)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(sig) != sigLen {
		t.Fatalf("expected %d-byte truncated HMAC, got len=%d err=%v", sigLen, len(sig), err)
	}
	pid, err := iss.Verify(tok, now.Add(30*time.Second))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if pid != 42 {
		t.Fatalf("player id mismatch: %d", pid)
	}
}

func TestIssueUsesFreshRandomJTI(t *testing.T) {
	iss, _ := NewIssuer(testSecret)
	now := time.Unix(1700000000, 0)
	first := iss.Issue(7, time.Minute, now)
	second := iss.Issue(7, time.Minute, now)
	if first == second {
		t.Fatal("two issued tokens must not share the same random JTI")
	}
	for _, tok := range []string{first, second} {
		if _, err := iss.Verify(tok, now); err != nil {
			t.Fatalf("verify independently issued token: %v", err)
		}
	}
}

func TestKeyRingRotationAndRevocation(t *testing.T) {
	ring, err := NewKeyRing("k1", map[string][]byte{
		"k1":     testSecret,
		"k1-old": revokedOldSecret,
	})
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}
	now := time.Unix(1700000000, 0)
	oldTok, err := ring.IssueWithKey("k1-old", 7, time.Minute, now)
	if err != nil {
		t.Fatalf("issue old-key token: %v", err)
	}
	if err := ring.Revoke("k1-old"); err != nil {
		t.Fatalf("revoke k1-old: %v", err)
	}
	if _, err := ring.Verify(oldTok, now); !errors.Is(err, ErrRevokedKey) {
		t.Fatalf("revoked kid must return ErrRevokedKey, got %v", err)
	}

	unknownRing, err := NewKeyRing("unknown", map[string][]byte{"unknown": testSecret})
	if err != nil {
		t.Fatalf("unknown-key fixture: %v", err)
	}
	unknownTok := unknownRing.Issue(9, time.Minute, now)
	if _, err := ring.Verify(unknownTok, now); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("missing kid must return ErrUnknownKey, got %v", err)
	}

	activeTok := ring.Issue(42, time.Minute, now)
	if _, err := ring.Verify(activeTok, now); err != nil {
		t.Fatalf("active k1 token must verify: %v", err)
	}
}

func TestZeroDowntimeRotationKeepsOldKeyValidUntilRevoked(t *testing.T) {
	ring, _ := NewKeyRing("k1", map[string][]byte{"k1": testSecret})
	now := time.Unix(1700000000, 0)
	oldTok := ring.Issue(11, time.Minute, now)
	if err := ring.Rotate("k2", rotatedSecret); err != nil {
		t.Fatalf("Rotate: %v", err)
	}
	if _, err := ring.Verify(oldTok, now.Add(time.Second)); err != nil {
		t.Fatalf("k1 token must remain valid during rotation: %v", err)
	}
	newTok := ring.Issue(12, time.Minute, now)
	payload, _ := base64.RawURLEncoding.DecodeString(strings.Split(newTok, ".")[0])
	if !strings.HasPrefix(string(payload), "k2|") {
		t.Fatalf("new token must use active kid k2, payload=%q", payload)
	}
	if _, err := ring.Verify(newTok, now.Add(time.Second)); err != nil {
		t.Fatalf("verify k2 token: %v", err)
	}
	if err := ring.Revoke("k1"); err != nil {
		t.Fatalf("revoke retired k1: %v", err)
	}
	k2Tok, err := ring.IssueWithKey("k2", 13, time.Minute, now)
	if err != nil {
		t.Fatalf("issue k2 token: %v", err)
	}
	if _, err := ring.Verify(k2Tok, now.Add(2*time.Second)); err != nil {
		t.Fatalf("verify k2 after revoking k1: %v", err)
	}
}

func TestVerifyRejectsTamperedSignatureByte(t *testing.T) {
	iss, _ := NewIssuer(testSecret)
	now := time.Unix(1700000000, 0)
	tok := iss.Issue(42, time.Minute, now)
	parts := strings.Split(tok, ".")
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	sig[0] ^= 0x80
	tampered := parts[0] + "." + base64.RawURLEncoding.EncodeToString(sig)
	if _, err := iss.Verify(tampered, now); !errors.Is(err, ErrSignature) {
		t.Fatalf("expected ErrSignature for one-byte signature tamper, got %v", err)
	}
}

func TestVerifyRejectsTamperedPayload(t *testing.T) {
	iss, _ := NewIssuer(testSecret)
	now := time.Unix(1700000000, 0)
	tok := iss.Issue(42, time.Minute, now)
	parts := strings.Split(tok, ".")
	forgedPayload := b64("k1|7|" + itoa(now.Add(time.Minute).Unix()) + "|forged")
	if _, err := iss.Verify(forgedPayload+"."+parts[1], now); !errors.Is(err, ErrSignature) {
		t.Fatalf("expected ErrSignature for forged payload, got %v", err)
	}
}

func TestVerifyRejectsWrongSecret(t *testing.T) {
	iss, _ := NewIssuer(testSecret)
	other, _ := NewIssuer([]byte("another-secret-key-!!"))
	now := time.Unix(1700000000, 0)
	tok := other.Issue(1, time.Minute, now)
	if _, err := iss.Verify(tok, now); !errors.Is(err, ErrSignature) {
		t.Fatalf("expected ErrSignature, got %v", err)
	}
}

func TestVerifyRejectsExpired(t *testing.T) {
	iss, _ := NewIssuer(testSecret)
	now := time.Unix(1700000000, 0)
	tok := iss.Issue(1, time.Second, now)
	if _, err := iss.Verify(tok, now.Add(2*time.Second)); !errors.Is(err, ErrExpired) {
		t.Fatalf("expected ErrExpired, got %v", err)
	}
}

func TestVerifyRejectsMalformed(t *testing.T) {
	iss, _ := NewIssuer(testSecret)
	now := time.Now()
	for _, tok := range []string{"", "no-dot", "a.b.c", "!!!.###", "eA.eA"} {
		if _, err := iss.Verify(tok, now); !errors.Is(err, ErrMalformed) {
			t.Fatalf("expected ErrMalformed for %q, got %v", tok, err)
		}
	}
}

func TestVerifyRejectsSequentialReplay(t *testing.T) {
	iss, _ := NewIssuer(testSecret)
	now := time.Unix(1700000000, 0)
	tok := iss.Issue(3, time.Minute, now)
	if _, err := iss.Verify(tok, now); err != nil {
		t.Fatalf("first verify: %v", err)
	}
	if _, err := iss.Verify(tok, now.Add(time.Second)); !errors.Is(err, ErrReplay) {
		t.Fatalf("second verify must be ErrReplay, got %v", err)
	}
}

func TestVerifyConcurrentReplayAllowsExactlyOne(t *testing.T) {
	iss, _ := NewIssuer(testSecret)
	now := time.Unix(1700000000, 0)
	tok := iss.Issue(99, time.Minute, now)

	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := iss.Verify(tok, now)
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	accepted, replayed := 0, 0
	for err := range results {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, ErrReplay):
			replayed++
		default:
			t.Fatalf("unexpected concurrent verify error: %v", err)
		}
	}
	if accepted != 1 || replayed != 1 {
		t.Fatalf("concurrent replay must yield 1 ACCEPT / 1 REJECT, got accept=%d replay=%d", accepted, replayed)
	}
}

func TestJTICacheEvictsExpiredEntries(t *testing.T) {
	iss, _ := NewIssuer(testSecret)
	now := time.Unix(1700000000, 0)
	expired, err := iss.IssueWithNonce(1, time.Second, now, "ephemeral-jti")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := iss.Verify(expired, now); err != nil {
		t.Fatalf("verify ephemeral token: %v", err)
	}
	iss.mu.Lock()
	_, stored := iss.seenJTIs["ephemeral-jti"]
	iss.mu.Unlock()
	if !stored {
		t.Fatal("expected consumed JTI to be recorded")
	}

	later := now.Add(2 * time.Second)
	fresh, err := iss.IssueWithNonce(2, time.Minute, later, "fresh-jti")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := iss.Verify(fresh, later); err != nil {
		t.Fatalf("verify fresh token: %v", err)
	}
	iss.mu.Lock()
	_, oldStillStored := iss.seenJTIs["ephemeral-jti"]
	seenCount := len(iss.seenJTIs)
	iss.mu.Unlock()
	if oldStillStored || seenCount != 1 {
		t.Fatalf("expired JTI was not evicted: old=%v seen=%d", oldStillStored, seenCount)
	}
}

func TestIssuerRejectsWeakSecret(t *testing.T) {
	if _, err := NewIssuer([]byte("short")); !errors.Is(err, ErrWeakSecret) {
		t.Fatalf("expected ErrWeakSecret, got %v", err)
	}
}

func TestErrorsDoNotContainSecretsOrExpectedMAC(t *testing.T) {
	iss, _ := NewIssuer(testSecret)
	now := time.Unix(1700000000, 0)
	tok := iss.Issue(1, time.Minute, now)
	_, err := iss.Verify(tok, now.Add(2*time.Minute))
	if err == nil {
		t.Fatal("expected an error")
	}
	message := err.Error()
	if strings.Contains(message, string(testSecret)) || strings.Contains(message, strings.Split(tok, ".")[1]) {
		t.Fatalf("error leaked secret or expected signature: %q", message)
	}
}
