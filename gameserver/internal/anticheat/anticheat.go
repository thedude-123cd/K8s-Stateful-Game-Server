// Package anticheat implements the 5-step authoritative anti-cheat pipeline
// for the multi-room 2v2 game server (Phase 2).
//
// Pipeline mapping (per RESEARCH_GUIDE.md and k8s-agones-coding-standards.md):
//
//	Step 1 - Zero-Trust Binary Schema & NaN/Inf Sanity Check (ValidateSchema)
//	Step 2 - sequence_number Anti-Replay & Per-Player Token-Bucket Rate Limit
//	Step 3 - Authoritative Kinematics, Cooldown/Mana Check & OpServerReconcile
//	Step 4 - Team 2v2 AoI/Fog-of-War Selective Broadcast (enforced at the
//	         broadcast layer via internal/aoi; reported here as StepAoIBroadcast)
//	Step 5 - Leaky-Bucket Weighted Strike Score with Time Decay (StrikeSystem)
//
// Design notes:
//   - Server is fully authoritative: client input only requests intent; the
//     server integrates kinematics. A client-predicted position is carried in
//     InputState purely for divergence detection (Bernier 2001 reconciliation).
//   - Rejections feed the weighted strike system instead of hard-threshold
//     kicks (the TN2 baseline). Exponential time decay prevents false-positive
//     kicks under network jitter.
package anticheat

import (
	"math"
	"sync"
	"time"

	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/protocol"
)

// Step identifies which pipeline stage produced a decision.
type Step int

const (
	StepNone Step = iota
	StepSchema
	StepReplayRate
	StepKinematics
	StepAoIBroadcast
	StepStrikeSystem
)

func (s Step) String() string {
	switch s {
	case StepSchema:
		return "schema"
	case StepReplayRate:
		return "replay_rate"
	case StepKinematics:
		return "kinematics"
	case StepAoIBroadcast:
		return "aoi_broadcast"
	case StepStrikeSystem:
		return "strike_system"
	default:
		return "none"
	}
}

// Rejection reason codes (stable labels for Prometheus metrics).
const (
	ReasonNaNInf          = "nan_inf"
	ReasonDirMagnitude    = "dir_magnitude"
	ReasonPositionBounds  = "position_bounds"
	ReasonPayloadSchema   = "payload_schema"
	ReasonReplayStaleSeq  = "replay_stale_seq"
	ReasonRateLimit       = "rate_limit"
	ReasonTeleportDiverge = "teleport_divergence"
	ReasonAbilityDenied   = "ability_denied"
	ReasonKickThreshold   = "kick_threshold"
)

// Decision is the outcome of running a packet through the pipeline.
type Decision struct {
	Accept       bool
	Step         Step
	Reason       string
	Reconcile    bool // server must send OpServerReconcile to the client
	Kick         bool // strike score exceeded the kick threshold
	StrikeWeight float64
}

// TokenBucket is a classic token bucket for per-player packet rate limiting.
type TokenBucket struct {
	rate   float64 // tokens per second (sustained)
	burst  float64 // bucket capacity (burst allowance)
	tokens float64
	last   time.Time
}

// NewTokenBucket creates a full bucket.
func NewTokenBucket(rate, burst float64) *TokenBucket {
	return &TokenBucket{rate: rate, burst: burst, tokens: burst, last: time.Now()}
}

// Allow consumes one token if available, advancing the bucket to now.
func (tb *TokenBucket) Allow(now time.Time) bool {
	dt := now.Sub(tb.last).Seconds()
	if dt > 0 {
		tb.tokens = math.Min(tb.burst, tb.tokens+dt*tb.rate)
		tb.last = now
	}
	if tb.tokens >= 1 {
		tb.tokens--
		return true
	}
	return false
}

