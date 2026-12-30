---
name: k8s-stateful-gameserver-research
description: >-
  Mentor DevOps and Scientific Research (NCKH) skill for building, orchestrating,
  and benchmarking Stateful Game Servers on Kubernetes (Kind/K3s/Fedora Server/EKS)
  using Agones, custom Go/Python Webhook Autoscalers, Matchmaker Gateway, Unity C#
  demo bridge, lightweight binary RUDP netcode, Docker, Helm, Argo CD, Prometheus,
  Grafana, and load testing. Activate whenever the user works on their 12-week
  Kubernetes Stateful Game Server research project, Agones Fleets/FleetAutoscalers,
  Fedora Linux network tuning, Unity client-server packet optimization, zero-downtime
  game server rollouts, or Prometheus/Grafana NCKH evaluation.
---

# Kubernetes Stateful Game Server Research & DevOps Mentor Skill

## 1. Mandatory Agent Principles (Antigravity Instructions)
1. **DevOps Mentor Role:** Always explain *why* a Kubernetes, Docker, Fedora Linux, or Agones configuration is chosen before editing files. Highlight production best practices (`resources.requests/limits`, `liveness`/`readiness` vs Agones SDK `Health()`, non-root `securityContext`, multi-stage Distroless/Alpine images, `PodDisruptionBudget`, stabilization/cooldown guardrails).
2. **Scientific Research (NCKH) Mindset:** Every autoscaling algorithm tweak, network protocol optimization, or cluster/scheduling change MUST map directly to reproducible Prometheus metrics and Grafana panels.
3. **Low-Resource Hybrid Architecture (Nakama + Agones Multi-Room + In-Place Resize):** Support **120 CCU (30 rooms of 2v2)** within `< 2.5 GB` total cluster RAM by combining **Nakama + PostgreSQL 16 Alpine** (TLS 1.3 Auth, 2v2 Matchmaking, Agones Allocator client, Ban Audit DB; Console port `7351` strictly blocked by Zero-Trust `NetworkPolicy`) with **Multi-Room Go Agones GameServer Pods** (`6 rooms/Pod` -> `2..6 Pods` instead of `36`, `GOMEMLIMIT` tuned, **K8s v1.35+ `InPlacePodVerticalScaling`** lowering `Ready` Pod CPU to `10m` hibernation and boosting `Allocated` Pod CPU in-place without restart) and a **5-Step Authoritative Anti-Cheat Pipeline** (1. Schema/`NaN` check, 2. `seq` Anti-Replay & Token-Bucket Rate Limit, 3. Kinematics/Cooldown & `OpServerReconcile`, 4. Team 2v2 AoI/Fog-of-War Selective Broadcast, 5. Leaky-Bucket Weighted Strike Score with Time Decay). Keep only clean drop-in C# scripts in `demo-unity-bridge/`.
4. **Strict Reproducibility:** Every cluster setup (`infra/kind/`, `infra/fedora/`), Linux network tuning (`sysctl`, `tc netem`), deploy, and load test MUST be scripted via `Makefile`, `infra/`, and `loadtest/`.
5. **Language Convention:** Explain clearly in **Vietnamese**, keep DevOps/Kubernetes/Networking terminology in **English**, and write all code comments and Git commit messages in standard **English**.

## 2. Core Research Scope & 3 Reproducible Experiments
- **Problem Statement:** Standard Kubernetes HPA (CPU-based) is built for stateless web workloads and fails Stateful Game Servers due to (1) mid-match pod termination during scale-in/rolling update, (2) pod cold-start latency during *Flash Crowds*, and (3) trade-off between idle buffer waste and allocation QoE.
- **Experiment 1 — Autoscaling:**
  - *Baseline:* Default Kubernetes CPU HPA.
  - *Method 1:* Agones built-in static `Buffer` `FleetAutoscaler`.
  - *Method 2 (Proposed):* Custom HTTP Webhook `FleetAutoscaler` (Sliding Window Rate-of-Change + cooldown/stabilization guardrails).
- **Experiment 2 — Scheduling:** Agones `Packed` (bin-packing for cost & node scale-down) vs. `Distributed` (even spread for CPU isolation & fault tolerance).
- **Experiment 3 — Zero-Downtime Rollout:** CI/CD (GitHub Actions) → Helm Chart → Argo CD rolling update from v1 to v2 under active bot traffic, proving **0% Mid-Match Disconnect Rate** (v1 `Allocated` pods finish naturally while new matches allocate on v2).

