//go:build agones_sdk

// Package sdkadapter (agones_sdk build tag) talks directly to the official
// Agones SDK sidecar HTTP API (localhost:9358 / AGONES_SDK_HTTP_PORT) with ZERO
// external Go dependencies — keeping the Distroless image tiny (~15 MB) and
// avoiding heavy gRPC/Kubernetes transitive trees inside a 36Mi-limited Pod.
package sdkadapter

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"
)

type agonesLifecycle struct {
	baseURL    string
	name       string
	client     *http.Client
	logger     *slog.Logger
	onAllocate func()
	allocated  bool
}

// New creates the zero-dependency Agones SDK sidecar HTTP lifecycle adapter.
func New(logger *slog.Logger, onAllocate func()) Lifecycle {
	if logger == nil {
		logger = slog.Default()
	}
	port := os.Getenv("AGONES_SDK_HTTP_PORT")
	if port == "" {
		port = "9358"
	}
	name := os.Getenv("AGONES_GAME_SERVER_NAME")
	if name == "" {
		name = os.Getenv("GAMESERVER_NAME")
	}
	if name == "" {
		name = "agones-gameserver"
	}
	return &agonesLifecycle{
		baseURL:    "http://127.0.0.1:" + port,
		name:       name,
		client:     &http.Client{Timeout: 3 * time.Second},
		logger:     logger,
		onAllocate: onAllocate,
	}
}

func (a *agonesLifecycle) post(ctx context.Context, path string, body []byte) error {
	if body == nil {
		body = []byte("{}")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("agones sdk %s returned HTTP %d", path, resp.StatusCode)
	}
	return nil
}

// Ready marks the GameServer Ready to receive allocations (POST /ready).
func (a *agonesLifecycle) Ready(ctx context.Context) error {
	return a.post(ctx, "/ready", []byte("{}"))
}

// Reserve marks the GameServer Reserved for 10 seconds (POST /reserve).
func (a *agonesLifecycle) Reserve(ctx context.Context) error {
	return a.post(ctx, "/reserve", []byte(`{"seconds":10}`))
}

// Allocate marks the GameServer Allocated (POST /allocate) and triggers Pre-Warm callback once.
func (a *agonesLifecycle) Allocate(ctx context.Context) error {
	if a.allocated {
		return nil
	}
	if err := a.post(ctx, "/allocate", []byte("{}")); err != nil {
		return err
	}
	a.allocated = true
	if a.onAllocate != nil {
		a.onAllocate()
	}
	return nil
}

// Health sends a heartbeat ping to the Agones sidecar (POST /health).
func (a *agonesLifecycle) Health() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := a.post(ctx, "/health", []byte("{}")); err != nil {
		a.logger.Warn("agones health ping failed", "err", err)
	}
}

// Shutdown cleanly terminates the GameServer Pod (POST /shutdown).
func (a *agonesLifecycle) Shutdown(ctx context.Context) error {
	return a.post(ctx, "/shutdown", []byte("{}"))
}

func (a *agonesLifecycle) Name() string { return a.name }
