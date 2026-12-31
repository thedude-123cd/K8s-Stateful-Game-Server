package room

import (
	"math"
	"testing"

	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/protocol"
)

func TestJoinBalancesTeamsAndSpawns(t *testing.T) {
	srv := NewServer(6, 4)
	var players []*Player
	for i := 0; i < 4; i++ {
		_, p, err := srv.Join("p")
		if err != nil {
			t.Fatal(err)
		}
		players = append(players, p)
	}
	// 2v2 interleave: teams 0,1,0,1.
	wantTeams := []uint8{0, 1, 0, 1}
	for i, p := range players {
		if p.Team != wantTeams[i] {
			t.Fatalf("player %d team = %d, want %d", i, p.Team, wantTeams[i])
		}
	}
	// No two players share a spawn point.
	for i := 0; i < len(players); i++ {
		for j := i + 1; j < len(players); j++ {
			if players[i].Pos == players[j].Pos {
				t.Fatal("spawn collision")
			}
		}
	}
	rooms := srv.Rooms()
	if len(rooms) != 1 || rooms[0].State != StateActive {
		t.Fatalf("expected 1 active room, got %d rooms state=%v", len(rooms), rooms[0].State)
	}
}

func TestRoomDensityCap(t *testing.T) {
	// Multi-room density: 6 rooms x 4 players = 24 players per Pod.
	srv := NewServer(6, 4)
	for i := 0; i < 24; i++ {
		if _, _, err := srv.Join("p"); err != nil {
			t.Fatalf("join %d failed: %v", i, err)
		}
	}
	if srv.RoomCount() != 6 {
		t.Fatalf("expected 6 rooms, got %d", srv.RoomCount())
	}
	if _, _, err := srv.Join("overflow"); err != ErrRoomFull {
		t.Fatalf("expected ErrRoomFull, got %v", err)
	}
	if srv.PlayerCount() != 24 {
		t.Fatalf("expected 24 players, got %d", srv.PlayerCount())
	}
}

func newFullRoom(t *testing.T) (*Server, *Room) {
	t.Helper()
	srv := NewServer(1, 4)
	for i := 0; i < 4; i++ {
		if _, _, err := srv.Join("p"); err != nil {
			t.Fatal(err)
		}
	}
	return srv, srv.Rooms()[0]
}

func TestAuthoritativeMovementClampedToArena(t *testing.T) {
	_, r := newFullRoom(t)
	p := r.Players[0]
	// Push the player hard toward the wall for many ticks; position must clamp.
	p.PendingInput = protocol.InputStatePayload{DirX: 1, DirY: 1}
	p.HasInput = true
	for i := 0; i < 400; i++ {
		p.PendingInput = protocol.InputStatePayload{DirX: 1, DirY: 1}
		p.HasInput = true
		r.Step(1 / 20)
	}
	if p.Pos.X > ArenaMax-PlayerRadius+1e-4 || p.Pos.Y > ArenaMax-PlayerRadius+1e-4 {
		t.Fatalf("player escaped arena: %+v", p.Pos)
	}
	// Speed must never exceed the authoritative cap (speedhack clamp).
	if s := p.Vel.Length(); s > MaxSpeed+1e-4 {
		t.Fatalf("speed %f exceeds cap %f", s, MaxSpeed)
	}
}

func TestSpeedhackCannotOvertakeCap(t *testing.T) {
	_, r := newFullRoom(t)
	p := r.Players[0]
	// Simulate a hacked huge velocity injection; the clamp must cap it.
	p.Vel = Vec2{X: 10000, Y: 10000}
	r.Step(1 / 20)
	if s := p.Vel.Length(); s > MaxSpeed+1e-4 {
		t.Fatalf("velocity not clamped: %f", s)
	}
}

