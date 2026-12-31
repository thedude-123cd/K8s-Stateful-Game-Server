package nakama_backend_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stateful-gameserver-k8s/nakama-backend/internal/allocator"
	"github.com/stateful-gameserver-k8s/nakama-backend/internal/ban"
	"github.com/stateful-gameserver-k8s/nakama-backend/internal/matchmaker"
	"github.com/stateful-gameserver-k8s/nakama-backend/internal/token"
)

func TestJoinTokenRotationAndReplay(t *testing.T) {
	now := time.Unix(1700000000, 0)
	kr, err := token.NewKeyRing("k1", map[string][]byte{"k1": []byte("super-secret-key-01")})
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}

	tok1, claims1, err := kr.Issue("p1", "room-01", 60*time.Second, now)
	if err != nil {
		t.Fatalf("Issue k1: %v", err)
	}
	if claims1.KeyID != "k1" || claims1.JTI == "" {
		t.Fatalf("unexpected claims: %+v", claims1)
	}

	// Rotate to k2: k1 token must still verify once (zero-downtime rotation).
	if err := kr.Rotate("k2", []byte("rotated-secret-key-02")); err != nil {
		t.Fatalf("Rotate: %v", err)
	}
	got, err := kr.VerifyAndConsume(tok1, now.Add(5*time.Second))
	if err != nil || got.PlayerID != "p1" || got.RoomID != "room-01" {
		t.Fatalf("expected valid rotated token, got %+v err=%v", got, err)
	}
	// Replaying the same jti must fail.
	if _, err := kr.VerifyAndConsume(tok1, now.Add(6*time.Second)); !errors.Is(err, token.ErrReplayed) {
		t.Fatalf("expected ErrReplayed, got %v", err)
	}
	// Expired token must fail.
	tok2, _, _ := kr.Issue("p2", "room-02", 10*time.Second, now)
	if _, err := kr.VerifyAndConsume(tok2, now.Add(11*time.Second)); !errors.Is(err, token.ErrExpired) {
		t.Fatalf("expected ErrExpired, got %v", err)
	}
}

func TestAgonesAllocatorCountersPayload(t *testing.T) {
	var seen AuthCheck
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Auth = r.Header.Get("Authorization")
		seen.Path = r.URL.Path
		var body allocator.AllocationRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode allocation body: %v", err)
		}
		if len(body.Spec.Selectors) != 1 || body.Spec.Selectors[0].Counters["rooms"].MinAvailable != 1 {
			t.Errorf("missing rooms minAvailable=1 selector: %+v", body.Spec.Selectors)
		}
		if body.Spec.Counters["rooms"].Action != "Increment" {
			t.Errorf("expected Increment action on rooms counter")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":{"state":"Allocated","gameServerName":"multiroom-pod-1","address":"127.0.0.1","ports":[{"port":7000}]}}`))
	}))
	defer ts.Close()

	c := &allocator.Client{
		APIServer: ts.URL,
		Namespace: "game-fleet",
		FleetName: "multiroom-arena-2v2",
		Token:     "sa-token-placeholder",
		HTTP:      ts.Client(),
	}
	res, err := c.Allocate(context.Background())
	if err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	if res.GameServerName != "multiroom-pod-1" || res.Port != 7000 {
		t.Fatalf("unexpected allocation result: %+v", res)
	}
	if seen.Auth != "Bearer sa-token-placeholder" {
		t.Fatalf("missing bearer token header: %q", seen.Auth)
	}
}

type AuthCheck struct {
	Auth string
	Path string
}

type fakeAlloc struct{}

func (fakeAlloc) Allocate(context.Context) (allocator.AllocationResult, error) {
	return allocator.AllocationResult{
		GameServerName: "multiroom-arena-2v2-abc",
		Address:        "127.0.0.1",
		Port:           7001,
		State:          "Allocated",
	}, nil
}

func TestMatchmakerDirectorCrossMatchBanLoop(t *testing.T) {
	now := time.Unix(1700001000, 0)
	kr, _ := token.NewKeyRing("k1", map[string][]byte{"k1": []byte("matchmaker-secret-key-99")})
	svc := &matchmaker.Service{
		Alloc:    fakeAlloc{},
		Keys:     kr,
		Bans:     ban.NewStore(),
		TokenTTL: 60 * time.Second,
		BanTTL:   5 * time.Minute,
	}

	// Clean player receives a valid ticket + JoinToken.
	ticket, err := svc.FindMatch2v2(context.Background(), "cheater-01", "room-01", now)
	if err != nil || ticket.Port != 7001 || ticket.JoinToken == "" {
		t.Fatalf("expected ticket, got %+v err=%v", ticket, err)
	}

	// GameServer reports strike kick -> cross-match ban blocks entry into room-02.
	svc.ReportCheatBan("cheater-01", "room-01", "speedhack", 55, now.Add(10*time.Second))
	if _, err := svc.FindMatch2v2(context.Background(), "cheater-01", "room-02", now.Add(20*time.Second)); !errors.Is(err, matchmaker.ErrPlayerBanned) {
		t.Fatalf("expected ErrPlayerBanned in room-02, got %v", err)
	}

	// After ban expires, player may queue again.
	if _, err := svc.FindMatch2v2(context.Background(), "cheater-01", "room-03", now.Add(6*time.Minute)); err != nil {
		t.Fatalf("expected player allowed after ban expiry, got %v", err)
	}
}
