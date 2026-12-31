// Package metrics implements a minimal, dependency-free Prometheus registry
// (text exposition format 0.0.4) tuned for the NCKH quantitative experiments.
//
// Rationale: keeping the gameserver binary dependency-free preserves offline
// reproducibility (hermetic unit tests, low-resource build environment) and
// avoids pulling the heavy prometheus/client_golang dependency tree into a
// 36Mi-memory-limited Pod. Metric names follow the research spec so Grafana
// dashboards (TN1/TN2/TN3) can query them unchanged.
package metrics

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// Desc identifies a metric: name, help text and label keys.
type Desc struct {
	Name      string
	Help      string
	LabelKeys []string
}

// Labels is a label value tuple matching a Desc's LabelKeys order.
type Labels []string

func (d Desc) validate(labels Labels) error {
	if len(labels) != len(d.LabelKeys) {
		return fmt.Errorf("metrics: label count mismatch for %s: got %d want %d", d.Name, len(labels), len(d.LabelKeys))
	}
	return nil
}

// floatBits atomic helpers: store float64 values in atomic.Uint64 via math.
func addFloat(u *atomic.Uint64, delta float64) {
	for {
		old := u.Load()
		next := math.Float64bits(math.Float64frombits(old) + delta)
		if u.CompareAndSwap(old, next) {
			return
		}
	}
}

func loadFloat(u *atomic.Uint64) float64 { return math.Float64frombits(u.Load()) }

// Counter is a monotonically increasing float64 counter.
type Counter struct {
	desc  Desc
	value atomic.Uint64 // float64 bits
}

// Inc adds delta to the counter.
func (c *Counter) Inc(delta float64) { addFloat(&c.value, delta) }

// Get returns the current counter value.
func (c *Counter) Get() float64 { return loadFloat(&c.value) }

// Gauge is a mutable numeric value.
type Gauge struct {
	desc  Desc
	mu    sync.Mutex
	value float64
}

// Set assigns the gauge value.
func (g *Gauge) Set(v float64) { g.mu.Lock(); g.value = v; g.mu.Unlock() }

// Add applies delta to the gauge.
func (g *Gauge) Add(v float64) { g.mu.Lock(); g.value += v; g.mu.Unlock() }

// Get returns the gauge value.
func (g *Gauge) Get() float64 { g.mu.Lock(); defer g.mu.Unlock(); return g.value }

// Histogram tracks observations into fixed buckets plus sum/count.
type Histogram struct {
	desc    Desc
	buckets []float64 // ascending bucket upper bounds (exclusive), +Inf implied
	counts  []uint64
	sum     atomic.Uint64 // float64 bits
	count   atomic.Uint64
	mu      sync.Mutex
}

// NewHistogram creates a histogram with the given ascending bucket bounds.
func NewHistogram(desc Desc, buckets []float64) *Histogram {
	sorted := append([]float64(nil), buckets...)
	sort.Float64s(sorted)
	return &Histogram{desc: desc, buckets: sorted, counts: make([]uint64, len(sorted))}
}

// Observe records one sample.
func (h *Histogram) Observe(v float64) {
	h.mu.Lock()
	for i, b := range h.buckets {
		if v <= b {
			h.counts[i]++
		}
	}
	h.mu.Unlock()
	h.count.Add(1)
	addFloat(&h.sum, v)
}

// Snapshot returns (bucketCounts, sum, count) for rendering and tests.
func (h *Histogram) Snapshot() (counts []uint64, sum float64, count uint64) {
	h.mu.Lock()
	counts = append([]uint64(nil), h.counts...)
	h.mu.Unlock()
	return counts, loadFloat(&h.sum), h.count.Load()
}

// Buckets exposes the histogram bucket bounds.
func (h *Histogram) Buckets() []float64 { return append([]float64(nil), h.buckets...) }

type series struct {
	desc   Desc
	labels Labels
	ref    any // *Counter | *Gauge | *Histogram
}

// Registry collects metric definitions and per-label-value series.
type Registry struct {
	mu     sync.Mutex
	series map[string]*series
}

// NewRegistry creates an empty registry.
func NewRegistry() *Registry {
	return &Registry{series: make(map[string]*series)}
}

