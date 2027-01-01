// Package scaler implements the Agones FleetAutoscaleReview webhook contract
// using a sliding-window allocation velocity + positive acceleration predictor
// paired with safety-gated cooldown guardrails against scale-in thrashing.
package scaler

import (
	"math"
	"sync"
	"time"
)

// FleetStatus mirrors the subset of agones.dev/v1 FleetStatus sent in webhooks.
type FleetStatus struct {
	Replicas          int32 `json:"replicas"`
	ReadyReplicas     int32 `json:"readyReplicas"`
	ReservedReplicas  int32 `json:"reservedReplicas"`
	AllocatedReplicas int32 `json:"allocatedReplicas"`
}

// FleetAutoscaleRequest mirrors autoscaling.agones.dev/v1 FleetAutoscaleRequest.
type FleetAutoscaleRequest struct {
	UID       string      `json:"uid"`
	Name      string      `json:"name"`
	Namespace string      `json:"namespace"`
	Status    FleetStatus `json:"status"`
}

// FleetAutoscaleResponse mirrors autoscaling.agones.dev/v1 FleetAutoscaleResponse.
type FleetAutoscaleResponse struct {
	UID      string `json:"uid"`
	Scale    bool   `json:"scale"`
	Replicas int32  `json:"replicas"`
}

// FleetAutoscaleReview is the outer HTTP JSON envelope exchanged with Agones.
type FleetAutoscaleReview struct {
	Request  *FleetAutoscaleRequest  `json:"request"`
	Response *FleetAutoscaleResponse `json:"response"`
}

// Config controls the predictive sliding-window buffer and cooldown guardrails.
type Config struct {
	Window          time.Duration
	ColdStart       time.Duration
	MinBuffer       int32
	MaxBuffer       int32
	MinReplicas     int32
	MaxReplicas     int32
	Alpha           float64 // velocity weight
	Beta            float64 // positive acceleration weight
	ScaleInCooldown time.Duration
}

// DefaultConfig returns tuned defaults for the 6x2v2 multi-room Fleet (2 -> 6 Pods for 120 CCU).
func DefaultConfig() Config {
	return Config{
		Window:          90 * time.Second,
		ColdStart:       20 * time.Second,
		MinBuffer:       1,
		MaxBuffer:       4,
		MinReplicas:     2,
		MaxReplicas:     6,
		Alpha:           1.2,
		Beta:            0.5,
		ScaleInCooldown: 75 * time.Second,
	}
}

type sample struct {
	ts        time.Time
	allocated int32
}

// SlotsToAllocatedPods converts allocated player slots into the number of
// partially or fully occupied game-server Pods. Each 2v2 room consumes
// playersPerRoom slots and every Pod hosts up to roomsPerPod concurrent rooms.
// Invalid or empty inputs conservatively map to zero Pods.
func SlotsToAllocatedPods(slots, playersPerRoom, roomsPerPod int) int {
	if slots <= 0 || playersPerRoom <= 0 || roomsPerPod <= 0 {
		return 0
	}
	rooms := (slots + playersPerRoom - 1) / playersPerRoom
	return (rooms + roomsPerPod - 1) / roomsPerPod
}

// Predictor computes desired Fleet replicas from historical allocation snapshots.
type Predictor struct {
	cfg             Config
	mu              sync.Mutex
	samples         []sample
	lastVelocity    float64
	lastScaleChange time.Time
	lastTarget      int32
}

// NewPredictor creates a Predictor initialized with cfg.
func NewPredictor(cfg Config) *Predictor {
	return &Predictor{cfg: cfg}
}

// Evaluate processes a FleetAutoscaleReview request and returns a safe response
// echoing Request.UID with fast scale-out and cooldown-gated scale-in.
func (p *Predictor) Evaluate(req *FleetAutoscaleRequest, now time.Time) *FleetAutoscaleResponse {
	p.mu.Lock()
	defer p.mu.Unlock()

	var previousTS time.Time
	if len(p.samples) > 0 {
		previousTS = p.samples[len(p.samples)-1].ts
	}
	// The new sample is appended after previousTS is captured so acceleration
	// can use the actual interval between consecutive Evaluate calls.
	p.samples = append(p.samples, sample{ts: now, allocated: req.Status.AllocatedReplicas})
	cutoff := now.Add(-p.cfg.Window)
	keep := 0
	for keep < len(p.samples) && p.samples[keep].ts.Before(cutoff) {
		keep++
	}
	if keep > 0 {
		p.samples = p.samples[keep:]
	}

	var velocity, accel float64
	if len(p.samples) >= 2 {
		first := p.samples[0]
		last := p.samples[len(p.samples)-1]
		dt := last.ts.Sub(first.ts).Seconds()
		if dt > 0 {
			velocity = float64(last.allocated-first.allocated) / dt
		}
	}
	// Acceleration is the change in velocity between consecutive evaluations
	// divided by dt_step (time since the previous Evaluate), not by the whole
	// sliding window. Dividing by the 90s window severely distorts Flash Crowd.
	if !previousTS.IsZero() {
		dtStep := now.Sub(previousTS).Seconds()
		if dtStep > 0 {
			accel = (velocity - p.lastVelocity) / dtStep
			p.lastVelocity = velocity
		}
	}

	posV := math.Max(velocity, 0)
	posA := math.Max(accel, 0)
	rawBuf := float64(p.cfg.MinBuffer) + p.cfg.Alpha*posV*p.cfg.ColdStart.Seconds() + p.cfg.Beta*posA
	buf := clampInt32(int32(math.Ceil(rawBuf)), p.cfg.MinBuffer, p.cfg.MaxBuffer)

	desired := req.Status.AllocatedReplicas + buf
	// Safety floor: never drop below Allocated + B_min or MinReplicas.
	floor := req.Status.AllocatedReplicas + p.cfg.MinBuffer
	if floor < p.cfg.MinReplicas {
		floor = p.cfg.MinReplicas
	}
	desired = clampInt32(desired, floor, p.cfg.MaxReplicas)

	current := req.Status.Replicas
	if p.lastTarget == 0 {
		p.lastTarget = current
	}

	// Fast scale-out; cooldown-gated scale-in to prevent thrashing.
	if desired > current {
		p.lastScaleChange = now
		p.lastTarget = desired
		return &FleetAutoscaleResponse{UID: req.UID, Scale: true, Replicas: desired}
	}
	if desired < current {
		if !p.lastScaleChange.IsZero() && now.Sub(p.lastScaleChange) < p.cfg.ScaleInCooldown {
			return &FleetAutoscaleResponse{UID: req.UID, Scale: false, Replicas: current}
		}
		p.lastScaleChange = now
		p.lastTarget = desired
		return &FleetAutoscaleResponse{UID: req.UID, Scale: true, Replicas: desired}
	}
	return &FleetAutoscaleResponse{UID: req.UID, Scale: false, Replicas: current}
}

func clampInt32(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
