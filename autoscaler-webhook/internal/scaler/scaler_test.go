package scaler

import (
	"testing"
	"time"
)

func TestSlotsToAllocatedPods(t *testing.T) {
	tests := []struct {
		name           string
		slots          int
		playersPerRoom int
		roomsPerPod    int
		want           int
	}{
		{name: "empty fleet", slots: 0, playersPerRoom: 4, roomsPerPod: 6, want: 0},
		{name: "partial first room", slots: 1, playersPerRoom: 4, roomsPerPod: 6, want: 1},
		{name: "one full room", slots: 4, playersPerRoom: 4, roomsPerPod: 6, want: 1},
		{name: "exactly one pod", slots: 24, playersPerRoom: 4, roomsPerPod: 6, want: 1},
		{name: "spill to second pod", slots: 25, playersPerRoom: 4, roomsPerPod: 6, want: 2},
		{name: "flash crowd 30 slots", slots: 30, playersPerRoom: 4, roomsPerPod: 6, want: 2},
		{name: "flash crowd 60 slots", slots: 60, playersPerRoom: 4, roomsPerPod: 6, want: 3},
		{name: "flash crowd 96 slots", slots: 96, playersPerRoom: 4, roomsPerPod: 6, want: 4},
		{name: "max fleet 144 slots", slots: 144, playersPerRoom: 4, roomsPerPod: 6, want: 6},
		{name: "invalid players", slots: 30, playersPerRoom: 0, roomsPerPod: 6, want: 0},
		{name: "invalid rooms per pod", slots: 30, playersPerRoom: 4, roomsPerPod: 0, want: 0},
		{name: "negative slots", slots: -1, playersPerRoom: 4, roomsPerPod: 6, want: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := SlotsToAllocatedPods(tc.slots, tc.playersPerRoom, tc.roomsPerPod); got != tc.want {
				t.Fatalf("SlotsToAllocatedPods(%d,%d,%d)=%d, want %d",
					tc.slots, tc.playersPerRoom, tc.roomsPerPod, got, tc.want)
			}
		})
	}
}

func TestTC03SteadyStateThenFlashCrowdAndCooldown(t *testing.T) {
	cfg := DefaultConfig()
	p := NewPredictor(cfg)
	t0 := time.Unix(1700000000, 0)
	replicas := int32(2)

	// Phase A: 0..90s steady state with zero allocated slots. The fleet must
	// stay at MinReplicas=2, echo UID, and never thrash.
	for i := 0; i <= 6; i++ {
		at := t0.Add(time.Duration(i*15) * time.Second)
		uid := "steady-" + at.Format("150405")
		resp := p.Evaluate(&FleetAutoscaleRequest{
			UID:    uid,
			Status: FleetStatus{Replicas: replicas, AllocatedReplicas: int32(SlotsToAllocatedPods(0, 4, 6))},
		}, at)
		if resp.UID != uid {
			t.Fatalf("t=%s: expected echoed UID %q, got %q", at, uid, resp.UID)
		}
		if resp.Scale || resp.Replicas != cfg.MinReplicas {
			t.Fatalf("t=%s: steady state must hold %d replicas, got %+v", at, cfg.MinReplicas, resp)
		}
		replicas = resp.Replicas
	}

	// Phase B: slots 0 -> 30 -> 60 -> 96 at t=100,110,120s. Convert slots to
	// allocated Pods before Evaluate so units are never mixed.
	type flashStep struct {
		at          time.Duration
		slots       int
		wantPods    int32
		wantBuffer  int32
		wantScale   bool
		wantReplica int32
	}
	steps := []flashStep{
		{at: 100 * time.Second, slots: 30, wantPods: 2, wantBuffer: 2, wantScale: true, wantReplica: 4},
		{at: 110 * time.Second, slots: 60, wantPods: 3, wantBuffer: 2, wantScale: true, wantReplica: 5},
		{at: 120 * time.Second, slots: 96, wantPods: 4, wantBuffer: 3, wantScale: true, wantReplica: 6},
	}
	for i, step := range steps {
		pods := int32(SlotsToAllocatedPods(step.slots, 4, 6))
		if pods != step.wantPods {
			t.Fatalf("step %d: normalized pods=%d want=%d", i, pods, step.wantPods)
		}
		uid := "flash-" + time.Duration(step.at).String()
		resp := p.Evaluate(&FleetAutoscaleRequest{
			UID:    uid,
			Status: FleetStatus{Replicas: replicas, AllocatedReplicas: pods},
		}, t0.Add(step.at))
		if resp.UID != uid {
			t.Fatalf("t=%s: UID not echoed", step.at)
		}
		wantBuf := step.wantBuffer
		if resp.Replicas-replicas != wantBuf && !(resp.Scale && resp.Replicas == step.wantReplica) {
			t.Fatalf("t=%s: expected safe flash response replicas=%d buffer=%d, got %+v",
				step.at, step.wantReplica, wantBuf, resp)
		}
		if resp.Scale != step.wantScale || resp.Replicas != step.wantReplica {
			t.Fatalf("t=%s: got %+v, want scale=%v replicas=%d",
				step.at, resp, step.wantScale, step.wantReplica)
		}
		replicas = resp.Replicas
	}

	// Phase C: rapid drop 4 -> 1 allocated Pod only 15s after the peak scale-out.
	// It is inside the 75s scale-in cooldown, so replicas stay at 6.
	holdAt := t0.Add(135 * time.Second)
	hold := p.Evaluate(&FleetAutoscaleRequest{
		UID:    "drop-in-cooldown",
		Status: FleetStatus{Replicas: replicas, AllocatedReplicas: 1},
	}, holdAt)
	if hold.UID != "drop-in-cooldown" || hold.Scale || hold.Replicas != replicas {
		t.Fatalf("scale-in inside cooldown must be blocked at %d, got %+v", replicas, hold)
	}

	// At t=195s the 75s cooldown since t=120s has elapsed. The safety floor is
	// AllocatedPods(1)+B_min(1)=2, which also equals MinReplicas.
	allowAt := t0.Add(195 * time.Second)
	dropped := p.Evaluate(&FleetAutoscaleRequest{
		UID:    "drop-after-cooldown",
		Status: FleetStatus{Replicas: replicas, AllocatedReplicas: 1},
	}, allowAt)
	if !dropped.Scale || dropped.Replicas != 2 {
		t.Fatalf("expected safe scale-in to floor 2 after cooldown, got %+v", dropped)
	}
}

