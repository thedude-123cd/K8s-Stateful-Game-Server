package jointoken

import (
	"strings"
	"testing"
	"time"
)

var testSecret = []byte("0123456789abcdef-unit-test")

func TestIssueVerifyRoundTrip(t *testing.T) {
	iss, err := NewIssuer(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	tok := iss.Issue(42, time.Minute, now)
	pid, err := iss.Verify(tok, now.Add(30*time.Second))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if pid != 42 {
		t.Fatalf("player id mismatch: %d", pid)
	}
}

func TestVerifyRejectsTamperedPayload(t *testing.T) {
	iss, _ := NewIssuer(testSecret)
	now := time.Now()
	tok := iss.Issue(42, time.Minute, now)
	parts := strings.Split(tok, ".")
	// Forge a payload claiming player 7 with the original signature.
	forged := b64("7|"+itoa(now.Add(time.Minute).Unix())) + "." + parts[1]
	if _, err := iss.Verify(forged, now); err == nil {
		t.Fatal("expected signature rejection for forged payload")
	}
}

func TestVerifyRejectsWrongSecret(t *testing.T) {
	iss, _ := NewIssuer(testSecret)
	other, _ := NewIssuer([]byte("another-secret-key-!!"))
	now := time.Now()
	tok := other.Issue(1, time.Minute, now)
	if _, err := iss.Verify(tok, now); err != ErrSignature {
		t.Fatalf("expected signature error, got %v", err)
	}
}

func TestVerifyRejectsExpired(t *testing.T) {
	iss, _ := NewIssuer(testSecret)
	now := time.Now()
	tok := iss.Issue(1, time.Second, now)
	if _, err := iss.Verify(tok, now.Add(2*time.Second)); err != ErrExpired {
		t.Fatalf("expected expiry error, got %v", err)
	}
}

func TestVerifyRejectsMalformed(t *testing.T) {
	iss, _ := NewIssuer(testSecret)
	for _, tok := range []string{"", "no-dot", "a.b.c", "!!!.###"} {
		if _, err := iss.Verify(tok, time.Now()); err == nil {
			t.Fatalf("expected error for token %q", tok)
		}
	}
}

func TestIssuerRejectsWeakSecret(t *testing.T) {
	if _, err := NewIssuer([]byte("short")); err == nil {
		t.Fatal("expected weak secret rejection")
	}
}
