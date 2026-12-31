package anticheat

import (
	"math"
	"testing"
	"time"

	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/protocol"
)

var testNow = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

func testConfig() PipelineConfig {
	cfg := DefaultPipelineConfig()
	return cfg
}

func makeInput(seq uint16, posX, posZ float32) (*protocol.Packet, protocol.InputStatePayload) {
	in := protocol.InputStatePayload{ClientTick: uint32(seq), DirX: 1, DirY: 0, Yaw: 90, PosX: posX, PosZ: posZ}
	var payload [protocol.InputStateSize]byte
	_ = in.Marshal(payload[:])
	h := protocol.NewHeader(protocol.MsgInputState, false, seq, 0, 0, 0, 0)
	pkt := protocol.Packet{Header: h, Payload: payload[:]}
	return &pkt, in
}

func okKctx() KinematicContext {
	return KinematicContext{ServerPosX: 0, ServerPosZ: 0, DT: 0.05, CanDash: true, CanFire: true}
}

func TestStep1RejectsNaNInf(t *testing.T) {
	p := NewPipeline(testConfig())
	pkt, in := makeInput(1, 0, 0)
	in.DirX = float32(math.NaN())
	d := p.ProcessInput(1, pkt, in, okKctx(), testNow)
	if d.Accept || d.Step != StepSchema || d.Reason != ReasonNaNInf {
		t.Fatalf("expected NaN schema rejection, got %+v", d)
	}
	// Inf variant.
	pkt2, in2 := makeInput(2, 0, 0)
	in2.PosZ = float32(math.Inf(1))
	d2 := p.ProcessInput(1, pkt2, in2, okKctx(), testNow)
	if d2.Accept || d2.Reason != ReasonNaNInf {
		t.Fatalf("expected Inf rejection, got %+v", d2)
	}
}

func TestStep1RejectsDirMagnitudeAndBounds(t *testing.T) {
	p := NewPipeline(testConfig())
	pkt, in := makeInput(1, 0, 0)
	in.DirX = 10 // way beyond normalized direction
	d := p.ProcessInput(1, pkt, in, okKctx(), testNow)
	if d.Accept || d.Reason != ReasonDirMagnitude {
		t.Fatalf("expected dir magnitude rejection, got %+v", d)
	}
	pkt2, in2 := makeInput(2, 0, 0)
	in2.PosX = 500 // outside arena + margin
	d2 := p.ProcessInput(1, pkt2, in2, okKctx(), testNow)
	if d2.Accept || d2.Reason != ReasonPositionBounds {
		t.Fatalf("expected bounds rejection, got %+v", d2)
	}
}

func TestStep2RejectsReplayAndStaleSeq(t *testing.T) {
	p := NewPipeline(testConfig())
	kctx := okKctx()
	pkt1, in1 := makeInput(10, 0, 0)
	if d := p.ProcessInput(7, pkt1, in1, kctx, testNow); !d.Accept {
		t.Fatalf("first packet rejected: %+v", d)
	}
	// Exact replay of the same sequence number.
	pkt2, in2 := makeInput(10, 0, 0)
	d2 := p.ProcessInput(7, pkt2, in2, kctx, testNow)
	if d2.Accept || d2.Reason != ReasonReplayStaleSeq {
		t.Fatalf("expected replay rejection, got %+v", d2)
	}
	if !d2.Reconcile {
		t.Fatal("replay should request reconciliation")
	}
	// Stale (older) sequence.
	pkt3, in3 := makeInput(5, 0, 0)
	d3 := p.ProcessInput(7, pkt3, in3, kctx, testNow)
	if d3.Accept || d3.Reason != ReasonReplayStaleSeq {
		t.Fatalf("expected stale rejection, got %+v", d3)
	}
	// Wrap-around: for a fresh player, seq 1 after seq 65534 is newer.
	pktW1, inW1 := makeInput(65534, 0, 0)
	if d := p.ProcessInput(8, pktW1, inW1, kctx, testNow); !d.Accept {
		t.Fatalf("seq 65534 must be accepted: %+v", d)
	}
	pkt4, in4 := makeInput(1, 0, 0)
	if d := p.ProcessInput(8, pkt4, in4, kctx, testNow); !d.Accept {
		t.Fatalf("wrap-around seq must be accepted: %+v", d)
	}
}

func TestStep2TokenBucketFlood(t *testing.T) {
	cfg := testConfig()
	cfg.RatePerSecond = 10
	cfg.Burst = 10
	// Isolate step-2 behavior: raise the step-5 kick threshold so flood
	// rejections keep their rate_limit reason instead of kick_threshold.
	cfg.Strike.KickThreshold = 10000
	p := NewPipeline(cfg)
	kctx := okKctx()
	rejected := 0
	for seq := uint16(1); seq <= 50; seq++ {
		pkt, in := makeInput(seq, 0, 0)
		d := p.ProcessInput(3, pkt, in, kctx, testNow)
		if !d.Accept {
			rejected++
			if d.Reason != ReasonRateLimit {
				t.Fatalf("unexpected rejection reason: %+v", d)
			}
		}
	}
	if rejected != 40 {
		t.Fatalf("expected 40 flood rejections (burst 10), got %d", rejected)
	}
}

