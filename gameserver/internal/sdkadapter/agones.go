//go:build agones_sdk

// Production Agones integration. Build the image with:
//
//	go get go.agones.dev/sdk-go@v1.4.0
//	CGO_ENABLED=0 go build -tags agones_sdk ./cmd/server
//
// The Agones sidecar injects AGONES_GAME_SERVER_NAME and exposes the
// reservation/health endpoints; Reserve/Allocate/Health/Shutdown map 1:1 to
// the SDK StandardGameserver API.
package sdkadapter

import (
	"context"
	"log/slog"

	sdkserver "go.agones.dev/sdk-go/pkg/sdkservers"
)

type agonesLifecycle struct {
	gs         *sdkserver.StandardGameserver
	logger     *slog.Logger
	onAllocate func()
	allocated  bool
}

// New creates the real Agones SDK lifecycle adapter.
func New(ctx context.Context, logger *slog.Logger, onAllocate func()) (Lifecycle, error) {
	if logger == nil {
		logger = slog.Default()
	}
	gs, err := sdkserver.NewStandardGameserver(ctx, sdkserver.WithGameServerNameFromEnv())
	if err != nil {
		return nil, err
	}
	return &agonesLifecycle{gs: gs, logger: logger, onAllocate: onAllocate}, nil
}

func (a *agonesLifecycle) Reserve(ctx context.Context) error {
	_, err := a.gs.Reserve(ctx)
	return err
}

func (a *agonesLifecycle) Allocate(ctx context.Context) error {
	if a.allocated {
		return nil
	}
	a.allocated = true
	if _, err := a.gs.Allocate(ctx); err != nil {
		return err
	}
	if a.onAllocate != nil {
		a.onAllocate()
	}
	return nil
}

func (a *agonesLifecycle) Health() { a.gs.Health() }

func (a *agonesLifecycle) Shutdown(ctx context.Context) error { return a.gs.Shutdown(ctx) }

func (a *agonesLifecycle) Name() string { return a.gs.Name() }
