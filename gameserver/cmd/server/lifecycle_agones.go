//go:build agones_sdk

package main

import (
	"context"
	"log/slog"

	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/sdkadapter"
)

func newAgonesLifecycle(ctx context.Context, logger *slog.Logger) (sdkadapter.Lifecycle, error) {
	return sdkadapter.New(ctx, logger, nil)
}