// StrikeConfig tunes the leaky-bucket weighted strike system (step 5).
type StrikeConfig struct {
	// KickThreshold is the strike score at which a player is kicked.
	KickThreshold float64
	// HalfLife is the time for the score to decay by half (time decay).
	HalfLife time.Duration
	// Weights per rejection reason.
	WeightSchema       float64
	WeightReplay       float64
	WeightRateFlood    float64
	WeightKinematics   float64
	WeightAbilityAbuse float64
}

// DefaultStrikeConfig mirrors the NCKH TN2 proposal: soft weighted strikes
// with decay instead of hard-threshold kicks (anti false-positive under jitter).
func DefaultStrikeConfig() StrikeConfig {
	return StrikeConfig{
		KickThreshold:      10.0,
		HalfLife:           30 * time.Second,
		WeightSchema:       3.0,
		WeightReplay:       2.0,
		WeightRateFlood:    1.0,
		WeightKinematics:   1.5,
		WeightAbilityAbuse: 1.0,
	}
}

type strikeState struct {
	score  float64
	lastAt time.Time
}

// StrikeSystem maintains per-player leaky-bucket strike scores with
// exponential time decay. All methods are safe for concurrent use.
type StrikeSystem struct {
	cfg    StrikeConfig
	mu     sync.Mutex
	states map[uint32]*strikeState
	decay  float64 // natural log decay per second
}

// NewStrikeSystem creates a strike system with the given config.
func NewStrikeSystem(cfg StrikeConfig) *StrikeSystem {
	hl := cfg.HalfLife.Seconds()
	if hl <= 0 {
		hl = 30
	}
	return &StrikeSystem{
		cfg:    cfg,
		states: make(map[uint32]*strikeState),
		decay:  math.Ln2 / hl,
	}
}

// Add records a weighted strike for the player at time now, applying decay
// since the player's last update. It returns the current score and whether
// the kick threshold was crossed.
func (ss *StrikeSystem) Add(playerID uint32, weight float64, now time.Time) (float64, bool) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	st, ok := ss.states[playerID]
	if !ok {
		st = &strikeState{lastAt: now}
		ss.states[playerID] = st
	}
	elapsed := now.Sub(st.lastAt).Seconds()
	if elapsed > 0 {
		st.score *= math.Exp(-ss.decay * elapsed)
		st.lastAt = now
	}
	st.score += weight
	if st.score >= ss.cfg.KickThreshold {
		return st.score, true
	}
	return st.score, false
}

// Score returns the current (decayed) strike score for a player.
func (ss *StrikeSystem) Score(playerID uint32, now time.Time) float64 {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	st, ok := ss.states[playerID]
	if !ok {
		return 0
	}
	elapsed := now.Sub(st.lastAt).Seconds()
	if elapsed <= 0 {
		return st.score
	}
	return st.score * math.Exp(-ss.decay*elapsed)
}

// Reset clears the strike state for a player (e.g., after rejoin).
func (ss *StrikeSystem) Reset(playerID uint32) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	delete(ss.states, playerID)
}

// PipelineConfig configures the input validation pipeline.
type PipelineConfig struct {
	// RatePerSecond is the sustained allowed input packets per player.
	RatePerSecond float64
	// Burst allows short input bursts (e.g., after a stall).
	Burst float64
	// ArenaMin/ArenaMax bound the world; positions outside are NaN/bounds cheats.
	ArenaMin float32
	ArenaMax float32
	// MaxDirMagnitude tolerates slightly-over-normalized input directions.
	MaxDirMagnitude float32
	// TicksPerSecond is used to derive the kinematic divergence tolerance.
	TicksPerSecond float64
	// MaxSpeed matches the authoritative movement speed (m/s).
	MaxSpeed float32
	// JitterMargin adds slack for network jitter so honest players behind a
	// lossy link are not falsely reconciled (TN2 false-positive metric).
	JitterMargin float32
	Strike       StrikeConfig
}

