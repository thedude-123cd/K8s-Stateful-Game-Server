# GitHub Open-Source Repositories Blueprint for Codex CLI (`WS1`–`WS4`)

Distilled engineering patterns from **9 verified open-source GitHub repositories** directly mapped to our **Nakama + Agones Multi-Room (`6x 2v2/Pod`) + In-Place Resize + Zero-Trust K8s** architecture.

---

## 1. `agones-dev/agones` — Multi-Room Counters/Lists & Webhook Autoscaler
- **Counters for Multi-Room Density (`WS1`, `WS2`):**
  - Instead of treating 1 Pod as 1 match, declare a `rooms` counter (`count: 0, capacity: 6`) inside the `Fleet` template spec (replaces deprecated alpha player-tracking).
  - Use Go SDK runtime calls (`s.GetCounterCount("rooms")`, `s.IncrementCounter("rooms", 1)`, `s.DecrementCounter("rooms", 1)`) and `List` helpers (`AppendListValue`, `DeleteListValue`, `ListContains`) to reflect live capacity.
  - Allocation filtering atomically selects a Pod with free room slots (`minCount`/available capacity) and triggers `action: Increment, amount: 1` on allocation.
- **Webhook Autoscaler Contract (`WS2`):**
  - `FleetAutoscaler` (`autoscaling.agones.dev/v1`, `type: Webhook`, `FixedInterval: 15s`) POSTs `FleetAutoscaleReview` JSON to `/scale`.
  - MUST echo `Request.UID` in `Response.UID`, return `Scale: bool`, `Replicas: int32`.
  - Safety floor: never return `Replicas < AllocatedReplicas + B_min`.
- **Scheduling & Metrics:**
  - `Packed` (bin-packing for low-RAM consolidation) vs `Distributed` (fault isolation / lower CPU contention).
  - Prometheus metrics: `agones_fleets_replicas_count`, `agones_gameservers_total`, `agones_gameserver_allocations_total`, `agones_gameserver_allocation_latency_duration_seconds_bucket`.

---

## 2. `mas-bandwidth/yojimbo`, `reliable` & `netcode` — Binary RUDP & Wrap-Around Security
- **RFC 1982 Sequence Wrap-Around (`WS1`, `WS3`):**
  - With `uint16` sequence numbers (wraps after `65535 -> 0`), NEVER compare with raw `a > b`. Use signed half-range serial arithmetic:
    ```go
    func seqGreater(s1, s2 uint16) bool {
        return ((s1 > s2) && (s1-s2 <= 32768)) || ((s1 < s2) && (s2-s1 > 32768))
    }
    ```
- **Piggybacked 32-bit ACK Bitfield:**
  - Carry `ack (uint16)` + `ack_bitfield (uint32)` in every outgoing header to acknowledge up to 33 recent packets in 6 bytes (no standalone ACK flood).
  - Bound tracking buffers to powers of two so ring-buffer indexing stays contiguous across wrap-around.
- **Strict Layer Separation (Security-First Parsing):**
  - Inspired by `netcode` / `yojimbo/STANDARD.md`: **validate authentication/token & packet length BEFORE deserializing gameplay payloads**. Malformed/unauthenticated UDP datagrams are dropped at O(1) cost before touching game state or anti-cheat physics.

---

## 3. `EmbarkStudios/quilkin` — Edge UDP Filter Chain Concept
- **Concept Applied in `gameserver/` (`WS1`):**
  - Quilkin applies a lightweight filter chain in front of dedicated game servers: `TokenCheck -> RateLimit -> Forward` so raw backend physics never see unauthorized UDP floods.
  - Even without deploying a separate Quilkin sidecar (saving ~30–50 MB RAM on our `< 2.5 GB` host budget), mirror this **ordered filter pipeline** directly at the socket ingress edge inside `gameserver/internal/server/` (`LenCheck -> Magic/Version -> JoinToken/SessionLookup -> AntiCheat 5-Step -> Room.Enqueue`).

---

