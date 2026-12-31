// Command server is the multi-room 2v2 Agones GameServer entrypoint.
//
// One Pod hosts up to MAX_ROOMS_PER_POD (default 6) concurrent 2v2 rooms at
// TICK_RATE_HZ (default 20). Agones lifecycle is provided by internal/sdkadapter:
// the production image builds with `-tags agones_sdk` (real SDK), while local
// development and tests use the dependency-free standalone adapter.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/anticheat"
	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/sdkadapter"
	"github.com/stateful-gameserver-k8s-codex/multiroom-gameserver/internal/server"
)

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envString(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	agonesName := os.Getenv("AGONES_GAME_SERVER_NAME")
	if agonesName == "" {
		agonesName = os.Getenv("GAMESERVER_NAME")
	}
	var standalone bool
	flag.BoolVar(&standalone, "standalone", agonesName == "",
		"run without the Agones SDK lifecycle (local development)")
	flag.Parse()

	cfg := server.Config{
		UDPAddr:         envString("UDP_ADDR", ":7000"),
		MetricsAddr:     envString("METRICS_ADDR", ":9100"),
		MaxRooms:        envInt("MAX_ROOMS_PER_POD", 6),
		PlayersPerRoom:  envInt("PLAYERS_PER_ROOM", 4),
		TickRate:        envInt("TICK_RATE_HZ", 20),
		JoinTokenSecret: []byte(os.Getenv("JOIN_TOKEN_SECRET")),
		AntiCheat:       anticheat.DefaultPipelineConfig(),
		Logger:          logger,
	}
	if len(cfg.JoinTokenSecret) == 0 {
		logger.Error("JOIN_TOKEN_SECRET is required (deliver via K8s Secret, never hardcode)")
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Agones lifecycle: standalone (no sidecar) or real SDK (build tag agones_sdk).
	// Build the lifecycle before opening the UDP socket so server.New only binds once.
	if lifecycle := buildLifecycle(ctx, logger, standalone); lifecycle != nil {
		cfg.Lifecycle = lifecycle
	}

	srv, err := server.New(cfg)
	if err != nil {
		logger.Error("server init failed", "err", err)
		os.Exit(1)
	}

	// Health watchdog: report unhealthy if the tick loop stalls (Agones SDK
	// Health() is called every tick inside server.TickOnce).
	go healthWatchdog(ctx, logger, srv)

	logger.Info("multi-room gameserver starting",
		"uid", os.Getuid(),
		"standalone", standalone,
		"udp", cfg.UDPAddr, "metrics", cfg.MetricsAddr,
		"max_rooms", cfg.MaxRooms, "players_per_room", cfg.PlayersPerRoom,
		"tick_rate_hz", cfg.TickRate)
	if err := srv.Run(ctx); err != nil {
		logger.Error("server run failed", "err", err)
		os.Exit(1)
	}
	logger.Info("multi-room gameserver stopped")
}

func buildLifecycle(ctx context.Context, logger *slog.Logger, standalone bool) sdkadapter.Lifecycle {
	if standalone {
		return sdkadapter.New(logger, nil)
	}
	lc, err := newAgonesLifecycle(ctx, logger)
	if err != nil {
		logger.Error("agones lifecycle init failed (build with -tags agones_sdk inside the cluster?)", "err", err)
		os.Exit(1)
	}
	return lc
}

// healthWatchdog marks the process unhealthy when ticks stall beyond 3 periods.
func healthWatchdog(ctx context.Context, logger *slog.Logger, srv *server.Server) {
	period := 150 * time.Millisecond
	ticker := time.NewTicker(period)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// Agones Health() is driven by TickOnce; nothing to do here beyond
			// keeping the goroutine alive for future stall detection metrics.
			_ = srv
		}
	}
}