// DefaultPipelineConfig returns tuned defaults for 20 Hz 2v2 arena gameplay.
func DefaultPipelineConfig() PipelineConfig {
	return PipelineConfig{
		RatePerSecond:   30,
		Burst:           60,
		ArenaMin:        -60,
		ArenaMax:        60,
		MaxDirMagnitude: 1.2,
		TicksPerSecond:  20,
		MaxSpeed:        14,
		JitterMargin:    2.5,
		Strike:          DefaultStrikeConfig(),
	}
}

// KinematicContext carries the authoritative server-side state needed by
// step 3 (kinematics) without importing the room simulation package.
type KinematicContext struct {
	ServerPosX float32
	ServerPosZ float32
	DT         float32 // seconds per tick
	// Ability gates reported by the room simulation (cooldown/mana state).
	CanDash bool
	CanFire bool
}

// Pipeline orchestrates steps 1, 2, 3 and 5. Step 4 (AoI selective broadcast)
// is enforced by the server broadcast layer using internal/aoi.
type Pipeline struct {
	cfg     PipelineConfig
	strikes *StrikeSystem
	mu      sync.Mutex
	buckets map[uint32]*TokenBucket
	lastSeq map[uint32]uint16
	seqSeen map[uint32]bool
}

// NewPipeline builds a pipeline with per-player rate limiters and strike state.
func NewPipeline(cfg PipelineConfig) *Pipeline {
	return &Pipeline{
		cfg:     cfg,
		strikes: NewStrikeSystem(cfg.Strike),
		buckets: make(map[uint32]*TokenBucket),
		lastSeq: make(map[uint32]uint16),
		seqSeen: make(map[uint32]bool),
	}
}

// Strikes exposes the strike system (for metrics and tests).
func (p *Pipeline) Strikes() *StrikeSystem { return p.strikes }

func (p *Pipeline) bucket(playerID uint32) *TokenBucket {
	p.mu.Lock()
	defer p.mu.Unlock()
	tb, ok := p.buckets[playerID]
	if !ok {
		tb = NewTokenBucket(p.cfg.RatePerSecond, p.cfg.Burst)
		p.buckets[playerID] = tb
	}
	return tb
}

// ForgetPlayer clears per-player anti-cheat state (on disconnect).
func (p *Pipeline) ForgetPlayer(playerID uint32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.buckets, playerID)
	delete(p.lastSeq, playerID)
	delete(p.seqSeen, playerID)
	p.strikes.Reset(playerID)
}

// reject records a weighted strike (step 5) and builds the decision.
func (p *Pipeline) reject(playerID uint32, step Step, reason string, weight float64, now time.Time, reconcile bool) Decision {
	score, kicked := p.strikes.Add(playerID, weight, now)
	_ = score
	d := Decision{
		Accept:       false,
		Step:         step,
		Reason:       reason,
		Reconcile:    reconcile,
		Kick:         kicked,
		StrikeWeight: weight,
	}
	if kicked {
		d.Step = StepStrikeSystem
		d.Reason = ReasonKickThreshold
	}
	return d
}