func TestDashCooldownAndManaGate(t *testing.T) {
	_, r := newFullRoom(t)
	p := r.Players[0]
	if !p.CanDash() {
		t.Fatal("fresh player must be able to dash")
	}
	ok := r.ApplyAction(p, protocol.ImportantActionPayload{ActionType: protocol.ActionDash})
	if !ok {
		t.Fatal("dash should apply")
	}
	if p.Mana != MaxMana-DashManaCost {
		t.Fatalf("mana after dash = %f", p.Mana)
	}
	if p.CanDash() {
		t.Fatal("dash must be on cooldown")
	}
	// Second dash denied by cooldown.
	if r.ApplyAction(p, protocol.ImportantActionPayload{ActionType: protocol.ActionDash}) {
		t.Fatal("second dash must be denied")
	}
	// Cooldown expires after DashCooldown ticks.
	for i := 0; i < DashCooldown; i++ {
		r.Step(1 / 20)
	}
	if !p.CanDash() {
		t.Fatal("dash cooldown should have expired")
	}
}

func TestDashManaExhaustion(t *testing.T) {
	_, r := newFullRoom(t)
	p := r.Players[0]
	p.Mana = DashManaCost - 1
	if p.CanDash() {
		t.Fatal("dash must be denied without mana")
	}
	if r.ApplyAction(p, protocol.ImportantActionPayload{ActionType: protocol.ActionDash}) {
		t.Fatal("dash must be denied without mana")
	}
}

func TestFireDamageAndRespawn(t *testing.T) {
	_, r := newFullRoom(t)
	shooter := r.Players[0] // team 0
	victim := r.Players[1]  // teams interleave 0,1,0,1 => index1 is team 1
	if victim.Team == shooter.Team {
		t.Fatal("test setup expects different teams")
	}
	// Place enemies in range.
	shooter.Pos = Vec2{X: 0, Y: 0}
	victim.Pos = Vec2{X: 5, Y: 0}
	victim.Health = FireDamage - 1 // next hit kills
	ok := r.ApplyAction(shooter, protocol.ImportantActionPayload{ActionType: protocol.ActionFire})
	if !ok {
		t.Fatal("fire should apply")
	}
	if victim.Alive {
		t.Fatal("victim should be dead")
	}
	if victim.Health != 0 {
		t.Fatalf("health after death = %f", victim.Health)
	}
	// Respawn after RespawnTicks.
	for i := 0; i < RespawnTicks; i++ {
		r.Step(1 / 20)
	}
	if !victim.Alive || victim.Health != MaxHealth {
		t.Fatalf("respawn failed: alive=%v health=%f", victim.Alive, victim.Health)
	}
}

func TestFireOutOfRangeMisses(t *testing.T) {
	_, r := newFullRoom(t)
	shooter := r.Players[0]
	victim := r.Players[1]
	if victim.Team == shooter.Team {
		t.Fatal("setup")
	}
	shooter.Pos = Vec2{X: -50, Y: -50}
	victim.Pos = Vec2{X: 50, Y: 50}
	r.ApplyAction(shooter, protocol.ImportantActionPayload{ActionType: protocol.ActionFire})
	if victim.Health != MaxHealth {
		t.Fatal("out-of-range fire must not damage")
	}
}

func TestRemovePlayerReturnsRoomToWaiting(t *testing.T) {
	srv, r := newFullRoom(t)
	p := r.Players[3]
	r.RemovePlayer(p)
	if r.State != StateWaiting {
		t.Fatalf("state = %v, want waiting", r.State)
	}
	if len(r.Players) != 3 {
		t.Fatalf("player count = %d", len(r.Players))
	}
	// Rejoining fills the slot and reactivates the room.
	_, np, err := srv.Join("newcomer")
	if err != nil {
		t.Fatal(err)
	}
	if r.State != StateActive {
		t.Fatal("room should be active again")
	}
	if np.ID == p.ID {
		t.Fatal("new player id collision")
	}
}

func TestManaRegen(t *testing.T) {
	_, r := newFullRoom(t)
	p := r.Players[0]
	p.Mana = 0
	r.Step(1 / 20)
	if p.Mana != ManaRegenTick {
		t.Fatalf("mana regen = %f", p.Mana)
	}
	p.Mana = MaxMana - 0.1
	r.Step(1 / 20)
	if math.Abs(float64(p.Mana-MaxMana)) > 1e-4 {
		t.Fatalf("mana must clamp at max, got %f", p.Mana)
	}
}
