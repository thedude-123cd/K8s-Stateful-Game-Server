# CODEX PLAYBOOK — Task Briefs & Acceptance Criteria (`D:\stateful-gameserver-k8s-codex`)

Use this playbook as your step-by-step execution guide for upcoming Phase 2 -> Phase 4 tasks assigned to Codex CLI (`kimi-backup`).
Before implementing any workstream below, consult `docs/GITHUB_REPOS_BLUEPRINT.md` (patterns from `agones`, `nakama`, `quilkin`, `mas-bandwidth/reliable`, `kubernetes/autoscaler`, `open-match`, `thundernetes`, `aws-eks-agones`, `Game-Networking-Resources`).

---

## Workstream 1 — `gameserver/` Hardening & Container Verification (P0)
- **Current State:** `go vet ./...` and `go test -count=1 ./...` pass **7/7 packages** (`anticheat`, `aoi`, `jointoken`, `metrics`, `protocol`, `room`, `server`). `Dockerfile` and `.dockerignore` exist.
- **Next Tasks:**
  1. Audit `gameserver/Dockerfile` against coding standards: multi-stage `golang:1.23+` (or pinned `1.27`) -> `gcr.io/distroless/static-debian12:nonroot`, `CGO_ENABLED=0`, `-trimpath -ldflags="-s -w"`, pinned tags (no `:latest`), `USER 65532:65532`.
  2. Add unit tests for `JoinToken` (`kid` key rotation + `jti` anti-replay nonce) and `Cross-Match Ban Feedback` HTTP client hook (to `nakama:7350`).
  3. **Verify:** `go test -race -count=1 ./...` (or `-count=1 ./...` if CGO disabled).

## Workstream 2 — `autoscaler-webhook/` + Proportional In-Place CPU Resizer (P1)
- **Target:** Implement `autoscaler-webhook/` Go service handling Agones `FleetAutoscaleReview` (`/scale`) + Kubernetes `pods/resize` controller.
- **Algorithm:**
  - Maintain sliding window `(t, allocated_slots)` over $W \in [60\text{s}, 120\text{s}]$.
  - Compute allocation velocity $v = \frac{\Delta \text{Allocated}}{\Delta t}$ and positive acceleration $a = \frac{\Delta v}{\Delta t}$.
  - Compute target buffer:
    $$\text{Buffer}_{\text{target}} = \text{clamp}\left(\lceil B_{\min} + \alpha \cdot \max(v, 0) \cdot T_{\text{cold}} + \beta \cdot \max(a, 0) \rceil,\; B_{\min},\; B_{\max}\right)$$
  - Enforce **Safety-Gated Guardrails**: fast scale-out, 60–90s cooldown on scale-in, `replicas >= allocatedPods + B_min`.
  - **Proportional `pods/resize`:** Scale Pod CPU by active rooms $k \in [0, 6]$ (`req = 10m + 15m*k`, `lim = 40m + 35m*k`) with Pre-Warm on allocation and 30–60s cooldown on scale-down.
- **Verify:** Unit tests simulating *Steady State*, *Flash Crowd* burst, and cooldown anti-thrashing.

## Workstream 3 — `loadtest/bot_simulator/` Calibration & Real UDP Traffic (P1)
- **Target:** Fix `createBotConfigs()` ratio from `124` (`90/34`) to exact **`120` bots = `96 Honest (80%)` + `24 Cheaters (20%)`** across `30` rooms `2v2`, and wire real UDP packet exchange matching `gameserver/internal/protocol`.
- **Outputs:** Export per-run CSV (`Allocation Latency P50/P95/P99`, `Malicious Rejection Rate`, `Wallhack Exposure`, `False-Positive Kick Rate < 0.1%`, `Mid-Match Disconnect Rate = 0%`).

## Workstream 4 — Quantitative NCKH Data Analysis (`scripts/analyze_results.py`, P1)
- **Target:** Leverage `kimi-backup` (1M context) to analyze `results/` CSV/JSON logs from TN1, TN2, and TN3 (`n >= 3..5` runs).
- **Outputs:** Generate Markdown comparison tables (`Baseline vs. Proposed`), 95% confidence intervals, and verify all 3 thesis-defense questions align with observed Prometheus metrics (`container_cpu_cfs_throttled_periods_total`, `gameserver_tick_duration_seconds`, `agones_gameserver_allocation_latency_duration_seconds`).

---

## 5-Step Continuous Learning & Verification Protocol
Follow this loop on every task inside `D:\stateful-gameserver-k8s-codex`:
1. **3-Tier Knowledge:** Rely on `AGENTS.override.md` (always-on) + `docs/CODEX_PLAYBOOK.md` (workstreams) + `docs/LEARNING_LOG.md` (history).
2. **Pre-Flight Alignment:** Before editing code, state in 3–5 lines: (a) owned files to touch, (b) design/NCKH rationale, (c) exact PASS command.
3. **Verification Gate:** Never finish without running `go vet ./...` + `go test -count=1 ./...` (or Python/PowerShell checks) and confirming `0` hardcoded secrets.
4. **Distill Pitfalls:** Whenever a new Windows/Go/K8s pitfall is solved, add a concise 2-line rule to `AGENTS.override.md` or `docs/CODEX_PLAYBOOK.md`.
5. **Retrospective:** Summarize new concepts in 5 lines for `docs/LEARNING_LOG.md` (*Concept -> Why in 30x 2v2 -> Verify Command -> Pitfall -> NCKH Defense Question*).

