//go:build !agones_sdk

package main

import (
	"context"
	"log/slog"

	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/sdkadapter"
)

func newAgonesLifecycle(_ context.Context, _ *slog.Logger) (sdkadapter.Lifecycle, error) {
	return nil, nil
}
