package metrics

import (
	"strings"
	"testing"
)

func TestCounterGaugeHistogramRender(t *testing.T) {
	r := NewRegistry()
	cd := Desc{Name: "test_packets_total", Help: "packets", LabelKeys: []string{"direction"}}
	c, err := r.Counter(cd, Labels{"rx"})
	if err != nil {
		t.Fatal(err)
	}
	c.Inc(3)
	c.Inc(2.5)
	// Same series returned for identical labels.
	c2, _ := r.Counter(cd, Labels{"rx"})
	if c != c2 {
		t.Fatal("expected identical series instance")
	}
	gd := Desc{Name: "test_rooms", Help: "rooms"}
	g, err := r.Gauge(gd, Labels{})
	if err != nil {
		t.Fatal(err)
	}
	g.Set(6)
	hd := Desc{Name: "test_tick_seconds", Help: "tick"}
	h, err := r.Histogram(hd, Labels{}, []float64{0.001, 0.01})
	if err != nil {
		t.Fatal(err)
	}
	h.Observe(0.0005)
	h.Observe(0.005)

	out := r.Render()
	for _, want := range []string{
		"# TYPE test_packets_total counter",
		`test_packets_total{direction="rx"} 5.5`,
		"# TYPE test_rooms gauge",
		"test_rooms 6",
		"# TYPE test_tick_seconds histogram",
		`test_tick_seconds_bucket{le="0.001"} 1`,
		`test_tick_seconds_bucket{le="0.01"} 2`,
		`test_tick_seconds_bucket{le="+Inf"} 2`,
		"test_tick_seconds_count 2",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("render missing %q in:\n%s", want, out)
		}
	}
}

func TestLabelCountMismatch(t *testing.T) {
	r := NewRegistry()
	d := Desc{Name: "x_total", LabelKeys: []string{"a"}}
	if _, err := r.Counter(d, Labels{}); err == nil {
		t.Fatal("expected label mismatch error")
	}
}

func TestHistogramSnapshot(t *testing.T) {
	h := NewHistogram(Desc{Name: "h"}, []float64{1, 2, 3})
	h.Observe(0.5)
	h.Observe(1.5)
	h.Observe(10)
	counts, sum, count := h.Snapshot()
	if count != 3 {
		t.Fatalf("count = %d", count)
	}
	if sum != 12 {
		t.Fatalf("sum = %v", sum)
	}
	// Bucket 1 (<=1): 1 obs; bucket 2 (<=2): 2 obs; bucket 3 (<=3): 2 obs.
	if counts[0] != 1 || counts[1] != 2 || counts[2] != 2 {
		t.Fatalf("counts = %v", counts)
	}
}
