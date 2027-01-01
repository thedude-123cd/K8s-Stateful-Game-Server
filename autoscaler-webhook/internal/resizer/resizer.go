// Package resizer computes proportional In-Place CPU Vertical Scaling targets
// (Kubernetes v1.35+ GA pods/resize subresource) based on active 2v2 rooms k in [0, 6]:
//
//	CPU_request(k) = 10m + 15m * k
//	CPU_limit(k)   = 40m + 35m * k
//
// Pre-Warm scale-up happens immediately on allocation; scale-down is gated by a cooldown.
package resizer

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

const (
	MaxRoomsPerPod = 6
	BaseReqMCPU    = 10
	StepReqMCPU    = 15
	BaseLimMCPU    = 40
	StepLimMCPU    = 35
	// ResizeSubresource is the Kubernetes v1.35+ subresource for in-place resize.
	ResizeSubresource = "resize"
)

// Target holds computed millicore CPU request & limit values for a container.
type Target struct {
	ActiveRooms int
	RequestMCPU int
	LimitMCPU   int
}

// ComputeTarget returns the proportional CPU target clamped to k in [0, MaxRoomsPerPod].
func ComputeTarget(activeRooms int) Target {
	k := activeRooms
	if k < 0 {
		k = 0
	}
	if k > MaxRoomsPerPod {
		k = MaxRoomsPerPod
	}
	return Target{
		ActiveRooms: k,
		RequestMCPU: BaseReqMCPU + StepReqMCPU*k,
		LimitMCPU:   BaseLimMCPU + StepLimMCPU*k,
	}
}

// BuildResizePatch emits the StrategicMergePatch JSON payload for the pods/resize subresource.
func BuildResizePatch(containerName string, t Target) ([]byte, error) {
	patch := map[string]any{
		"spec": map[string]any{
			"containers": []map[string]any{
				{
					"name": containerName,
					"resources": map[string]any{
						"requests": map[string]string{
							"cpu": fmt.Sprintf("%dm", t.RequestMCPU),
						},
						"limits": map[string]string{
							"cpu": fmt.Sprintf("%dm", t.LimitMCPU),
						},
					},
				},
			},
		},
	}
	return json.Marshal(patch)
}

type podState struct {
	desired      Target
	lastTarget   Target
	lastChange   time.Time
	completeWith Target
}

// PodResizeObservation mirrors the Kubelet-observed state used to avoid
// overlapping patches and to prove that an in-place resize actually completed.
type PodResizeObservation struct {
	AllocatedReqMCPU int
	AllocatedLimMCPU int
	ResizeInProgress bool
	ResizePending    bool
}

// ResizeDecision reports the target, whether a new pods/resize patch should be
// sent now, and whether Kubelet has applied the exact desired CPU allocation.
type ResizeDecision struct {
	Target      Target
	ShouldPatch bool
	Complete    bool
	Reason      string
}

// Controller tracks per-Pod resize cooldowns to avoid spamming kube-apiserver.
type Controller struct {
	ScaleDownCooldown time.Duration
	mu                sync.Mutex
	pods              map[string]podState
}

// NewController creates a resize controller with the given scale-down cooldown.
func NewController(cooldown time.Duration) *Controller {
	return &Controller{
		ScaleDownCooldown: cooldown,
		pods:              make(map[string]podState),
	}
}

// Reconcile compares the desired proportional CPU target with Kubelet's
// observation. It never overlaps a resize already in progress/pending, never
// declares completion without Allocated == Desired, and gates only scale-down
// behind the configured cooldown. Scale-up/Pre-Warm remains immediate.
func (c *Controller) Reconcile(podName string, activeRooms int, now time.Time, obs PodResizeObservation) ResizeDecision {
	want := ComputeTarget(activeRooms)
	c.mu.Lock()
	defer c.mu.Unlock()

	st, seen := c.pods[podName]
	if obs.ResizeInProgress || obs.ResizePending {
		st.desired = want
		st.completeWith = Target{}
		c.pods[podName] = st
		reason := "resize_in_progress"
		if !obs.ResizeInProgress && obs.ResizePending {
			reason = "resize_pending"
		}
		return ResizeDecision{Target: want, Reason: reason}
	}

	actualMatches := obs.AllocatedReqMCPU == want.RequestMCPU &&
		obs.AllocatedLimMCPU == want.LimitMCPU
	if actualMatches {
		st.desired = want
		st.lastTarget = want
		st.completeWith = want
		c.pods[podName] = st
		return ResizeDecision{Target: want, Complete: true, Reason: "allocated_matches_desired"}
	}

	st.completeWith = Target{}
	if seen && want == st.lastTarget {
		st.desired = want
		c.pods[podName] = st
		return ResizeDecision{Target: want, Reason: "awaiting_kubelet"}
	}

	if seen && !st.lastChange.IsZero() &&
		want.RequestMCPU < st.lastTarget.RequestMCPU &&
		now.Sub(st.lastChange) < c.ScaleDownCooldown {
		st.desired = want
		c.pods[podName] = st
		return ResizeDecision{Target: want, Reason: "scale_down_cooldown"}
	}

	reason := "prewarm_or_scale_up"
	if seen && want.RequestMCPU < st.lastTarget.RequestMCPU {
		reason = "scale_down_after_cooldown"
	} else if !seen {
		reason = "initial_target"
	}
	st.desired = want
	st.lastTarget = want
	st.lastChange = now
	c.pods[podName] = st
	return ResizeDecision{Target: want, ShouldPatch: true, Reason: reason}
}

// DecideWithObservation preserves the historical (Target, patchNow) helper
// while exposing in-progress/pending guardrails to callers.
func (c *Controller) DecideWithObservation(podName string, activeRooms int, now time.Time, obs PodResizeObservation) (Target, bool) {
	d := c.Reconcile(podName, activeRooms, now, obs)
	return d.Target, d.ShouldPatch
}

// Decide is the legacy no-observation wrapper retained for existing callers.
// New controller code should use Reconcile to prove completion from Kubelet state.
func (c *Controller) Decide(podName string, activeRooms int, now time.Time) (Target, bool) {
	return c.DecideWithObservation(podName, activeRooms, now, PodResizeObservation{})
}