func TestStep3TeleportDivergence(t *testing.T) {
	p := NewPipeline(testConfig())
	kctx := okKctx() // server at (0,0), dt=0.05, max speed 14 => tolerance ~3.2
	pkt, in := makeInput(1, 0, 0)
	if d := p.ProcessInput(1, pkt, in, kctx, testNow); !d.Accept {
		t.Fatalf("honest packet rejected: %+v", d)
	}
	// Teleport 50m in one tick.
	pkt2, in2 := makeInput(2, 50, 0)
	d2 := p.ProcessInput(1, pkt2, in2, kctx, testNow)
	if d2.Accept || d2.Reason != ReasonTeleportDiverge {
		t.Fatalf("expected teleport rejection, got %+v", d2)
	}
	if !d2.Reconcile {
		t.Fatal("teleport must trigger OpServerReconcile")
	}
}

func TestStep3JitterMarginAllowsHonestLag(t *testing.T) {
	// An honest player behind a lossy link lags a few meters; the jitter
	// margin must prevent false-positive reconciles (TN2 metric).
	p := NewPipeline(testConfig())
	kctx := okKctx()
	pkt, in := makeInput(1, 2.5, 1.0) // divergence ~2.69 < tolerance
	if d := p.ProcessInput(1, pkt, in, kctx, testNow); !d.Accept {
		t.Fatalf("honest jittery packet rejected: %+v", d)
	}
}

func TestStep5StrikeDecayPreventsFalsePositiveKick(t *testing.T) {
	ss := NewStrikeSystem(StrikeConfig{
		KickThreshold: 10,
		HalfLife:      30 * time.Second,
		WeightSchema:  3, WeightReplay: 2, WeightRateFlood: 1,
		WeightKinematics: 1.5, WeightAbilityAbuse: 1,
	})
	now := testNow
	// Three schema strikes = 9 points, below threshold.
	for i := 0; i < 3; i++ {
		_, kicked := ss.Add(1, 3, now)
		if kicked {
			t.Fatal("must not kick below threshold")
		}
		now = now.Add(time.Second)
	}
	// ... but 60s of clean network (2 half-lives) decays the score below threshold.
	now = now.Add(60 * time.Second)
	score := ss.Score(1, now)
	if score >= 10 {
		t.Fatalf("score should decay below threshold, got %f", score)
	}
	// One more small strike must NOT kick after decay (anti false-positive).
	_, kicked := ss.Add(1, 1.5, now)
	if kicked {
		t.Fatal("decayed strikes must not cause false-positive kick")
	}
}

func TestStep5KickOnSustainedAbuse(t *testing.T) {
	ss := NewStrikeSystem(DefaultStrikeConfig())
	now := testNow
	kicked := false
	for i := 0; i < 20 && !kicked; i++ {
		_, k := ss.Add(9, 2.0, now) // sustained replay abuse
		kicked = k
		now = now.Add(100 * time.Millisecond)
	}
	if !kicked {
		t.Fatal("sustained abuse must eventually kick")
	}
}

func TestValidateActionCooldownManaGating(t *testing.T) {
	p := NewPipeline(testConfig())
	now := testNow
	dash := protocol.ImportantActionPayload{ActionType: protocol.ActionDash}
	// Allowed when gates open.
	d := p.ValidateAction(1, dash, KinematicContext{CanDash: true, DT: 0.05}, now)
	if !d.Accept {
		t.Fatalf("dash should be allowed: %+v", d)
	}
	// Denied on cooldown/mana: cancelled without kick, abuse weight recorded.
	d2 := p.ValidateAction(1, dash, KinematicContext{CanDash: false, DT: 0.05}, now)
	if d2.Accept || d2.Reason != ReasonAbilityDenied {
		t.Fatalf("expected ability denial, got %+v", d2)
	}
	if d2.Kick {
		t.Fatal("single ability mistap must not kick")
	}
	// Unknown action type rejected at schema step.
	bad := protocol.ImportantActionPayload{ActionType: protocol.ImportantActionType(99)}
	d3 := p.ValidateAction(1, bad, KinematicContext{CanDash: true, DT: 0.05}, now)
	if d3.Accept || d3.Step != StepSchema {
		t.Fatalf("expected schema rejection, got %+v", d3)
	}
	// NaN target rejected.
	nan := protocol.ImportantActionPayload{ActionType: protocol.ActionFire, TargetX: float32(math.NaN())}
	d4 := p.ValidateAction(1, nan, KinematicContext{CanFire: true, DT: 0.05}, now)
	if d4.Accept || d4.Reason != ReasonNaNInf {
		t.Fatalf("expected NaN rejection, got %+v", d4)
	}
}

func TestProcessInputFeedsStrikeSystem(t *testing.T) {
	p := NewPipeline(testConfig())
	kctx := okKctx()
	// Generate several replay rejections; strike score must rise.
	pkt, in := makeInput(10, 0, 0)
	_ = p.ProcessInput(5, pkt, in, kctx, testNow)
	pkt2, in2 := makeInput(10, 0, 0)
	_ = p.ProcessInput(5, pkt2, in2, kctx, testNow)
	score := p.Strikes().Score(5, testNow)
	if score <= 0 {
		t.Fatalf("expected positive strike score, got %f", score)
	}
	// ForgetPlayer resets state.
	p.ForgetPlayer(5)
	if s := p.Strikes().Score(5, testNow); s != 0 {
		t.Fatalf("expected reset score 0, got %f", s)
	}
}
