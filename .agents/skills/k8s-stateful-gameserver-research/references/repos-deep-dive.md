# Reference Deep Dive: 5 Open-Source Repositories for Stateful Game Server Orchestration

This reference summarizes the exact architectures, API schemas, metrics, and operational patterns distilled from the 5 target repositories for the Kubernetes Stateful Game Server NCKH & DevOps project.

---

## 1. Agones (`https://github.com/agones-dev/agones`)

### 1.1 Game Server Lifecycle & Sidecar SDK (`examples/simple-game-server/`)
Agones injects a lightweight **SDK sidecar** into every `GameServer` Pod. The game server process communicates over local gRPC/HTTP (`localhost:9357` gRPC / `localhost:9358` HTTP) to drive Kubernetes CRD state transitions:

```text
Scheduled -> RequestReady -> Ready() -> [Allocation] -> Allocated -> [Match Ends] -> Shutdown() -> Terminated
                                ^                             |
                                | (Health() ping every ~2s)   | (Protected from Scale-in & Rolling Update!)
```

- **`sdk.Ready()`**: Signals server has bound its UDP/WS port and is ready to accept players (`Ready` state).
- **`sdk.Health()`**: Periodic heartbeat stream; missing pings beyond `health.failureThreshold` marks the `GameServer` `Unhealthy` for automatic replacement.
- **`sdk.Allocate()`** (or external `GameServerAllocation` API): Marks Pod `Allocated`. **Crucial stateful guarantee:** Agones will NOT evict or terminate `Allocated` pods during `Fleet` scale-down or rolling updates (`RollingUpdate` creates a new `GameServerSet` for v2 while v1 `Allocated` pods drain naturally).
- **`sdk.Shutdown()`**: Cleanly terminates the `GameServer` Pod once the match finishes so Kubernetes reclaims resources.

### 1.2 Custom Webhook Autoscaler Contract (`examples/autoscaler-webhook/`)
Configured via `FleetAutoscaler` (`autoscaling.agones.dev/v1`):

```yaml
apiVersion: autoscaling.agones.dev/v1
kind: FleetAutoscaler
metadata:
  name: custom-predictive-autoscaler
spec:
  fleetName: stateful-game-server
  policy:
    type: Webhook
    webhook:
      service:
        name: custom-autoscaler-webhook
        namespace: default
        path: /scale
        port: 8000
  sync:
    type: FixedInterval
    fixedInterval:
      seconds: 15
```

Exact JSON / Go payload (`pkg/apis/autoscaling/v1/fleetautoscaler.go`):
```go
type FleetAutoscaleReview struct {
    Request  *FleetAutoscaleRequest  `json:"request"`
    Response *FleetAutoscaleResponse `json:"response"`
}

type FleetAutoscaleRequest struct {
    UID         types.UID            `json:"uid"`
    Name        string               `json:"name"`
    Namespace   string               `json:"namespace"`
    Status      agonesv1.FleetStatus `json:"status"` // Replicas, ReadyReplicas, ReservedReplicas, AllocatedReplicas
    Labels      map[string]string    `json:"labels,omitempty"`
    Annotations map[string]string    `json:"annotations,omitempty"`
}

type FleetAutoscaleResponse struct {
    UID      types.UID `json:"uid"`      // MUST echo Request.UID
    Scale    bool      `json:"scale"`    // false => keep current desired replicas
    Replicas int32     `json:"replicas"` // Target total Fleet replicas (Allocated + Dynamic Buffer)
}
```

**Algorithm Design Notes for Method 2 (Proposed Sliding Window Rate-of-Change Webhook):**
- Maintain a ring buffer of `(timestamp, allocated_replicas)` over window $W$ (e.g., last 60–120s).
- Compute allocation velocity $v = \frac{\Delta \text{Allocated}}{\Delta t}$ and optional positive acceleration $a = \frac{\Delta v}{\Delta t}$.
- Predict needed warm buffer ahead of pod cold-start time $T_{\text{cold}}$:
  $$\text{Buffer}_{\text{target}} = \text{clamp}\left(\lceil B_{\min} + \alpha \cdot \max(v, 0) \cdot T_{\text{cold}} + \beta \cdot \max(a, 0) \rceil,\; B_{\min},\; B_{\max}\right)$$
- **Safety-Gated Guardrails** (aligned with arXiv:2512.23415 & arXiv:2607.26503):
  - Fast scale-out (immediate when $v > 0$), slow scale-in (cooldown / stabilization window e.g. 60–90s) to prevent thrashing.
  - Never return `Replicas < Request.Status.AllocatedReplicas + B_min`.

