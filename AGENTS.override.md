# AGENTS.override.md — Multi-Model Coding & NCKH Manual (<3 KB)

> Models: **DeepSeek Coder**, **Qwen (`qwen-backup`)**, **Nemotron (`nvidia/nemotron-3-ultra-550b-a55b`, `nemotron-lightning-backup`)**, **Kimi (`kimi-backup`)**.
> Mandatory skills: `.agents/skills/deepseek-k8s-pack/SKILL.md`, `.agents/skills/deepseek-k8s-pack/references/few-shot-templates.md`, `docs/DEEPSEEK_CODER_SYSTEM_PROMPT.md`, `docs/CODEX_PLAYBOOK.md`.

## 1. Parallel Ownership
- **Codex (`D:\stateful-gameserver-k8s-codex`):** `gameserver/`, `autoscaler-webhook/`, `loadtest/`, `scripts/analyze_results.py`, `docs/CODEX_PLAYBOOK.md`.
- **Antigravity (`D:\stateful-gameserver-k8s`, `develop`):** `nakama-backend/`, `infra/`, `demo-unity-bridge/`, `Trivy`, merges, Drive/NotebookLM.

## 2. Hard Architecture & Security Invariants (`S1`–`S4`)
- **Scale:** `120 CCU = 30x 2v2` (`6 rooms/Pod`, `2 -> 6 Pods`), cluster RAM `< 2.5 GB`.
- **Go & Containers (`S3`):** `GOMEMLIMIT=28MiB`, `GOGC=50`, Pod mem `20Mi/36Mi`, explicit `requests` + `limits`. Multi-stage `Dockerfile` -> `gcr.io/distroless/static-debian12:nonroot` (`CGO_ENABLED=0`, `USER 65532:65532`, **NO `:latest`**), `readOnlyRootFilesystem: true`, `capabilities.drop: ["ALL"]`, `Trivy` `0` HIGH/CRITICAL.
- **Protocol & Anti-Cheat (`S1`):** Binary UDP `< 1200B`, `20 Hz` (NO JSON/TCP in `MatchLoop`). `JoinToken`: HMAC-SHA256 (`hmac.Equal`, ENV secret, `kid` + `jti`). 5 stages: (1) Schema/bounds/`NaN`/`Inf`, (2) `sequence_number` + rate limit, (3) Kinematics/cooldown + `OpServerReconcile`, (4) Team 2v2 AoI broadcast, (5) Leaky-bucket strike decay. Agones HTTP sidecar: `127.0.0.1:9358` (`/ready`, `/reserve`, `/allocate`, `/health`, `/shutdown`).
- **Autoscaler & Resize (`S2`):** `Fleet` sets `scheduling` (`Packed`/`Distributed`) & `health`. Webhook echoes `Request.UID`, sliding-window `v`/`a` + `60-90s` scale-in cooldown. `pods/resize` (`k in 0..6`): `req=10m+15m*k`, `lim=40m+35m*k` (Pre-Warm + cooldown).

## 3. Thesis-Defense Facts
1. **VPA:** v1.3+ supports `InPlaceOrRecreate`; rejected for **Reactive Latency Gap** (`metrics-server` averaging), not restarts.
2. **UDP:** Kind+Calico uses `sk_buff`, not AF_XDP. Pair Pre-Warm Resize with `container_cpu_cfs_throttled_periods_total`.
3. **Distroless:** No shell; verify non-root via `docker inspect --format '{{.Config.User}}'` (`65532:65532`) or `os.Getuid()`.

## 4. PS 5.1, Secrets & Gate (`S4`)
- Go `1.27.5`: `C:\Users\datcf\AppData\Local\Programs\go\bin\go.exe`. No `.gocache/` or `gen_*.go`. Clean UTF-8 (no BOM).
- PS 5.1: NO `&&`/`||`; use `;` + `$LASTEXITCODE`, `${var}:`. NEVER hardcode/print secrets (`NVIDIA_API_KEY`, `DEEPSEEK_API_KEY`, `sk-`, `join-hmac-secret`).
- **Gate:** Run `.\scripts\verify-deepseek-output.ps1` (`go vet`, `go test -count=1`, AST, `0` `:latest`, `0` secrets). Explain in Vietnamese; code comments in English.
- **Post-Update Sync:** Write secret-clean report to `docs/reports/YYYYMMDD-HHMMSS-<slug>.md`, stage allowlist only + push GitHub, emit `[CHATGPT_SYNC_REPORT]`.