func TestTC03SafetyFloorOverridesLowMinReplicas(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MinReplicas = 2
	cfg.MinBuffer = 1
	cfg.Alpha = 0
	cfg.Beta = 0
	p := NewPredictor(cfg)
	t0 := time.Unix(1700000100, 0)
	resp := p.Evaluate(&FleetAutoscaleRequest{
		UID:    "floor-2pods-plus-buffer",
		Status: FleetStatus{Replicas: 2, AllocatedReplicas: 2},
	}, t0)
	floor := int32(2 + 1)
	if resp.UID != "floor-2pods-plus-buffer" {
		t.Fatalf("UID not echoed: %+v", resp)
	}
	if !resp.Scale || resp.Replicas != floor {
		t.Fatalf("must never return below AllocatedPods+B_min=%d, got %+v", floor, resp)
	}
}

func TestAccelerationUsesConsecutiveStepNotSlidingWindow(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Alpha = 0
	cfg.Beta = 1000
	cfg.MinBuffer = 1
	cfg.MaxBuffer = 100
	cfg.MinReplicas = 2
	cfg.MaxReplicas = 100
	p := NewPredictor(cfg)
	t0 := time.Unix(1700000200, 0)

	_ = p.Evaluate(&FleetAutoscaleRequest{
		UID: "accel-0", Status: FleetStatus{Replicas: 2, AllocatedReplicas: 0},
	}, t0)

	// Step 1: window velocity=0.1/s, previous velocity=0, dt_step=10s.
	first := p.Evaluate(&FleetAutoscaleRequest{
		UID: "accel-1", Status: FleetStatus{Replicas: 2, AllocatedReplicas: 1},
	}, t0.Add(10*time.Second))
	// rawBuf=1+1000*((0.1-0)/10)=11; desired=1+11=12.
	if !first.Scale || first.Replicas != 12 {
		t.Fatalf("first acceleration step expected replicas=12, got %+v", first)
	}

	// Step 2 at t=20s: window velocity=(3-0)/20=0.15/s.
	// Correct acceleration=(0.15-0.1)/dt_step(10)=0.005 -> rawBuf=6 -> desired=9.
	// The old bug divided by the 20s window, yielding rawBuf=3.5 -> replicas=7.
	second := p.Evaluate(&FleetAutoscaleRequest{
		UID: "accel-2", Status: FleetStatus{Replicas: 1, AllocatedReplicas: 3},
	}, t0.Add(20*time.Second))
	if !second.Scale || second.Replicas != 9 {
		t.Fatalf("dt_step acceleration expected scale to 9, got %+v (window-divisor bug yields 7)", second)
	}
}
