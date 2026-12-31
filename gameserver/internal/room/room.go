// Package room implements the authoritative 2v2 match simulation hosted inside
// each multi-room GameServer Pod (density: 6 rooms x 4 players = 24 players/Pod).
//
// Authority model (Bernier 2001): the server integrates all kinematics; client
// input only expresses intent. Abilities (dash/fire) are gated by server-side
// cooldowns and mana, so a malicious client can never force an ability through.
package room

import (
	"errors"
	"math"
	"sync"

	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/protocol"
)

// Arena and simulation constants (shared with anti-cheat tolerances).
const (
	ArenaMin       float32 = -60
	ArenaMax       float32 = 60
	PlayerRadius   float32 = 0.6
	MaxSpeed       float32 = 14
	Accel          float32 = 90
	Friction       float32 = 12
	DashImpulse    float32 = 26
	DashCooldown   int     = 40 // ticks (2s at 20 Hz)
	FireCooldown   int     = 10 // ticks (0.5s at 20 Hz)
	DashManaCost   float32 = 25
	FireManaCost   float32 = 10
	MaxMana        float32 = 100
	ManaRegenTick  float32 = 0.5
	FireRange      float32 = 18
	FireDamage     float32 = 12
	MaxHealth      float32 = 100
	RespawnTicks   int     = 60 // 3s at 20 Hz
	TeamsPerRoom   int     = 2
	PlayersPerTeam int     = 2
)

// RoomState enumerates lifecycle states of a 2v2 room.
type RoomState int

const (
	StateWaiting RoomState = iota // fewer than 4 players
	StateActive                   // 4 players, match running
	StateEnded                    // match finished, room recyclable
)

// fmin32/fmax32 keep the simulation in float32 (no float64 round-trips).
func fmin32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func fmax32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

// Vec2 is a 2D world vector (Y axis maps to world Z).
type Vec2 struct{ X, Y float32 }

func (v Vec2) Length() float32 { return float32(math.Sqrt(float64(v.X*v.X + v.Y*v.Y))) }

func (v Vec2) Dist(o Vec2) float32 {
	dx, dy := v.X-o.X, v.Y-o.Y
	return float32(math.Sqrt(float64(dx*dx + dy*dy)))
}

// Player is one authoritative player entity in a room.
type Player struct {
	ID   uint32
	Name string
	Team uint8 // 0 or 1 (2v2)
	Slot int   // 0..3

	Pos    Vec2
	Vel    Vec2
	Yaw    float32
	Health float32
	Mana   float32
	Alive  bool

	DashCooldownLeft int
	FireCooldownLeft int
	RespawnLeft      int

	// PendingInput is the latest validated movement intent applied on next tick.
	PendingInput protocol.InputStatePayload
	HasInput     bool
	// LastActionSeq tracks the last processed reliable action sequence (anti-replay).
	LastActionSeq uint16
	HasActionSeq  bool

	// Flags for snapshot delta encoding.
	Dashing bool
	Firing  bool
}

// SpawnPos returns the deterministic spawn point for a team/slot.
func SpawnPos(team uint8, slot int) Vec2 {
	// Team 0 spawns south-west/south-east, team 1 north-west/north-east.
	x := float32(-20 - slot*10)
	if team == 1 {
		x = float32(20 + slot*10)
	}
	z := float32(-40)
	if team == 1 {
		z = float32(40)
	}
	return Vec2{X: x, Y: z}
}

// Room is one authoritative 2v2 match instance.
type Room struct {
	ID      uint16
	Players []*Player
	State   RoomState
	Tick    uint32
	server  *Server
}

// CanDash reports whether the player may dash now (cooldown + mana gate).
func (p *Player) CanDash() bool {
	return p.Alive && p.DashCooldownLeft == 0 && p.Mana >= DashManaCost
}

// CanFire reports whether the player may fire now (cooldown + mana gate).
func (p *Player) CanFire() bool {
	return p.Alive && p.FireCooldownLeft == 0 && p.Mana >= FireManaCost
}