func key(d Desc, labels Labels) string {
	var b strings.Builder
	b.WriteString(d.Name)
	for _, l := range labels {
		b.WriteByte('|')
		b.WriteString(l)
	}
	return b.String()
}

// Counter returns (creating if needed) the counter series for the labels.
func (r *Registry) Counter(d Desc, labels Labels) (*Counter, error) {
	if err := d.validate(labels); err != nil {
		return nil, err
	}
	k := key(d, labels)
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.series[k]; ok {
		return s.ref.(*Counter), nil
	}
	c := &Counter{desc: d}
	r.series[k] = &series{desc: d, labels: labels, ref: c}
	return c, nil
}

// Gauge returns (creating if needed) the gauge series for the labels.
func (r *Registry) Gauge(d Desc, labels Labels) (*Gauge, error) {
	if err := d.validate(labels); err != nil {
		return nil, err
	}
	k := key(d, labels)
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.series[k]; ok {
		return s.ref.(*Gauge), nil
	}
	g := &Gauge{desc: d}
	r.series[k] = &series{desc: d, labels: labels, ref: g}
	return g, nil
}

// Histogram returns (creating if needed) the histogram series for the labels.
func (r *Registry) Histogram(d Desc, labels Labels, buckets []float64) (*Histogram, error) {
	if err := d.validate(labels); err != nil {
		return nil, err
	}
	k := key(d, labels)
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.series[k]; ok {
		return s.ref.(*Histogram), nil
	}
	h := NewHistogram(d, buckets)
	r.series[k] = &series{desc: d, labels: labels, ref: h}
	return h, nil
}

// Render writes the registry in Prometheus text exposition format 0.0.4.
func (r *Registry) Render() string {
	r.mu.Lock()
	keys := make([]string, 0, len(r.series))
	for k := range r.series {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	entries := make([]*series, 0, len(keys))
	for _, k := range keys {
		entries = append(entries, r.series[k])
	}
	r.mu.Unlock()

	var b strings.Builder
	for _, s := range entries {
		switch ref := s.ref.(type) {
		case *Counter:
			fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s counter\n", s.desc.Name, s.desc.Help, s.desc.Name)
			fmt.Fprintf(&b, "%s%s %s\n", s.desc.Name, formatLabels(s.desc.LabelKeys, s.labels), strconv.FormatFloat(ref.Get(), 'g', -1, 64))
		case *Gauge:
			fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s gauge\n", s.desc.Name, s.desc.Help, s.desc.Name)
			fmt.Fprintf(&b, "%s%s %s\n", s.desc.Name, formatLabels(s.desc.LabelKeys, s.labels), strconv.FormatFloat(ref.Get(), 'g', -1, 64))
		case *Histogram:
			counts, sum, count := ref.Snapshot()
			fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s histogram\n", s.desc.Name, s.desc.Help, s.desc.Name)
			for i, bound := range ref.Buckets() {
				lbls := append(append(Labels(nil), s.labels...), strconv.FormatFloat(bound, 'g', -1, 64))
				// Observe() already accumulates per-bucket counts (cumulative semantics).
				fmt.Fprintf(&b, "%s_bucket%s %d\n", s.desc.Name, formatLabels(append(s.desc.LabelKeys, "le"), lbls), counts[i])
			}
			lbls := append(append(Labels(nil), s.labels...), "+Inf")
			fmt.Fprintf(&b, "%s_bucket%s %d\n", s.desc.Name, formatLabels(append(s.desc.LabelKeys, "le"), lbls), count)
			fmt.Fprintf(&b, "%s_sum%s %s\n", s.desc.Name, formatLabels(s.desc.LabelKeys, s.labels), strconv.FormatFloat(sum, 'g', -1, 64))
			fmt.Fprintf(&b, "%s_count%s %d\n", s.desc.Name, formatLabels(s.desc.LabelKeys, s.labels), count)
		}
	}
	return b.String()
}

func formatLabels(keys []string, vals Labels) string {
	if len(keys) == 0 {
		return ""
	}
	parts := make([]string, 0, len(keys))
	for i, k := range keys {
		v := ""
		if i < len(vals) {
			v = vals[i]
		}
		parts = append(parts, fmt.Sprintf("%s=%q", k, v))
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// Handler serves the registry over HTTP at /metrics for Prometheus scraping.
func (r *Registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write([]byte(r.Render()))
	})
}
