// Package sdkadapter abstracts the Agones GameServer SDK lifecycle so the core
// server logic stays unit-testable without cgo/cluster dependencies.
//
// Two implementations are provided:
//   - standalone (default build, !agones_sdk): log-only no-op used for local
//     development and hermetic unit tests.
//   - agones (build tag `agones_sdk`): real go.agones.dev/sdk-go integration
//     used in the production Docker image (see gameserver/Dockerfile).
package sdkadapter

import "context"

// Lifecycle is the minimal Agones GameServer lifecycle surface used by the server.
type Lifecycle interface {
	// Reserve marks the GameServer as Ready (idle buffer tier).
	Reserve(ctx context.Context) error
	// Allocate transitions the GameServer to Allocated (first player joined).
	Allocate(ctx context.Context) error
	// Health reports liveness to the Agones sidecar (called every tick).
	Health()
	// Shutdown terminates the GameServer gracefully.
	Shutdown(ctx context.Context) error
	// Name identifies the GameServer resource (for logs/metrics).
	Name() string
}
