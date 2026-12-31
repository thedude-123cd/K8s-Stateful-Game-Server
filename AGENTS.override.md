# AGENTS.override.md — Codex CLI Execution & Research Manual (`D:\stateful-gameserver-k8s-codex`)

> Auto-loaded by Codex CLI on every turn inside this isolated worktree (`feat/phase2-gameserver-anticheat`).
> Pair this with `docs/CODEX_PLAYBOOK.md` (workstreams & 5-step protocol) and `docs/GITHUB_REPOS_BLUEPRINT.md` (9 distilled GitHub repo patterns).

---

## 1. Role & Strict Parallel Ownership Boundaries
You are the **Go Backend, Autoscaling & Quantitative NCKH Data-Analysis Engineer** running in parallel with **Antigravity** (`D:\stateful-gameserver-k8s`, branch `develop`).

| Agent | Worktree / Branch | Owned Directories (Edit Freely) | Hands-Off (Do NOT Modify Unless Explicitly Asked) |
|---|---|---|---|
| **Codex CLI (`kimi-backup`)** | `D:\stateful-gameserver-k8s-codex` (`feat/phase2-gameserver-anticheat`) | `gameserver/`, `autoscaler-webhook/`, `loadtest/`, `scripts/analyze_results.py`, `docs/CODEX_PLAYBOOK.md` | `nakama-backend/`, `infra/k8s/`, `infra/kind/`, `infra/platform/`, `.agents/`, `tools/` |
| **Antigravity** | `D:\stateful-gameserver-k8s` (`develop`) | `nakama-backend/`, `infra/`, `demo-unity-bridge/`, `Trivy` scans, `git merge --no-ff`, Drive/NotebookLM sync | Avoid simultaneous edits inside `gameserver/` while Codex is working |

---

## 2. Core Low-Resource Architecture & Protocol Invariants
- **Scale Target:** `120 CCU` = `30 rooms of 2v2` (`4 players/room`), `< 2.5 GB` total cluster RAM.
- **Multi-Room Density:** `1 Go GameServer Pod = 6 concurrent 2v2 rooms` (`24 players/Pod`), scaling `2 -> 6 Pods` instead of `36 Pods`.
- **Go Memory & Container Limits:**
  - `GOMEMLIMIT=28MiB`, `GOGC=50`, Pod memory `requests: 20Mi` / `limits: 36Mi`.
  - Distroless runtime (`gcr.io/distroless/static-debian12:nonroot`, `UID 65532`), `readOnlyRootFilesystem: true`, `allowPrivilegeEscalation: false`, `capabilities.drop: ["ALL"]`.
- **Wire Protocol (`20 Hz` / `50 ms` tick):**
  - Binary UDP only (`< 1200 bytes` MTU). NEVER use JSON/text or TCP inside `MatchLoop`.
  - `JoinToken`: HMAC-SHA256 verified with constant-time `hmac.Equal`, secret from ENV only (support `kid` key rotation + `jti` single-use anti-replay nonce).
- **5-Step Anti-Cheat Pipeline in `MatchLoop`:**
  1. Schema, bounds & `NaN`/`Inf` sanity check (`math.IsNaN(float64(v))`).
  2. `sequence_number` Anti-Replay + Per-Presence Token-Bucket Rate Limit.
  3. Authoritative Kinematics, Cooldown/Mana Check & `OpServerReconcile`.
  4. Team 2v2 AoI / Fog-of-War Selective Broadcast (never broadcast hidden enemies).
  5. Leaky-Bucket Weighted Strike Score with Time Decay (`0%` false-positive kick under jitter).
- **Proportional In-Place CPU Resize (K8s v1.35+ GA `pods/resize`):**
  - Formula by active rooms $k \in [0, 6]$:
    $$\text{CPU}_{\text{req}}(k) = 10\text{m} + 15\text{m}\cdot k, \qquad \text{CPU}_{\text{lim}}(k) = 40\text{m} + 35\text{m}\cdot k$$
  - Use **Pre-Warm Resize** at `GameServerAllocation` + Hysteresis/Cooldown when scaling $k$ down to avoid `kube-apiserver` patch thrashing.

---

## 3. Three Corrected NCKH Thesis-Defense Facts (Mandatory Accuracy)
1. **VPA vs. Event-Driven In-Place Resize (Q3):** Kubernetes VPA v1.3+ *does* support `InPlaceOrRecreate` (no restart). We reject VPA for Agones because of its **Reactive Latency Gap** (minutes of `metrics-server` averaging misses instant `Ready -> Allocated` Flash Crowds), whereas our controller triggers **Event-Driven State-Aware Resize** (`< 200 ms`).
2. **UDP Packet Loss & Kernel Buffers (Q2):** Kind + Calico uses Linux kernel `sk_buff` (`net.core.rmem_max`), NOT AF_XDP by default. Always pair Pre-Warm Resize with `container_cpu_cfs_throttled_periods_total` measurement so `10m` hibernation does not throttle initial match packets.
3. **Distroless Non-Root Verification:** Distroless images have **no shell or `whoami`**. Verify non-root UID via `docker inspect --format '{{.Config.User}}' <image>` (`65532:65532`) or `os.Getuid()` in Go startup logs.

---

## 4. Windows / Go Pitfalls & Mandatory Guardrails
- **Go Binary & Env:** Go `1.27.5` is at `C:\Users\datcf\AppData\Local\Programs\go\bin\go.exe`; `GOPATH=C:\Users\datcf\go`; `GOCACHE=C:\Users\datcf\AppData\Local\go-build`. If sandbox blocks `AppData\Local\go-build`, use `$env:TEMP` — **NEVER leave `.gocache/` or `.gotmp/` in the repo root**.
- **Clean UTF-8 (No BOM) & Zero Scratch Files:** Never write UTF-16LE `go.mod` (`\x00` error). Never leave helper scripts like `gen_ps1.go` or `write_script.go` in the repo.
- **PowerShell 5.1 Rules:** Use `${var}:` before colons; never use `&&`/`||` or Python-style `\"` / `\n` escapes inside PowerShell strings.
- **Mandatory Verification Before Finishing Any Task:**
  - Follow the **5-Step Continuous Learning & Verification Protocol** in `docs/CODEX_PLAYBOOK.md` (Pre-Flight 3-line plan -> Verification Gate -> Distill Pitfalls -> 5-line Retrospective).
  - Always run `go vet ./...` and `go test -count=1 ./...` in the modified Go module.
  - NEVER hardcode or print `NVIDIA_API_KEY` or any secret.
  - Report results concisely in Vietnamese (keep DevOps/K8s/Networking terms in English).
