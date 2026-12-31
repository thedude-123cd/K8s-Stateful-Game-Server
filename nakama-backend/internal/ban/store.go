// Package ban provides the Cross-Match Anti-Cheat Ban Feedback store.
// GameServer Pods report confirmed strike kicks asynchronously over internal
// NetworkPolicy-allowed TCP :7350; Matchmaker blocks banned players across all 30 rooms.
package ban

import (
	"sync"
	"time"
)

// Record stores an active or historical ban audit entry (persisted async to Postgres in prod).
type Record struct {
	PlayerID string
	RoomID   string
	Reason   string
	Strikes  int
	BanUntil time.Time
}

// Store is a concurrency-safe in-memory ban cache designed to sit in front of Postgres 16 Alpine.
type Store struct {
	mu      sync.RWMutex
	records map[string]Record
}

// NewStore initializes an empty ban store.
func NewStore() *Store {
	return &Store{records: make(map[string]Record)}
}

// RecordBan registers or extends a player's temporary ban.
func (s *Store) RecordBan(playerID, roomID, reason string, strikes int, duration time.Duration, now time.Time) Record {
	rec := Record{
		PlayerID: playerID,
		RoomID:   roomID,
		Reason:   reason,
		Strikes:  strikes,
		BanUntil: now.Add(duration),
	}
	s.mu.Lock()
	if existing, ok := s.records[playerID]; ok && existing.BanUntil.After(rec.BanUntil) {
		rec.BanUntil = existing.BanUntil
	}
	s.records[playerID] = rec
	s.mu.Unlock()
	return rec
}

// IsBanned reports whether playerID is currently blocked from entering any match room.
func (s *Store) IsBanned(playerID string, now time.Time) (bool, Record) {
	s.mu.RLock()
	rec, ok := s.records[playerID]
	s.mu.RUnlock()
	if !ok {
		return false, Record{}
	}
	if now.After(rec.BanUntil) {
		return false, Record{}
	}
	return true, rec
}
