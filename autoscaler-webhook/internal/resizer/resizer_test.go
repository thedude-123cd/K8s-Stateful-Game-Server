package resizer

import (
	"strings"
	"testing"
	"time"
)

func TestTC04ComputeTargetAllRooms(t *testing.T) {
	tests := []struct {
		k       int
		wantReq int
		wantLim int
	}{
		{k: 0, wantReq: 10, wantLim: 40},
		{k: 1, wantReq: 25, wantLim: 75},
		{k: 2, wantReq: 40, wantLim: 110},
		{k: 3, wantReq: 55, wantLim: 145},
		{k: 4, wantReq: 70, wantLim: 180},
		{k: 5, wantReq: 85, wantLim: 215},
		{k: 6, wantReq: 100, wantLim: 250},
	}
	for _, tc := range tests {
		got := ComputeTarget(tc.k)
		if got.ActiveRooms != tc.k || got.RequestMCPU != tc.wantReq || got.LimitMCPU != tc.wantLim {
			t.Fatalf("k=%d: got %+v, want req=%dm lim=%dm", tc.k, got, tc.wantReq, tc.wantLim)
		}
	}
}

func TestTC04PrewarmFromZeroToMultipleRoomsIsImmediate(t *testing.T) {
	c := NewController(45 * time.Second)
	t0 := time.Unix(1700001000, 0)
	if initial, ok := c.Decide("pod-a", 0, t0); !ok || initial.RequestMCPU != 10 || initial.LimitMCPU != 40 {
		t.Fatalf("initial k=0 patch expected 10m/40m, got %+v ok=%v", initial, ok)
	}
	decision := c.Reconcile("pod-a", 2, t0.Add(time.Second), PodResizeObservation{
		AllocatedReqMCPU: 10,
		AllocatedLimMCPU: 40,
	})
	if !decision.ShouldPatch || decision.Complete {
		t.Fatalf("0->2 rooms must Pre-Warm immediately, got %+v", decision)
	}
	if decision.Target.RequestMCPU != 40 || decision.Target.LimitMCPU != 110 {
		t.Fatalf("k=2 target expected 40m/110m, got %+v", decision.Target)
	}
}

func TestTC04ReconcileBlocksOverlappingPatchAndRequiresActualCompletion(t *testing.T) {
	c := NewController(45 * time.Second)
	t0 := time.Unix(1700002000, 0)

	initial := c.Reconcile("pod-b", 0, t0, PodResizeObservation{
		AllocatedReqMCPU: 0,
		AllocatedLimMCPU: 0,
	})
	if !initial.ShouldPatch || initial.Target.RequestMCPU != 10 || initial.Target.LimitMCPU != 40 {
		t.Fatalf("initial k=0 patch expected 10m/40m, got %+v", initial)
	}

	// A new k=4 target arrives while Kubelet reports the original resize in
	// progress. The controller must not overlap another pods/resize patch.
	inProgress := c.Reconcile("pod-b", 4, t0.Add(time.Second), PodResizeObservation{
		AllocatedReqMCPU: 10,
		AllocatedLimMCPU: 40,
		ResizeInProgress: true,
	})
	if inProgress.ShouldPatch || inProgress.Complete || inProgress.Reason != "resize_in_progress" {
		t.Fatalf("must block patch during ResizeInProgress, got %+v", inProgress)
	}

	// ResizePending is also non-terminal and must not be overwritten.
	pending := c.Reconcile("pod-b", 4, t0.Add(2*time.Second), PodResizeObservation{
		AllocatedReqMCPU: 10,
		AllocatedLimMCPU: 40,
		ResizePending:    true,
	})
	if pending.ShouldPatch || pending.Complete || pending.Reason != "resize_pending" {
		t.Fatalf("must block patch while ResizePending, got %+v", pending)
	}

	// Flags cleared: k=4 is still above the last applied k=0 target, so the
	// deferred Pre-Warm patch is issued now.
	issued := c.Reconcile("pod-b", 4, t0.Add(3*time.Second), PodResizeObservation{
		AllocatedReqMCPU: 10,
		AllocatedLimMCPU: 40,
	})
	if !issued.ShouldPatch || issued.Target.RequestMCPU != 70 || issued.Target.LimitMCPU != 180 {
		t.Fatalf("expected deferred k=4 patch 70m/180m, got %+v", issued)
	}

	// Kubelet still reports k=3 allocation. This is not completion even though
	// a patch was already sent.
	partial := c.Reconcile("pod-b", 4, t0.Add(4*time.Second), PodResizeObservation{
		AllocatedReqMCPU: 55,
		AllocatedLimMCPU: 145,
	})
	if partial.ShouldPatch || partial.Complete || partial.Reason != "awaiting_kubelet" {
		t.Fatalf("partial actual allocation must not be marked complete, got %+v", partial)
	}

	// Request matches but limit does not: still not complete.
	limitMismatch := c.Reconcile("pod-b", 4, t0.Add(5*time.Second), PodResizeObservation{
		AllocatedReqMCPU: 70,
		AllocatedLimMCPU: 215,
	})
	if limitMismatch.Complete {
		t.Fatalf("request-only match must not complete resize: %+v", limitMismatch)
	}

	complete := c.Reconcile("pod-b", 4, t0.Add(6*time.Second), PodResizeObservation{
		AllocatedReqMCPU: 70,
		AllocatedLimMCPU: 180,
	})
	if complete.ShouldPatch || !complete.Complete || complete.Reason != "allocated_matches_desired" {
		t.Fatalf("Allocated==Desired must mark complete without another patch, got %+v", complete)
	}
}

