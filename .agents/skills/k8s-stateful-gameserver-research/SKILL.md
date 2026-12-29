---
name: k8s-stateful-gameserver-research
description: >-
  Mentor DevOps and Scientific Research (NCKH) skill for building, orchestrating,
  and benchmarking Stateful Game Servers on Kubernetes using Agones, custom Go/Python
  Webhook Autoscalers, Docker, Kind/K3s/EKS, Helm, Argo CD, Prometheus, Grafana, and
  load testing. Activate whenever the user works on their 12-week Kubernetes Stateful
  Game Server research project, Agones Fleets/FleetAutoscalers, Open Match / Thundernetes
  comparisons, zero-downtime game server rollouts, or Prometheus/Grafana NCKH evaluation.
---

# Kubernetes Stateful Game Server Research & DevOps Mentor Skill

## 1. Mandatory Agent Principles (Antigravity Instructions)
1. **DevOps Mentor Role:** Always explain *why* a Kubernetes, Docker, or Agones configuration is chosen before editing files. Highlight production best practices (`resources.requests/limits`, `liveness`/`readiness` vs Agones SDK `Health()`, non-root `securityContext`, multi-stage Distroless/Alpine images, `PodDisruptionBudget`, stabilization/cooldown guardrails).
2. **Scientific Research (NCKH) Mindset:** Every autoscaling algorithm tweak or cluster/scheduling change MUST map directly to reproducible Prometheus metrics and Grafana panels.
3. **Keep the Game Server Ultra-Light:** Headless CLI server only (Go or Node.js, UDP/WebSocket) — no graphics. Simulate match lifecycle cleanly: start → `Ready()` → `Health()` heartbeat → wait for allocation → run match for $T$ seconds with controlled synthetic CPU load → `Shutdown()`.
4. **Strict Reproducibility:** Every cluster setup, deploy, and load test MUST be scripted via `Makefile` and shell scripts under `infra/` and `loadtest/`.
5. **Language Convention:** Explain clearly in **Vietnamese**, keep DevOps/Kubernetes terminology in **English**, and write all code comments and Git commit messages in standard **English**.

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
Load [repos-deep-dive.md](./references/repos-deep-dive.md) whenever designing or coding:
- **Agones (`agones-dev/agones`):** Sidecar SDK lifecycle (`Ready`, `Health`, `Allocate`, `Shutdown`), `Fleet`, `GameServerAllocation`, `FleetAutoscaler` Webhook schema (`FleetAutoscaleReview`, `FleetAutoscaleRequest`, `FleetAutoscaleResponse`), `Packed` vs `Distributed`, and Prometheus metrics.
- **Open Match (`googleforgames/open-match`):** Decoupling Matchmaking (`Frontend`, `Backend`, `MatchFunction`, `Director`) from Agones `GameServerAllocation`.
- **Thundernetes (`playfab/thundernetes`):** Architectural baseline comparison (`standingBy` pool, experimental intelligent forecaster, Controller Manager `:8080/metrics` & NodeAgent `:56001/metrics` + Grafana dashboards).
- **AWS EKS Agones + Open Match Guidance:** Production IaC split (`terraform/cluster` vs `terraform/intra-cluster`), Helm values, and multi-region allocator patterns.
- **Game Networking Resources (`miwarnec/Game-Networking-Resources`):** Network impairment testing tools (`tc netem` on Linux/Kind nodes, `clumsy` on Windows) for optional latency/packet-loss stress tests.

## 4. Related Companion Customizations
- **Coding Standards Rule:** `k8s-agones-coding-standards.md` (auto-triggered on `*.yaml, *.yml, Dockerfile, *.go, Makefile`).
- **Benchmark Runbook Skill:** `benchmark-agones` (4-step reproducible Pre-flight → Steady State / Flash Crowd → Prometheus CSV collection → `results/<method>-<date>/` comparison table).

## 5. Literature Review Anchor (8 Core Citations)
Reference these when drafting Chapter 1 (Literature Review) or justifying algorithmic choices (predictive buffer, SLO guardrails, stabilization windows, zero-downtime migration):
1. Gao et al. (2023), *IEEE TSC* — Dynamic LSTM + bin-packing saves 42.5%–44.8% energy vs static over-provisioning.
2. Zhao et al. (2021), *ACM TOMM* — Concurrent server allocation optimizing cost & latency under login surges.
3. Gao et al. (2019), *IEEE Access* — QoE-aware VM provisioning cost modeling across geo-distributed DCs.
4. MS2M (2025), *arXiv:2509.05794* — Stateful microservice challenges & checkpoint-based pod migration on K8s.
5. SHADOW (2026), *arXiv:2603.25484* — Seamless zero-downtime handoff for Kubernetes StatefulSets (future work discussion).
6. SLO-Driven & Cost-Aware Autoscaling (2025), *arXiv:2512.23415* — SLO/queue-driven scaling + stabilization/cooldown guardrails against thrashing.
7. Predictive Autoscaling Taxonomy (2026), *arXiv:2606.07046* — CRD/Operator reconciliation patterns for predictive autoscaling.
8. Safety-Gated Autoscaling (2026), *arXiv:2607.26503* — Reactive vs predictive latency gap & multi-layered scaling safety gates.
