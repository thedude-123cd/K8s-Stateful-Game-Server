---
name: deepseek-k8s-pack
description: >-
  Compact, strictly-enforced 4-skill pack engineered specifically for DeepSeek Coder
  working on the NCKH Kubernetes + Agones + Go Stateful Game Server project
  (D:\stateful-gameserver-k8s) alongside ChatGPT Workspace and Antigravity.
---

# DeepSeek Coder Mandatory Skill Pack (`S1`–`S4`)

> Load [few-shot-templates.md](./references/few-shot-templates.md) before writing Go, Dockerfile, Agones YAML, or PowerShell 5.1 code. Every output MUST pass `.\scripts\verify-deepseek-output.ps1`.

---

## Skill `S1` — Go Multi-Room Authoritative GameServer & 5-Step Anti-Cheat
**Activate when:** Editing `gameserver/**/*.go`.
**Hard Rules:**
1. **6 rooms/Pod (`2v2` = 24 players/Pod)**, `20 Hz` (`50 ms`) authoritative `MatchLoop`, `GOMEMLIMIT=28MiB`, `GOGC=50`.
2. **Binary UDP only (`< 1200 bytes` MTU):** Fixed little-endian binary header/payload (`encoding/binary`). Reject JSON/text or TCP in `MatchLoop`.
3. **Agones Sidecar HTTP (`localhost:9358`):** Call `/ready`, periodic `/health` (2s), handle `/allocate`, and `/shutdown` when all active rooms drain.
4. **JoinToken Security:** Verify HMAC-SHA256 with `hmac.Equal`, secret injected via ENV only, enforce `kid` key rotation and single-use `jti` nonce map with TTL eviction.
5. **5-Step Anti-Cheat Pipeline (exact order):**
   - Step 1: Packet length, opcode, bounds & `math.IsNaN` / `math.IsInf` check.
   - Step 2: Monotonic `sequence_number` anti-replay + per-player token-bucket rate limit.
   - Step 3: Authoritative kinematics / speed cap / skill cooldown + send `OpServerReconcile` on correction.
   - Step 4: Team 2v2 AoI / Fog-of-War selective broadcast (never leak hidden enemy coordinates).
   - Step 5: Leaky-bucket weighted strike score with time decay (`< 0.1%` false-positive kick under jitter).
**Gate:** `go vet ./...` and `go test -count=1 ./...` must exit `0`.

---

## Skill `S2` — Agones Custom Webhook Autoscaler & K8s v1.35 In-Place CPU Resize
**Activate when:** Editing `autoscaler-webhook/**/*.go` or `charts/**/*.yaml` / `infra/**/*.yaml`.
**Hard Rules:**
1. **Exact Webhook Contract (`/scale`):** Parse `FleetAutoscaleReview`, always echo `Request.UID` in `Response.UID`, set `Scale` (`bool`) and `Replicas` (`int32`).
2. **Predictive Sliding Window Algorithm:**
   - Track `(timestamp, allocated)` over window `W` (`60-120s`).
   - Compute velocity `v = d(Allocated)/dt` and positive acceleration `a = dv/dt`.
   - `Buffer = clamp(ceil(B_min + alpha*max(v,0)*T_cold + beta*max(a,0)), B_min, B_max)`.
   - Fast scale-out; **60–90s stabilization cooldown on scale-in**; NEVER return `Replicas < AllocatedReplicas + B_min`; always clamp within `[minReplicas, maxReplicas]`.
3. **K8s v1.35 GA Proportional In-Place CPU Resize (`pods/resize`):**
   - Active rooms `k in [0..6]`: `CPU_req = 10m + 15m*k`, `CPU_lim = 40m + 35m*k` (zero pod restart!).
   - Trigger **Pre-Warm Resize** on `GameServerAllocation` + `30-60s` hysteresis cooldown when `k` drops.
   - Thesis accuracy: VPA v1.3+ *does* support `InPlaceOrRecreate`; we reject VPA due to its **Reactive Latency Gap** (minutes of `metrics-server` averaging), NOT because it restarts.
**Gate:** Unit tests covering Steady State, Flash Crowd burst, `minReplicas`/`maxReplicas` clamps, and cooldown anti-thrashing.

---

## Skill `S3` — Container Hardening, Zero-Trust K8s & Trivy `0` HIGH/CRITICAL
**Activate when:** Editing `Dockerfile`, `*.yaml`, `*.yml`, `charts/**`, `gitops/**`, `infra/**`.
**Hard Rules:**
1. **Dockerfile:** Multi-stage (`FROM golang:1.27.5-alpine AS builder` → `FROM gcr.io/distroless/static-debian12:nonroot`), `CGO_ENABLED=0`, `-trimpath -ldflags="-s -w"`, `USER 65532:65532`, **ZERO `:latest` tags**.
2. **Pod & Agones Fleet Spec:**
   - Explicit `resources.requests` AND `resources.limits` (CPU + Memory) on every container.
   - Explicit `spec.scheduling` (`Packed` or `Distributed`) AND `spec.template.spec.health` on every Agones `Fleet`.
   - `securityContext`: `runAsNonRoot: true`, `runAsUser: 65532`, `readOnlyRootFilesystem: true`, `allowPrivilegeEscalation: false`, `capabilities.drop: ["ALL"]`, `seccompProfile.type: RuntimeDefault`.
3. **Zero-Trust NetworkPolicy (Calico):**
   - Nakama exposes ONLY `7350` via TLS 1.3; block Console `7351` and PostgreSQL `5432` from external/client access.
   - Zero Kubernetes API credentials on game clients.
4. **Distroless Non-Root Proof:** Verify via `docker inspect --format '{{.Config.User}}' <image>` (`65532:65532`) or `os.Getuid()` log (Distroless has no shell/`whoami`).
**Gate:** `trivy config` & `trivy image --severity HIGH,CRITICAL` = `0` findings.

---

## Skill `S4` — Reproducible Load Testing, PromQL, PowerShell 5.1 & ChatGPT Sync
**Activate when:** Editing `loadtest/**`, `scripts/**`, `Makefile`, `observability/**`.
**Hard Rules:**
1. **Canonical NCKH Bot Ratio:** Exactly **`120` bots = `96 Honest (80%)` + `24 Cheaters (20%)`** across `30` rooms `2v2`.
2. **4 Mandatory Quantitative Metrics (CSV + Prometheus):**
   - `Allocation Failure Rate (%)`
   - `Allocation Latency P50 / P95 / P99 (ms)` (`agones_gameserver_allocation_latency_duration_seconds_bucket`)
   - `Idle Resource Waste (%)` (`agones_fleets_replicas_count{type="ready"}` & `container_cpu_cfs_throttled_periods_total`)
   - `Mid-Match Disconnect Rate (%)` (target `0%` during scale-in & v1→v2 rollout)
3. **Windows PowerShell 5.1 Strict Syntax:**
   - NEVER use `&&` or `||` — chain with `;` and check `$LASTEXITCODE` / `$?`.
   - Always use `${var}:` before colons; UTF-8 without BOM; never leave temp `.gocache/` or `gen_*.go` in repo.
4. **Zero Secrets Leak:** Never write or print `NVIDIA_API_KEY`, `join-hmac-secret`, or DB passwords.
**Gate:** Run `.\scripts\verify-deepseek-output.ps1` and report real command outputs only.