func TestTC04ScaleDownCooldownUsesLastResizeChange(t *testing.T) {
	c := NewController(45 * time.Second)
	t0 := time.Unix(1700003000, 0)

	got, ok := c.Decide("pod-c", 6, t0)
	if !ok || got.RequestMCPU != 100 || got.LimitMCPU != 250 {
		t.Fatalf("initial k=6 patch expected 100m/250m, got %+v ok=%v", got, ok)
	}

	// 20s after scale-up, k drops to 1 while Kubelet still reports k=6 values.
	held := c.Reconcile("pod-c", 1, t0.Add(20*time.Second), PodResizeObservation{
		AllocatedReqMCPU: 100,
		AllocatedLimMCPU: 250,
	})
	if held.ShouldPatch || held.Complete || held.Reason != "scale_down_cooldown" {
		t.Fatalf("scale-down inside cooldown must be blocked, got %+v", held)
	}
	if held.Target.RequestMCPU != 25 || held.Target.LimitMCPU != 75 {
		t.Fatalf("held decision should still report desired k=1 target, got %+v", held.Target)
	}

	// At exactly 45s the cooldown has elapsed and the scale-down patch is safe.
	allowed := c.Reconcile("pod-c", 1, t0.Add(45*time.Second), PodResizeObservation{
		AllocatedReqMCPU: 100,
		AllocatedLimMCPU: 250,
	})
	if !allowed.ShouldPatch || allowed.Complete || allowed.Reason != "scale_down_after_cooldown" {
		t.Fatalf("expected scale-down after cooldown, got %+v", allowed)
	}
	if allowed.Target.RequestMCPU != 25 || allowed.Target.LimitMCPU != 75 {
		t.Fatalf("k=1 target expected 25m/75m, got %+v", allowed.Target)
	}
}

func TestTC04PatchRemainsStrategicResizeShape(t *testing.T) {
	if ResizeSubresource != "resize" {
		t.Fatalf("Kubernetes resize subresource changed: %q", ResizeSubresource)
	}
	patch, err := BuildResizePatch("gameserver", ComputeTarget(6))
	if err != nil {
		t.Fatal(err)
	}
	text := string(patch)
	for _, want := range []string{`"name":"gameserver"`, `"cpu":"100m"`, `"cpu":"250m"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("patch missing %s: %s", want, text)
		}
	}
}
