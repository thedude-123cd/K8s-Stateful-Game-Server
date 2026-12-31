// Package matchmaker implements the decoupled Open-Match-style Director service:
// verifies player is not banned -> allocates an Agones Multi-Room slot -> issues a
// single-use HMAC JoinToken (kid + jti). Clients never receive Kubernetes credentials.
package matchmaker

import (
	"context"
	"errors"
	"time"

	"github.com/stateful-gameserver-k8s/nakama-backend/internal/allocator"
	"github.com/stateful-gameserver-k8s/nakama-backend/internal/ban"
	"github.com/stateful-gameserver-k8s/nakama-backend/internal/token"
)

// ErrPlayerBanned is returned when a player is blocked by the Cross-Match Ban Feedback store.
var ErrPlayerBanned = errors.New("matchmaker: player is temporarily banned")

// Allocator abstracts Agones GameServerAllocation for clean unit testing.
type Allocator interface {
	Allocate(ctx context.Context) (allocator.AllocationResult, error)
}

// MatchTicket is returned to Unity Client or Load-Test Bots after matchmaking succeeds.
type MatchTicket struct {
	GameServerName string `json:"gameserver_name"`
	Address        string `json:"address"`
	Port           int    `json:"port"`
	RoomID         string `json:"room_id"`
	JoinToken      string `json:"join_token"`
	ExpiresAtUnix  int64  `json:"expires_at_unix"`
}

// Service coordinates ban checks, Agones allocation, and JoinToken signing.
type Service struct {
	Alloc    Allocator
	Keys     *token.KeyRing
	Bans     *ban.Store
	TokenTTL time.Duration
	BanTTL   time.Duration
}

// FindMatch2v2 allocates a room slot and issues a single-use HMAC JoinToken if player is clean.
func (s *Service) FindMatch2v2(ctx context.Context, playerID, roomID string, now time.Time) (MatchTicket, error) {
	if banned, _ := s.Bans.IsBanned(playerID, now); banned {
		return MatchTicket{}, ErrPlayerBanned
	}
	res, err := s.Alloc.Allocate(ctx)
	if err != nil {
		return MatchTicket{}, err
	}
	ttl := s.TokenTTL
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	tok, claims, err := s.Keys.Issue(playerID, roomID, ttl, now)
	if err != nil {
		return MatchTicket{}, err
	}
	return MatchTicket{
		GameServerName: res.GameServerName,
		Address:        res.Address,
		Port:           res.Port,
		RoomID:         roomID,
		JoinToken:      tok,
		ExpiresAtUnix:  claims.ExpUnix,
	}, nil
}

// ReportCheatBan records a confirmed strike kick reported by a GameServer Pod.
func (s *Service) ReportCheatBan(playerID, roomID, reason string, strikes int, now time.Time) ban.Record {
	ttl := s.BanTTL
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	return s.Bans.RecordBan(playerID, roomID, reason, strikes, ttl, now)
}
