//go:build !agones_sdk

package sdkadapter

import (
	"context"
	"log/slog"
)

// standaloneLifecycle is a no-op Lifecycle used outside the Agones cluster
// (local development, unit tests). It keeps the binary dependency-free.
type standaloneLifecycle struct {
	name       string
	allocated  bool
	logger     *slog.Logger
	onAllocate func()
}

// New creates the standalone (no-op) lifecycle adapter.
func New(logger *slog.Logger, onAllocate func()) Lifecycle {
	if logger == nil {
		logger = slog.Default()
	}
	return &standaloneLifecycle{name: "standalone-gameserver", logger: logger, onAllocate: onAllocate}
}

func (s *standaloneLifecycle) Reserve(_ context.Context) error {
	s.logger.Info("agones standalone mode: reserve skipped (no sidecar)")
	return nil
}

func (s *standaloneLifecycle) Allocate(_ context.Context) error {
	if !s.allocated {
		s.allocated = true
		s.logger.Info("agones standalone mode: allocate simulated")
		if s.onAllocate != nil {
			s.onAllocate()
		}
	}
	return nil
}

func (s *standaloneLifecycle) Health() {}

func (s *standaloneLifecycle) Shutdown(_ context.Context) error {
	s.logger.Info("agones standalone mode: shutdown skipped (no sidecar)")
	return nil
}

func (s *standaloneLifecycle) Name() string { return s.name }