### 1.3 Scheduling Strategies (`spec.scheduling`)
- **`Packed`**: Bin-packs `GameServer` pods onto the fewest Nodes first → maximizes idle Node consolidation & Cluster Autoscaler cost savings.
- **`Distributed`**: Spreads `GameServer` pods evenly across Nodes → lowers per-Node CPU contention and minimizes blast radius on Node failure.

### 1.4 Key Agones Prometheus Metrics
- `agones_fleets_replicas_count{name="<fleet>", type="allocated|ready|desired|total|reserved"}`
- `agones_gameservers_total{fleet_name="<fleet>", type="Ready|Allocated|Unhealthy|Shutdown"}`
- `agones_gameserver_allocations_total`
- `agones_gameserver_allocation_latency_duration_seconds_bucket` (compute P50/P95/P99 via `histogram_quantile`)

---

## 2. Open Match (`https://github.com/googleforgames/open-match`)

- **Core Architectural Lesson:** Strictly decouple **Matchmaking** (grouping players by skill/region/mode) from **Game Server Allocation** (reserving an actual Pod IP:Port).
- **Pipeline Roles:**
  1. **Frontend (Core):** Clients call `CreateTicket` / `GetTicket` / `DeleteTicket` (stored in Redis).
  2. **Match Function / MMF (Custom gRPC):** Queries tickets matching a `MatchProfile` and forms player groups (`Matches`).
  3. **Director (Custom):** Calls Backend `FetchMatches`, then requests an Agones `GameServerAllocation`, and calls `AssignTickets` with the returned `IP:Port`.
  4. **Agones (DGS Provider):** Purely manages Pod lifecycle, health, allocation, and scaling — zero matchmaking logic inside GameServer pods.
- **How to apply in our 12-week project:** Even without deploying full Open Match + Redis, our **Load Test Bot / Matchmaker stub** plays the exact **Director** role by calling the Agones Allocation endpoint (`GameServerAllocation`) cleanly decoupled from the GameServer binary.

---

## 3. Thundernetes (`https://github.com/playfab/thundernetes`)

- **Role in NCKH:** Primary architectural comparison against Agones in Chapter 1 & Chapter 2 (Microsoft Azure PlayFab's Kubernetes GameServer Operator).
- **Key Concepts to Contrast:**
  - Uses `GameServerBuild` + `standingBy` pool (conceptually equivalent to Agones `Fleet` + `Ready` buffer) and transitions `StandingBy -> Active`.
  - Includes an **experimental intelligent `standingBy` forecaster** that predicts upcoming demand from historical metrics rather than static buffer thresholds — directly validates the motivation for our Custom Webhook Autoscaler.
- **Observability Pattern to Reuse:**
  - Controller Manager metrics (`:8080/metrics`) + NodeAgent pod-state metrics (`:56001/metrics`) scraped via Prometheus Operator `ServiceMonitor` and visualized in Grafana state-transition panels (`StandingBy`, `Active`, `Allocated`, `Unhealthy`).

---

## 4. AWS Guidance for Agones + Open Match on EKS (`aws-solutions-library-samples/...`)

- **Production IaC Structure to Mirror:**
  - Split infrastructure into two layers:
    1. `infra/cluster/` — Cluster provisioning (Kind/K3s config locally, or Terraform EKS + VPC on cloud).
    2. `infra/platform/` (equivalent to `terraform/intra-cluster`) — Helm releases for Agones, kube-prometheus-stack (Prometheus + Grafana), Argo CD, and our Custom Webhook Autoscaler.
- **Operational Best Practices Borrowed:**
  - Isolate Agones system pods (`agones-system`) from GameServer worker nodes via Kubernetes `taints`/`tolerations` and `nodeSelector` (e.g., `agones.dev/agones-gameserver=true`) so heavy game traffic never starves the Agones controller or Prometheus.
  - Manage Fleet updates declaratively via **Helm Charts + Argo CD** for auditable, reproducible GitOps rollouts.

---

## 5. Game Networking Resources (`https://github.com/miwarnec/Game-Networking-Resources`)

- **Network Impairment Tools for Extended QoE Evaluation:**
  - **Linux (`tc netem`)**: Inject synthetic latency, jitter, and UDP packet loss inside Kind/K3s worker nodes or load-test containers:
    ```bash
    # Example: add 40ms +/- 10ms jitter and 1% packet loss on eth0
    tc qdisc add dev eth0 root netem delay 40ms 10ms loss 1%
    # Cleanup:
    tc qdisc del dev eth0 root
    ```
  - **Windows (`clumsy`)**: Interactive WinDivert-based tool for testing Windows clients under lag, drop, out-of-order, or throttled connections.
- **Use in NCKH:** Optional stress-test appendix showing how UDP heartbeat/health thresholds and player disconnect rates behave under degraded networks.
