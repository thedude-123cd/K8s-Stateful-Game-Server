# gameserver/ — Multi-Room 2v2 Agones GameServer (Phase 2)

Go game server hosting **6 rooms x 2v2 (24 players) per Pod** at **20 Hz** over a
dependency-free binary UDP protocol, with the full **5-step Anti-Cheat pipeline**
and Prometheus metrics for the TN1/TN2 quantitative experiments.

Part of the low-resource NCKH stack (120 CCU = 30 rooms on ~4.8 GB RAM):
Nakama (auth/matchmaking, holds all K8s credentials) -> Agones allocation ->
this GameServer Pod. Clients never see Kubernetes.

## Package Layout

| Package | Responsibility |
|---|---|
| `cmd/server` | Entrypoint: env config, signals, Agones lifecycle wiring |
| `internal/protocol` | 15-byte LE binary header, MTU < 1200 B invariant, fixed-point quantization, payload codecs |
| `internal/room` | Authoritative 2v2 simulation: kinematics, dash/fire cooldowns, mana, respawn, room density (6/Pod) |
| `internal/anticheat` | 5-step pipeline: schema/NaN, replay + token bucket, kinematics + reconcile, weighted strike decay |
| `internal/aoi` | Spatial hash grid + team Fog-of-War selective broadcast (anti-wallhack) |
| `internal/jointoken` | HMAC-SHA256 join tokens issued by Nakama (constant-time verify, expiry) |
| `internal/metrics` | Dependency-free Prometheus text-format registry (counter/gauge/histogram) |
| `internal/server` | UDP read loop, 20 Hz tick loop, reliable channel w/ piggybacked ACK + RTO retransmit, AoI broadcast |
| `internal/sdkadapter` | Agones lifecycle abstraction: standalone (default) vs `agones_sdk` build tag |

## Why These Choices (Senior DevOps Rationale)

- **Zero external dependencies**: hermetic `go test ./...` (no network), tiny build
  surface for Trivy, and RSS stays inside the 36Mi limit (`GOMEMLIMIT=28MiB` from
  the Fleet template) without `prometheus/client_golang`'s allocation overhead.
- **Server-authoritative movement** (Bernier 2001): clients send intent + a
  predicted position used only for divergence detection; the server integrates
  kinematics and clamps speed, so speedhacks cannot move entities.
- **Weighted strike decay instead of hard kick** (TN2 proposal): exponential
  half-life decay prevents false-positive kicks for honest players under
  jitter/packet loss; sustained abuse still trends toward a kick.
- **Agones SDK behind a build tag**: the repo builds and tests offline; the
  Docker image (`-tags agones_sdk`) fetches `go.agones.dev/sdk-go` at build time.
- **Metrics names follow the research spec** so Grafana panels query them unchanged.

## Wire Protocol (15-byte little-endian header)

| Offset | Field | Type | Purpose |
|---|---|---|---|
| 0 | ProtoMagicVer | uint8 | `0x31` = v1 (rollout verification) |
| 1 | MsgTypeFlags | uint8 | bits 7..1 type, bit0 reliable |
| 2..3 | Sequence | uint16 | monotonic packet seq (wrap-aware) |
| 4..5 | Ack | uint16 | latest remote seq received |
| 6..9 | AckBitfield | uint32 | bit k set iff `Ack-1-k` received |
| 10..13 | ServerTick | uint32 | authoritative tick (20 Hz) |
| 14 | ChangeMask | uint8 | snapshot delta bitmask |

**MTU invariant:** every datagram stays strictly `< 1200 bytes` (zero IP
fragmentation). Message types: `Join`, `JoinAck`, `InputState`, `WorldSnapshot`,
`ImportantAction`, `ServerReconcile`, `MatchEnd`, `Ping`, `Pong`.

## Anti-Cheat 5-Step Pipeline Mapping

| Step | Control | Enforced in |
|---|---|---|
| 1 | Zero-Trust Binary Schema & NaN/Inf/bounds check | `anticheat.Pipeline.ProcessInput` / `ValidateAction` |
| 2 | `sequence_number` anti-replay (wrap-aware) + per-player token bucket | `anticheat.Pipeline.ProcessInput` |
| 3 | Authoritative kinematics, cooldown/mana gates, `OpServerReconcile` | `anticheat` + `room.Step` / `room.ApplyAction` |
| 4 | Team 2v2 AoI / Fog-of-War selective broadcast | `server.broadcastRoom` + `aoi.Grid.VisibleTo` |
| 5 | Leaky-bucket weighted strike score with exponential time decay | `anticheat.StrikeSystem` |

## Configuration (env, matches Fleet template)

| Env | Default | Meaning |
|---|---|---|
| `UDP_ADDR` | `:7000` | Game UDP listener |
| `METRICS_ADDR` | `:9100` | `/metrics` + `/healthz` |
| `MAX_ROOMS_PER_POD` | `6` | Room density per Pod |
| `PLAYERS_PER_ROOM` | `4` | 2v2 |
| `TICK_RATE_HZ` | `20` | MatchLoop rate (50 ms/tick) |
| `JOIN_TOKEN_SECRET` | required | HMAC secret shared with Nakama (K8s Secret) |
| `AGONES_GAME_SERVER_NAME` | — | set by Agones sidecar; empty => standalone mode |

## Prometheus Metrics (TN2 panels)

- `gameserver_udp_packets_total{direction,channel}` / `gameserver_udp_bytes_total{direction}`
- `gameserver_anticheat_rejections_total{step,reason}` — rejection rate vs malicious bots
- `gameserver_anticheat_strikes_total{reason}` / `gameserver_anticheat_kicks_total` — false-positive kick rate under jitter
- `gameserver_tick_duration_seconds` (histogram) — MatchLoop latency / CPU throttling detection
- `gameserver_rooms` / `gameserver_players` — Pod density gauges

## Build, Test, Scan

```bash
# Hermetic unit tests (no network, no cluster)
cd gameserver && go test ./... && go vet ./...

# Production image (fetches Agones SDK inside the build, -tags agones_sdk)
docker build -t stateful-gs/multiroom-gameserver:0.1.0 gameserver

# Trivy scan (repo root): HIGH/CRITICAL must be zero
trivy fs ./gameserver --severity HIGH,CRITICAL
trivy image --severity HIGH,CRITICAL stateful-gs/multiroom-gameserver:0.1.0
```

Or from the repo root: `make gs-test`, `make gs-image`, `make gs-scan`.

## Baseline vs Proposed (TN2 reproducibility)

- **Baseline (naive):** relayed/forward-everything server, hard-threshold kick on
  position mismatch. Compare `gameserver_anticheat_kicks_total` under `tc netem`
  jitter (see `infra/fedora` / `loadtest/` in Phase 3).
- **Proposed:** 5-step pipeline + AoI filter + weighted strike decay. Measure
  rejection rate (malicious bots), wallhack exposure (far-enemy leakage = 0,
  covered by `TestE2EInputAcceptedAndSnapshotBroadcast`), bandwidth saved
  (AoI-filtered snapshot sizes) and false-positive kick rate under jitter.
