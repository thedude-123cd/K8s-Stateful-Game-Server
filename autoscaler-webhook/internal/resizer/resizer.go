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
	lastTarget  Target
	lastScaleUp time.Time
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

// Decide evaluates whether a Pod should be resized in-place right now.
// Scale-up (including Pre-Warm from k=0 -> k>=1) applies immediately; scale-down waits for cooldown.
func (c *Controller) Decide(podName string, activeRooms int, now time.Time) (Target, bool) {
	want := ComputeTarget(activeRooms)
	c.mu.Lock()
	defer c.mu.Unlock()

	st, seen := c.pods[podName]
	if !seen {
		c.pods[podName] = podState{lastTarget: want, lastScaleUp: now}
		return want, true
	}
	if want.RequestMCPU == st.lastTarget.RequestMCPU {
		return st.lastTarget, false
	}
	if want.RequestMCPU > st.lastTarget.RequestMCPU {
		// Immediate Pre-Warm scale-up.
		c.pods[podName] = podState{lastTarget: want, lastScaleUp: now}
		return want, true
	}
	// Scale-down requires cooldown elapsed since last scale-up.
	if now.Sub(st.lastScaleUp) < c.ScaleDownCooldown {
		return st.lastTarget, false
	}
	c.pods[podName] = podState{lastTarget: want, lastScaleUp: st.lastScaleUp}
	return want, true
}