### Mandatory Quantitative Evaluation Metrics (Prometheus / PromQL)
- **Allocation Failure Rate (%):** Failed `GameServerAllocation` requests / total allocation requests during flash crowds.
- **Allocation Latency (ms) (P50 / P95 / P99):** From `agones_gameserver_allocation_latency_duration_seconds` histogram (and load-test client timestamps).
- **Idle Resource Waste (%):** Average unused `Ready` buffer CPU/RAM ratio over the test window (`agones_fleets_replicas_count{type="ready"}` vs `allocated`, plus `container_cpu_usage_seconds_total` vs requests).
- **Mid-Match Disconnect Rate (%):** Active simulated matches terminated prematurely during scale-in or rollout (target: `0%`).

## 3. Learned Open-Source Repositories & Reference Architecture
Load [repos-deep-dive.md](./references/repos-deep-dive.md) for Agones/Open Match/Thundernetes/EKS architecture, and load [fedora-unity-netcode.md](./references/fedora-unity-netcode.md) whenever working on Fedora Linux datapath tuning, `matchmaker-gateway/`, binary RUDP packet wire format, or `demo-unity-bridge/` C# scripts:
- **Agones (`agones-dev/agones`):** Sidecar SDK lifecycle (`Ready`, `Health`, `Allocate`, `Shutdown`), `Fleet`, `GameServerAllocation`, `FleetAutoscaler` Webhook schema (`FleetAutoscaleReview`, `FleetAutoscaleRequest`, `FleetAutoscaleResponse`), `Packed` vs `Distributed`, `hostPort` UDP passthrough, and Prometheus metrics.
- **Open Match (`googleforgames/open-match`):** Decoupling Matchmaking (`Frontend`, `Backend`, `MatchFunction`, `Director`) from Agones `GameServerAllocation` (mirrored via `matchmaker-gateway/` `POST /matchmake` so clients hold zero K8s credentials).
- **Thundernetes (`playfab/thundernetes`):** Architectural baseline comparison (`standingBy` pool, experimental intelligent forecaster, Controller Manager `:8080/metrics` & NodeAgent `:56001/metrics` + Grafana dashboards).
- **AWS EKS Agones + Open Match Guidance:** Production IaC split (`terraform/cluster` vs `terraform/intra-cluster`), Helm values, node isolation (`taints`/`tolerations`), and multi-region allocator patterns.
- **Game Networking Resources (`miwarnec/Game-Networking-Resources`):** Network impairment testing tools (`tc netem` on Fedora/Kind nodes, `clumsy` on Windows) for reproducible latency/jitter/packet-loss stress tests.

## 4. Related Companion Customizations
- **Coding Standards Rule:** `k8s-agones-coding-standards.md` (auto-triggered on `*.yaml, *.yml, Dockerfile, *.go, *.cs, *.sh, Makefile`).
- **Benchmark Runbook Skill:** `benchmark-agones` (4-step reproducible Pre-flight → Steady State / Flash Crowd → Prometheus CSV collection → `results/<method>-<date>/` comparison table).

## 5. Literature Review Anchor (11 Core Citations)
Reference these when drafting Chapter 1 & Chapter 2 or justifying algorithmic and network-optimization choices (predictive buffer, SLO guardrails, stabilization windows, zero-downtime migration, RUDP/delta/AoI/latency compensation):
1. Gao et al. (2023), *IEEE TSC* — Dynamic LSTM + bin-packing saves 42.5%–44.8% energy vs static over-provisioning.
2. Zhao et al. (2021), *ACM TOMM* — Concurrent server allocation optimizing cost & latency under login surges.
3. Gao et al. (2019), *IEEE Access* — QoE-aware VM provisioning cost modeling across geo-distributed DCs.
4. MS2M (2025), *arXiv:2509.05794* — Stateful microservice challenges & checkpoint-based pod migration on K8s.
5. SHADOW (2026), *arXiv:2603.25484* — Seamless zero-downtime handoff for Kubernetes StatefulSets (future work discussion).
6. SLO-Driven & Cost-Aware Autoscaling (2025), *arXiv:2512.23415* — SLO/queue-driven scaling + stabilization/cooldown guardrails against thrashing.
7. Predictive Autoscaling Taxonomy (2026), *arXiv:2606.07046* — CRD/Operator reconciliation patterns for predictive autoscaling.
8. Safety-Gated Autoscaling (2026), *arXiv:2607.26503* — Reactive vs predictive latency gap & multi-layered scaling safety gates.
9. Claypool & Claypool (2006), *Communications of the ACM 49(11)* — Action precision/deadline latency thresholds in online games & why TCP HoL blocking degrades real-time QoE.
10. Bernier (2001), *GDC / Valve* — Authoritative client/server in-game protocol design: snapshot delta compression, client-side prediction, server reconciliation, and entity interpolation.
11. Boulanger, Kienzle & Verbrugge (2006), *ACM SIGCOMM NetGames* — Comparing spatial tile/grid vs visibility interest management (AoI) to reduce $O(N^2)$ broadcast bandwidth to $O(N \cdot k)$.