// AlivePlayers returns the living players of the given team.
func (r *Room) AlivePlayers(team uint8) []*Player {
	var out []*Player
	for _, p := range r.Players {
		if p.Team == team && p.Alive {
			out = append(out, p)
		}
	}
	return out
}

// Server owns all rooms inside one Pod (multi-room density: up to MaxRooms).
type Server struct {
	mu             sync.Mutex
	rooms          []*Room
	maxRooms       int
	playersPerRoom int
	nextPlayerID   uint32
	nextRoomID     uint16
}

// ErrRoomFull is returned when every room already has a player and none can be opened.
var ErrRoomFull = errors.New("room: all rooms are full")

// NewServer creates the multi-room simulation server.
func NewServer(maxRooms, playersPerRoom int) *Server {
	if playersPerRoom <= 0 {
		playersPerRoom = TeamsPerRoom * PlayersPerTeam
	}
	if maxRooms <= 0 {
		maxRooms = 1
	}
	return &Server{maxRooms: maxRooms, playersPerRoom: playersPerRoom, nextPlayerID: 1}
}

// MaxRooms returns the configured room density.
func (s *Server) MaxRooms() int { s.mu.Lock(); defer s.mu.Unlock(); return s.maxRooms }

// PlayersPerRoom returns the configured room size.
func (s *Server) PlayersPerRoom() int { s.mu.Lock(); defer s.mu.Unlock(); return s.playersPerRoom }

// Join assigns a new player to the room with the fewest players, opening a new
// room when needed. Teams are balanced to keep 2v2 fairness.
func (s *Server) Join(name string) (*Room, *Player, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var target *Room
	for _, r := range s.rooms {
		if len(r.Players) < s.playersPerRoom {
			if target == nil || len(r.Players) < len(target.Players) {
				target = r
			}
		}
	}
	if target == nil {
		if len(s.rooms) >= s.maxRooms {
			return nil, nil, ErrRoomFull
		}
		s.nextRoomID++
		target = &Room{ID: s.nextRoomID, server: s}
		s.rooms = append(s.rooms, target)
	}

	slot := len(target.Players)
	if slot >= s.playersPerRoom {
		return nil, nil, ErrRoomFull
	}
	s.nextPlayerID++
	team := uint8(slot % TeamsPerRoom) // interleave teams: 0,1,0,1
	p := &Player{
		ID:     s.nextPlayerID,
		Name:   name,
		Team:   team,
		Slot:   slot,
		Pos:    SpawnPos(team, slot/TeamsPerRoom),
		Health: MaxHealth,
		Mana:   MaxMana,
		Alive:  true,
	}
	target.Players = append(target.Players, p)
	if len(target.Players) == s.playersPerRoom {
		target.State = StateActive
	}
	return target, p, nil
}

// Rooms returns a snapshot slice of rooms (for metrics and tests).
func (s *Server) Rooms() []*Room {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*Room(nil), s.rooms...)
}

// RoomCount returns the number of existing rooms.
func (s *Server) RoomCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rooms)
}

// PlayerCount returns the total number of joined players across rooms.
func (s *Server) PlayerCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.rooms {
		n += len(r.Players)
	}
	return n
}

// ApplyInput stores the validated movement intent for the next simulation tick.
func (r *Room) ApplyInput(p *Player, in protocol.InputStatePayload) {
	p.PendingInput = in
	p.HasInput = true
	if !math.IsNaN(float64(in.Yaw)) {
		p.Yaw = in.Yaw
	}
}

// ApplyAction applies an authoritative ability (dash/fire) after the caller
// validated schema. Cooldown/mana gates are enforced here; a denied ability
// is silently cancelled (no state change) and reported via the bool result.
func (r *Room) ApplyAction(p *Player, action protocol.ImportantActionPayload) bool {
	switch action.ActionType {
	case protocol.ActionDash:
		if !p.CanDash() {
			return false
		}
		p.Mana -= DashManaCost
		p.DashCooldownLeft = DashCooldown
		p.Dashing = true
		// Dash impulse along the facing direction (yaw in degrees).
		rad := float64(p.Yaw) * math.Pi / 180
		p.Vel.X += DashImpulse * float32(math.Cos(rad))
		p.Vel.Y += DashImpulse * float32(math.Sin(rad))
		return true
	case protocol.ActionFire:
		if !p.CanFire() {
			return false
		}
		p.Mana -= FireManaCost
		p.FireCooldownLeft = FireCooldown
		p.Firing = true
		r.resolveFire(p)
		return true
	default:
		return false
	}
}