## 4. `heroiclabs/nakama` & `heroiclabs/nakama-common` — Go Runtime Discipline
- **Single-Threaded State Loop (`WS1` / Antigravity integration):**
  - Each authoritative match runs sequentially inside its dedicated tick loop. **Do NOT spawn goroutines** that mutate room/match maps concurrently without strict channel/mutex boundaries.
  - **Zero blocking I/O (SQL / HTTP) inside the 20 Hz tick loop.** Batch/offload ban-audit webhooks (`nakama:7350`) asynchronously over a bounded non-blocking channel so a slow HTTP call never stalls the 50 ms frame budget.
- **Selective Broadcast & Idle Cleanup:**
  - Use `reliable: true` for lifecycle events (`Join`, `MatchEnd`, `StrikeKick`), `reliable: false` for continuous snapshots (`20 Hz`).
  - Always filter target recipient slices (Team 2v2 AoI / Fog-of-War) instead of broadcasting to all players.
  - Auto-terminate idle/empty matches after `maxEmptyTicks` to reclaim Pod room slots cleanly.

---

## 5. `kubernetes/autoscaler` & `client-go` `pods/resize` — In-Place Vertical Scaling
- **Why Not VPA `InPlaceOrRecreate` (`Q3` Defense):**
  - VPA (`kubernetes/autoscaler`) supports `InPlaceOrRecreate`, but relies on minutes of `metrics-server` averaging (**Reactive Latency Gap**).
  - Our controller drives **Event-Driven State-Aware Resize** (`< 200 ms`) using `client-go`'s `"resize"` subresource:
    ```go
    updatedPod, err := clientset.CoreV1().Pods(ns).Patch(
        ctx, podName, types.StrategicMergePatchType, patchData, metav1.PatchOptions{}, "resize",
    )
    ```
- **RBAC Minimum:**
  - `pods`: `["get", "list", "watch"]`
  - `pods/resize`: `["get", "patch", "update"]`
- **Desired vs. Actual State Tracking:**
  - Desired: `pod.Spec.Containers[i].Resources`
  - Actual applied by Kubelet/cgroup: `pod.Status.ContainerStatuses[i].AllocatedResources`
  - Always apply **Pre-Warm Resize** at allocation + 30–60s cooldown on scale-down (`req = 10m + 15m*k`, `lim = 40m + 35m*k`).

---

## 6. Comparative & Infrastructure Anchors (From `repos-deep-dive.md`)
- **`googleforgames/open-match`:** Decouple Matchmaking (`Nakama`) from GameServer Allocation (`Agones`).
- **`playfab/thundernetes`:** `standingBy` forecaster validates our predictive webhook autoscaler motivation; reuse Controller + NodeAgent metrics separation in `WS4` analysis.
- **`aws-solutions-library-samples/...` (EKS Agones + Open Match):** Separate `infra/cluster/` vs `infra/platform/` and isolate system pods from game pods.
- **`miwarnec/Game-Networking-Resources`:** Reproducible impairment testing with Linux `tc netem delay 40ms 10ms loss 2%` (always clean up `tc qdisc del dev eth0 root`).

---

## Direct Mapping to Codex Workstreams
| Workstream | Primary GitHub Repo Patterns to Apply |
|---|---|
| **WS1 (`gameserver/`)** | `agones` Counters/Lists + `reliable` wrap-around + `quilkin` edge filter order + `nakama` non-blocking async ban channel |
| **WS2 (`autoscaler-webhook/`)** | `agones` `FleetAutoscaleReview` contract + `client-go` `"resize"` subresource + `kubernetes/autoscaler` `AllocatedResources` tracking |
| **WS3 (`loadtest/bot_simulator/`)** | `reliable` 16-bit seq/ack bitfield + `Game-Networking-Resources` jitter/burst profiles (`96 Honest + 24 Cheaters`) |
| **WS4 (`scripts/analyze_results.py`)** | `agones` & `thundernetes` Prometheus metric semantics + TN1/TN2/TN3 95% CI comparison tables |
