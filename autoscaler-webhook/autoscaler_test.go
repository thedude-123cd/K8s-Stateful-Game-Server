package autoscaler_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stateful-gameserver-k8s/autoscaler-webhook/internal/resizer"
	"github.com/stateful-gameserver-k8s/autoscaler-webhook/internal/scaler"
)

func TestSteadyStateEchoUIDAndNoThrashing(t *testing.T) {
	p := scaler.NewPredictor(scaler.DefaultConfig())
	t0 := time.Unix(1700000000, 0)

	resp := p.Evaluate(&scaler.FleetAutoscaleRequest{
		UID:    "uid-steady-1",
		Status: scaler.FleetStatus{Replicas: 2, ReadyReplicas: 1, AllocatedReplicas: 1},
	}, t0)
	if resp.UID != "uid-steady-1" {
		t.Fatalf("expected echoed UID, got %q", resp.UID)
	}
	if resp.Scale || resp.Replicas != 2 {
		t.Fatalf("expected steady hold at 2, got %+v", resp)
	}
}

func TestFlashCrowdScaleOutAndCooldownGate(t *testing.T) {
	cfg := scaler.DefaultConfig()
	p := scaler.NewPredictor(cfg)
	t0 := time.Unix(1700000100, 0)

	// Baseline
	_ = p.Evaluate(&scaler.FleetAutoscaleRequest{
		UID:    "u1",
		Status: scaler.FleetStatus{Replicas: 2, AllocatedReplicas: 1},
	}, t0)

	// Flash crowd: 1 -> 4 allocated in 15s (fast scale-out must trigger immediately)
	respOut := p.Evaluate(&scaler.FleetAutoscaleRequest{
		UID:    "u2",
		Status: scaler.FleetStatus{Replicas: 2, AllocatedReplicas: 4},
	}, t0.Add(15*time.Second))
	if !respOut.Scale || respOut.Replicas <= 4 || respOut.Replicas > cfg.MaxReplicas {
		t.Fatalf("expected predictive scale-out between 5 and %d, got %+v", cfg.MaxReplicas, respOut)
	}

	// Sudden drop right after (20s later) must be blocked by 75s scale-in cooldown
	respHold := p.Evaluate(&scaler.FleetAutoscaleRequest{
		UID:    "u3",
		Status: scaler.FleetStatus{Replicas: respOut.Replicas, AllocatedReplicas: 1},
	}, t0.Add(35*time.Second))
	if respHold.Scale {
		t.Fatalf("expected scale-in suppressed during cooldown, got %+v", respHold)
	}

	// After cooldown elapses (95s total), scale-in proceeds safely respecting floor
	respIn := p.Evaluate(&scaler.FleetAutoscaleRequest{
		UID:    "u4",
		Status: scaler.FleetStatus{Replicas: respOut.Replicas, AllocatedReplicas: 1},
	}, t0.Add(95*time.Second))
	if !respIn.Scale || respIn.Replicas < cfg.MinReplicas {
		t.Fatalf("expected safe scale-in >= %d, got %+v", cfg.MinReplicas, respIn)
	}
}

func TestProportionalInPlaceResizeAndCooldown(t *testing.T) {
	c := resizer.NewController(45 * time.Second)
	t0 := time.Unix(1700001000, 0)

	// k=0 hibernation tier
	tgt, ok := c.Decide("gs-pod-1", 0, t0)
	if !ok || tgt.RequestMCPU != 10 || tgt.LimitMCPU != 40 {
		t.Fatalf("expected k=0 -> 10m/40m, got %+v ok=%v", tgt, ok)
	}

	// k=4 immediate Pre-Warm scale-up: 10+60=70m, 40+140=180m
	tgt, ok = c.Decide("gs-pod-1", 4, t0.Add(2*time.Second))
	if !ok || tgt.RequestMCPU != 70 || tgt.LimitMCPU != 180 {
		t.Fatalf("expected k=4 -> 70m/180m, got %+v ok=%v", tgt, ok)
	}

	// Verify exact K8s pods/resize StrategicMergePatch JSON
	patch, err := resizer.BuildResizePatch("gameserver", tgt)
	if err != nil {
		t.Fatalf("BuildResizePatch: %v", err)
	}
	if !strings.Contains(string(patch), `"70m"`) || !strings.Contains(string(patch), `"180m"`) {
		t.Fatalf("unexpected patch JSON: %s", string(patch))
	}
	var parsed map[string]any
	if err := json.Unmarshal(patch, &parsed); err != nil {
		t.Fatalf("invalid patch JSON: %v", err)
	}

	// Scale down 10s later -> held by 45s cooldown
	if _, ok := c.Decide("gs-pod-1", 1, t0.Add(12*time.Second)); ok {
		t.Fatalf("expected scale-down suppressed by cooldown")
	}
	// Scale down after cooldown -> 10+15=25m, 40+35=75m
	tgt, ok = c.Decide("gs-pod-1", 1, t0.Add(50*time.Second))
	if !ok || tgt.RequestMCPU != 25 || tgt.LimitMCPU != 75 {
		t.Fatalf("expected k=1 -> 25m/75m after cooldown, got %+v ok=%v", tgt, ok)
	}
}