// resolveFire performs hitscan damage on the nearest living enemy in range.
func (r *Room) resolveFire(shooter *Player) {
	if !shooter.Alive {
		return
	}
	var nearest *Player
	best := float32(math.MaxFloat32)
	for _, p := range r.Players {
		if p.Team == shooter.Team || !p.Alive {
			continue
		}
		if d := shooter.Pos.Dist(p.Pos); d < best {
			best = d
			nearest = p
		}
	}
	if nearest != nil && best <= FireRange {
		nearest.Health -= FireDamage
		if nearest.Health <= 0 {
			nearest.Health = 0
			nearest.Alive = false
			nearest.RespawnLeft = RespawnTicks
		}
	}
}

// Step advances the room by dt seconds at the given tick rate. It integrates
// authoritative kinematics, regenerates mana, ticks cooldowns and respawns.
func (r *Room) Step(dt float32) {
	r.Tick++
	for _, p := range r.Players {
		if p.DashCooldownLeft > 0 {
			p.DashCooldownLeft--
		}
		if p.FireCooldownLeft > 0 {
			p.FireCooldownLeft--
		}
		if p.DashCooldownLeft == 0 {
			p.Dashing = false
		}
		if p.FireCooldownLeft == 0 {
			p.Firing = false
		}
		if !p.Alive {
			p.RespawnLeft--
			if p.RespawnLeft <= 0 {
				p.Alive = true
				p.Health = MaxHealth
				p.Mana = MaxMana
				p.Pos = SpawnPos(p.Team, p.Slot/TeamsPerRoom)
				p.Vel = Vec2{}
			}
			continue
		}

		// Mana regeneration.
		p.Mana = fmin32(MaxMana, p.Mana+ManaRegenTick)

		// Authoritative movement integration from validated intent.
		if p.HasInput {
			dir := Vec2{X: p.PendingInput.DirX, Y: p.PendingInput.DirY}
			if l := dir.Length(); l > 1 {
				dir.X /= l
				dir.Y /= l
			}
			p.Vel.X += dir.X * Accel * dt
			p.Vel.Y += dir.Y * Accel * dt
			p.HasInput = false
		}
		// Friction toward zero velocity.
		speed := p.Vel.Length()
		if speed > 0 {
			drop := fmax32(0, speed-Friction*dt)
			scale := drop / speed
			p.Vel.X *= scale
			p.Vel.Y *= scale
		}
		// Hard speed clamp (authoritative cap; speedhack packets cannot exceed).
		if s := p.Vel.Length(); s > MaxSpeed {
			p.Vel.X *= MaxSpeed / s
			p.Vel.Y *= MaxSpeed / s
		}
		p.Pos.X += p.Vel.X * dt
		p.Pos.Y += p.Vel.Y * dt

		// Arena bounds clamp with radius margin.
		p.Pos.X = fmax32(ArenaMin+PlayerRadius, fmin32(ArenaMax-PlayerRadius, p.Pos.X))
		p.Pos.Y = fmax32(ArenaMin+PlayerRadius, fmin32(ArenaMax-PlayerRadius, p.Pos.Y))
	}
}

// RemovePlayer detaches a player from the room (disconnect/kick). The room
// returns to Waiting state until refilled.
func (r *Room) RemovePlayer(p *Player) {
	if r.server == nil {
		return
	}
	for i, q := range r.Players {
		if q.ID == p.ID {
			r.Players = append(r.Players[:i], r.Players[i+1:]...)
			break
		}
	}
	if len(r.Players) < r.server.playersPerRoom {
		r.State = StateWaiting
	}
}