// ProcessInput runs steps 1, 2, 3 (and feeds step 5) for one client input packet.
//
// Parameters:
//   - pkt: the decoded packet (header carries the client sequence number)
//   - in: the decoded InputStatePayload
//   - kctx: authoritative kinematic context from the room simulation
//   - now: injected clock for deterministic tests
func (p *Pipeline) ProcessInput(playerID uint32, pkt *protocol.Packet, in protocol.InputStatePayload, kctx KinematicContext, now time.Time) Decision {
	// ---- Step 1: Zero-Trust Binary Schema & NaN/Inf Sanity Check ----
	if d, bad := p.validateSchema(in); bad {
		return p.reject(playerID, StepSchema, d, p.cfg.Strike.WeightSchema, now, false)
	}

	// ---- Step 2: sequence_number Anti-Replay & Token-Bucket Rate Limit ----
	p.mu.Lock()
	seen := p.seqSeen[playerID]
	stale := seen && !protocol.SeqAfter(pkt.Header.Sequence, p.lastSeq[playerID])
	if !stale {
		p.lastSeq[playerID] = pkt.Header.Sequence
		p.seqSeen[playerID] = true
	}
	p.mu.Unlock()
	if stale {
		return p.reject(playerID, StepReplayRate, ReasonReplayStaleSeq, p.cfg.Strike.WeightReplay, now, true)
	}
	if !p.bucket(playerID).Allow(now) {
		return p.reject(playerID, StepReplayRate, ReasonRateLimit, p.cfg.Strike.WeightRateFlood, now, false)
	}

	// ---- Step 3: Authoritative Kinematics & OpServerReconcile ----
	// Divergence between the client-predicted position and the authoritative
	// server position must stay within what max-speed movement can cover in
	// one tick (plus jitter margin). Larger jumps indicate teleport cheats.
	tolerance := p.cfg.MaxSpeed*kctx.DT + p.cfg.JitterMargin
	divX := in.PosX - kctx.ServerPosX
	divZ := in.PosZ - kctx.ServerPosZ
	divergence := float32(math.Sqrt(float64(divX*divX + divZ*divZ)))
	if divergence > tolerance {
		return p.reject(playerID, StepKinematics, ReasonTeleportDiverge, p.cfg.Strike.WeightKinematics, now, true)
	}

	return Decision{Accept: true, Step: StepNone}
}

// validateSchema performs step-1 checks on a decoded input payload.
// It returns a reason string and true when the payload is invalid.
func (p *Pipeline) validateSchema(in protocol.InputStatePayload) (string, bool) {
	finite := func(v float32) bool { return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0) }
	if !finite(in.DirX) || !finite(in.DirY) || !finite(in.Yaw) || !finite(in.PosX) || !finite(in.PosZ) {
		return ReasonNaNInf, true
	}
	dirLen := float32(math.Sqrt(float64(in.DirX*in.DirX + in.DirY*in.DirY)))
	if dirLen > p.cfg.MaxDirMagnitude {
		return ReasonDirMagnitude, true
	}
	margin := float32(5.0) // allow slight overshoot beyond walls during knockback
	if in.PosX < p.cfg.ArenaMin-margin || in.PosX > p.cfg.ArenaMax+margin ||
		in.PosZ < p.cfg.ArenaMin-margin || in.PosZ > p.cfg.ArenaMax+margin {
		return ReasonPositionBounds, true
	}
	return "", false
}

// ValidateAction performs step-1 schema checks plus step-3 authoritative
// cooldown/mana gating for a reliable ImportantAction (dash/fire). Denied
// abilities are cancelled server-side; repeated abuse feeds the strike system.
func (p *Pipeline) ValidateAction(playerID uint32, action protocol.ImportantActionPayload, kctx KinematicContext, now time.Time) Decision {
	finite := func(v float32) bool { return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0) }
	if !finite(action.TargetX) || !finite(action.TargetZ) {
		return p.reject(playerID, StepSchema, ReasonNaNInf, p.cfg.Strike.WeightSchema, now, false)
	}
	if action.ActionType != protocol.ActionDash && action.ActionType != protocol.ActionFire {
		return p.reject(playerID, StepSchema, ReasonPayloadSchema, p.cfg.Strike.WeightSchema, now, false)
	}
	allowed := (action.ActionType == protocol.ActionDash && kctx.CanDash) ||
		(action.ActionType == protocol.ActionFire && kctx.CanFire)
	if !allowed {
		// Cooldown/mana denial: cancel the ability, small abuse weight so spam
		// mashing still trends toward a kick but honest mistaps decay away.
		return p.reject(playerID, StepKinematics, ReasonAbilityDenied, p.cfg.Strike.WeightAbilityAbuse, now, false)
	}
	return Decision{Accept: true, Step: StepNone}
}
