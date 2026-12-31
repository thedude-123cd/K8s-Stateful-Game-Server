//go:build agones_sdk

package sdkadapter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestAgonesHTTPSidecarLifecycle(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	var allocated bool
	a := &agonesLifecycle{
		baseURL:    ts.URL,
		name:       "test-gs-pod",
		client:     ts.Client(),
		onAllocate: func() { allocated = true },
	}
	ctx := context.Background()
	if err := a.Reserve(ctx); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if err := a.Allocate(ctx); err != nil {
		t.Fatalf("Allocate: %v", err)
	}
	if !allocated {
		t.Fatalf("expected onAllocate Pre-Warm callback to fire")
	}
	// Second Allocate call must be idempotent.
	if err := a.Allocate(ctx); err != nil {
		t.Fatalf("second Allocate: %v", err)
	}
	a.Health()
	if err := a.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	want := []string{"POST /reserve", "POST /allocate", "POST /health", "POST /shutdown"}
	if len(calls) != len(want) {
		t.Fatalf("calls=%v want=%v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("call[%d]=%q want %q", i, calls[i], want[i])
		}
	}
}
