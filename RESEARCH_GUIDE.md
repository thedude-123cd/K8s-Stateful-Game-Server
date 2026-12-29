# ĐỀ TÀI NGHIÊN CỨU KHOA HỌC & LỘ TRÌNH HỌC DEVOPS
## Điều phối và Tự động Co giãn Máy chủ Game Trạng thái (Stateful Game Server) trên Kubernetes

> [!NOTE]
> Tài liệu này kết hợp trọn vẹn đặc tả đề tài của bạn với kiến thức kỹ thuật đã nghiên cứu trực tiếp từ 5 repository mã nguồn mở chuẩn công nghiệp. Đồng thời, toàn bộ quy tắc Mentor DevOps và kiến thức nền đã được nạp vào **Global Antigravity Skill** (`k8s-stateful-gameserver-research`) để Agent tự động áp dụng trong mọi phiên làm việc sau này.

---

## 1. Tổng quan Bài toán & Kiến trúc Hệ thống

### 1.1. Tại sao Kubernetes HPA mặc định thất bại với Stateful Game Server?
| Khía cạnh | Stateless Web App (HPA mặc định) | Stateful Game Server (Agones + Proposed Webhook) |
|---|---|---|
| **Tắt Pod khi Scale-in / Rolling Update** | Tắt Pod bất kỳ, request mới tự chuyển sang Pod khác | **Cấm tắt** Pod đang `Allocated` (đang có người chơi trong trận) → tránh rớt trận giữa chừng |
| **Tín hiệu co giãn** | Reactive theo `% CPU / RAM` trung bình | Theo **tốc độ cấp phát phòng (`AllocatedReplicas`)** & lượng máy chủ chờ ấm (`Ready` buffer) |
| **Đột biến tải (*Flash Crowd*)** | Chịu trễ nhẹ vài giây | Pod *Cold Start* làm hỏng trải nghiệm ghép trận (*Allocation Failure* / tăng *P99 Latency*) |

### 1.2. Kiến trúc tổng thể (Blueprint)
```mermaid
flowchart LR
    Bots["Load Test Bots (Go/k6)\nFlash Crowd & Periodic"] -->|"1. Request Match"| Alloc["Matchmaker Stub / Director\n(Open Match Pattern)"]
    Alloc -->|"2. GameServerAllocation"| Agones["Agones Controller\n(Fleet + GameServerSet)"]
    Agones -->|"3. FixedInterval HTTP POST\nFleetAutoscaleReview"| Webhook["Custom Webhook Autoscaler\n(Sliding Window Rate-of-Change\n+ Cooldown Guardrails)"]
    Webhook -->|"4. FleetAutoscaleResponse\n(scale, target replicas)"| Agones
    Agones -->|"5. Manage Pods\n(Packed vs Distributed)"| Pods["Stateful GameServer Pods\n(Go Headless + Agones SDK\nReady/Health/Allocate/Shutdown)"]
    Bots <-->|"6. UDP / WebSocket Match (T sec)"| Pods
    GitHub["GitHub Actions CI"] -->|"Build & Push Image"| Helm["Helm Chart + Argo CD\n(Zero-Downtime Rollout v1 -> v2)"]
    Helm --> Agones
    Agones -->|"Metrics"| Prom["Prometheus"]
    Pods -->|"cAdvisor/Node Metrics"| Prom
    Prom --> Graf["Grafana Dashboards\n(NCKH Charts)"]
```

---

## 2. Kiến thức Kỹ thuật Chắt lọc từ 5 Repository Mã nguồn mở

### 2.1. Agones (`agones-dev/agones`) — Nền tảng lõi
- **Vòng đời Pod với Agones SDK (`examples/simple-game-server/`):**
  - Agones tự gắn sidecar SDK vào mỗi Pod (`localhost:9357` gRPC / `:9358` HTTP).
  - Chuỗi trạng thái chuẩn: `Scheduled` → `RequestReady` → `sdk.Ready()` → **`Ready`** → `GameServerAllocation` → **`Allocated`** (được bảo vệ tuyệt đối khỏi Scale-in và Rolling Update!) → hết trận gọi `sdk.Shutdown()` → Pod tự hủy.
  - `sdk.Health()` gửi ping định kỳ; quá ngưỡng không phản hồi sẽ chuyển `Unhealthy` và được thay thế tự động.
- **Hợp đồng API cho Custom Webhook Autoscaler (`examples/autoscaler-webhook/`):**
  - Agones `FleetAutoscaler` gửi HTTP POST JSON `FleetAutoscaleReview` mỗi chu kỳ `fixedInterval` (ví dụ `15s`–`30s`):
    - **`Request`**: chứa `uid`, `name`, `namespace`, và `status` (`replicas`, `readyReplicas`, `allocatedReplicas`, `reservedReplicas`).
    - **`Response`**: bắt buộc trả lại đúng `uid`, cờ `scale: bool`, và `replicas: int32` (tổng số replica mong muốn = `Allocated + Dynamic Buffer`).
- **Thuật toán đề xuất (Sliding Window Rate-of-Change + Safety Guardrails):**
  - Lưu lịch sử `(t, allocatedReplicas)` trong cửa sổ trượt $W$ giây, tính tốc độ cấp phát $v = \frac{\Delta \text{Allocated}}{\Delta t}$ và gia tốc dương $a = \frac{\Delta v}{\Delta t}$.
  - Dự báo buffer đón đầu thời gian khởi tạo Pod $T_{\text{cold}}$:
    $$\text{Buffer}_{\text{target}} = \text{clamp}\left(\lceil B_{\min} + \alpha \cdot \max(v, 0) \cdot T_{\text{cold}} + \beta \cdot \max(a, 0) \rceil,\; B_{\min},\; B_{\max}\right)$$
  - Áp dụng **Scale-out nhanh / Scale-in có Cooldown** (tham chiếu arXiv:2512.23415 & arXiv:2607.26503) để triệt tiêu dao động (*thrashing*) và luôn giữ `replicas >= allocatedReplicas + B_min`.
- **Chiến lược lập lịch (`spec.scheduling`):** `Packed` (dồn Pod tối đa vào ít Node để tiết kiệm chi phí & dễ tắt Node rỗng) vs `Distributed` (rải đều Pod trên mọi Node để giảm tranh chấp CPU & tăng chịu lỗi).

### 2.2. Open Match (`googleforgames/open-match`) — Tách rời Matchmaking & Allocation
- Tách kiến trúc thành 4 thành phần rõ ràng: **Frontend** (nhận `Ticket` từ client), **Match Function / MMF** (gom nhóm người chơi theo luật), **Director** (gọi `FetchMatches` → xin phòng từ Agones → gắn `IP:Port` vào `AssignTickets`), và **Agones** (chỉ lo vòng đời & co giãn GameServer).
- **Ứng dụng vào đồ án:** Load-test client sẽ đóng vai trò **Director tối giản** gọi `GameServerAllocation`, giữ Game Server hoàn toàn sạch khỏi logic ghép trận.

### 2.3. Thundernetes (`playfab/thundernetes`) — Đối chiếu Kiến trúc & Giám sát
- Giải pháp mã nguồn mở của Microsoft Azure PlayFab tương đương Agones: dùng khái niệm `standingBy` (tương đương `Ready` buffer) và chuyển `StandingBy -> Active`.
- **Điểm đắt giá cho Chương 1 & 2 NCKH:** Thundernetes có module thử nghiệm *intelligent `standingBy` server count forecaster* (dự báo tải để điều chỉnh pool chờ) — là luận cứ thực tiễn cực mạnh chứng minh xu hướng *Predictive Buffer* vượt trội hơn buffer tĩnh.
- Tham khảo chuẩn tách endpoint Prometheus (`Controller Manager :8080/metrics` + `NodeAgent :56001/metrics`) qua `ServiceMonitor` của `kube-prometheus-stack` và bố cục dashboard Grafana theo trạng thái vòng đời server.

### 2.4. AWS Guidance: Agones + Open Match on EKS (`aws-solutions-library-samples/...`)
- Học cách tổ chức IaC 2 tầng sạch sẽ:
  1. `infra/cluster/` — Dựng cụm K8s (Kind/K3s cho local; Terraform EKS + VPC cho cloud).
  2. `infra/platform/` — Cài đặt các add-on nền tảng qua **Helm Charts** (Agones, Prometheus/Grafana, Argo CD, Custom Webhook).
- **Best practice vận hành:** Tách Node chạy hệ thống (`agones-system`, monitoring) khỏi Node chạy GameServer bằng Kubernetes `taints` / `tolerations` và `nodeSelector`.

### 2.5. Game Networking Resources (`miwarnec/Game-Networking-Resources`)
- Dùng cho phần mở rộng kiểm thử chịu lỗi mạng:
  - **Linux (`tc netem`)**: giả lập trễ/jitter/mất gói UDP ngay trên node/container (`tc qdisc add dev eth0 root netem delay 40ms 10ms loss 1%`).
  - **Windows (`clumsy`)**: giả lập mạng yếu khi test client cục bộ.

---

## 3. Thiết kế 3 Thực nghiệm Đối chiếu & Công thức Đo đạc (Prometheus / PromQL)

| Thực nghiệm | Nhóm đối chiếu | Mục tiêu chứng minh |
|---|---|---|
| **TN1 — Autoscaling** | `K8s CPU HPA` (Baseline) vs `Agones Static Buffer` vs `Custom Webhook (Proposed)` | Giảm *Allocation Failure Rate* & *P99 Latency* khi *Flash Crowd*, đồng thời giảm *Idle Resource Waste* khi thấp điểm |
| **TN2 — Scheduling** | `Packed` vs `Distributed` | Định lượng đánh đổi giữa mật độ gom Node (tiết kiệm tài nguyên) và độ ổn định CPU / độ trễ trận đấu |
| **TN3 — Zero-Downtime Rollout** | Rolling Update `v1 → v2` qua GitHub Actions + Helm + Argo CD dưới tải bot liên tục | Chứng minh `Mid-Match Disconnect Rate = 0%` (trận v1 kết thúc tự nhiên, trận mới tự sang v2) |

### Ánh xạ 4 Chỉ số Đánh giá sang Metric thực tế
1. **`Allocation Failure Rate (%)`**: đếm tỷ lệ request lỗi (`HTTP != 200` / không còn `Ready` server) trên tổng request từ Load Test script.
2. **`Allocation Latency (P50 / P95 / P99, ms)`**:
   ```promql
   histogram_quantile(0.95, sum(rate(agones_gameserver_allocation_latency_duration_seconds_bucket[1m])) by (le)) * 1000
   ```
3. **`Idle Resource Waste (%)`**:
   ```promql
   sum(agones_fleets_replicas_count{type="ready"}) / clamp_min(sum(agones_fleets_replicas_count{type="total"}), 1) * 100
   ```
   *(kết hợp tỷ lệ `container_cpu_usage_seconds_total` so với `kube_pod_container_resource_requests`)*
4. **`Mid-Match Disconnect Rate (%)`**: đếm số bot bị rớt kết nối UDP/WS trước thời lượng trận $T$ giây trong suốt quá trình Scale-in và Rollout v1 → v2.

---

## 4. Cấu trúc Thư mục Đề xuất & Lộ trình 12 Tuần

```text
stateful-gameserver-k8s/
├── AGENTS.md                     # Copy từ phần Nguyên tắc làm việc + Skill
├── Makefile                      # Lệnh 1-click: cluster-up, deploy, exp1, exp2, exp3, clean
├── gameserver/                   # Go headless server + Agones SDK + Multi-stage Dockerfile
├── autoscaler-webhook/           # Custom Go/Python FleetAutoscaler Webhook + unit tests
├── charts/gameserver-fleet/      # Helm Chart (Fleet, FleetAutoscaler, ServiceMonitor)
├── gitops/argocd/                # Argo CD Application manifests cho Zero-Downtime Rollout
├── infra/
│   ├── kind-config.yaml          # Multi-node Kind cluster (control-plane + system + game workers)
│   └── install-platform.sh       # Cài Agones, kube-prometheus-stack, Argo CD qua Helm
├── observability/grafana/        # JSON Dashboards xuất biểu đồ cho báo cáo NCKH
└── loadtest/                     # Bot Go/k6 sinh tải Periodic + Flash Crowd + xuất CSV/JSON
```

| Giai đoạn | Tuần | Mục tiêu bàn giao (Deliverables) |
|---|---|---|
| **P1: Nền tảng & Container** | Tuần 1–2 | Dựng Go headless Game Server tích hợp Agones SDK; Multi-stage Distroless Dockerfile (non-root); dựng cụm Kind đa node (`Makefile`). |
| **P2: Agones & Observability** | Tuần 3–4 | Cài Agones + `kube-prometheus-stack`; triển khai `Fleet` + `GameServerAllocation`; dựng Grafana Dashboard theo dõi 4 chỉ số đánh giá. |
| **P3: Custom Webhook Autoscaler** | Tuần 5–7 | Viết dịch vụ Webhook nhận `FleetAutoscaleReview`; cài đặt thuật toán Sliding Window Rate-of-Change + Cooldown Guardrails; viết unit test mô phỏng Flash Crowd. |
| **P4: CI/CD GitOps & Load Test** | Tuần 8–9 | Thiết lập GitHub Actions + Helm Chart + Argo CD; viết bộ Bot Load Test sinh tải chuẩn lặp lại (Periodic + Flash Crowd) và tự xuất CSV kết quả. |
| **P5: Chạy 3 Thực nghiệm & Phân tích** | Tuần 10–11 | Chạy tối thiểu 3–5 lần lặp mỗi kịch bản (TN1, TN2, TN3); tổng hợp P50/P95/P99, đồ thị so sánh đối chiếu & kiểm định thống kê. |
| **P6: Báo cáo NCKH & Bảo vệ** | Tuần 12 | Hoàn thiện báo cáo khoa học (trích dẫn đầy đủ 8 bài báo mục 6), đóng gói repo tái lập 100% (`reproducible artifact`) & slide demo live. |

---

## 5. Danh mục 8 Tài liệu Khoa học Nền tảng (Literature Review)
1. **Gao et al. (2023)**, *IEEE TSC 16(3)* — Dự báo LSTM + gom máy chủ tiết kiệm 42.5%–44.8% năng lượng so với static over-provisioning.
2. **Zhao et al. (2021)**, *ACM TOMM 17(2)* — Tối ưu hóa tiến hóa cho bài toán cấp phát máy chủ đồng thời khi nhiều người chơi đăng nhập cùng lúc.
3. **Gao et al. (2019)**, *IEEE Access 7* — Cơ sở mô hình hóa chi phí cấp phát gắn với QoE trên hạ tầng phân tán.
4. **MS2M (2025)**, *arXiv:2509.05794* — Thách thức workload Stateful trên K8s và di trú Pod dựa trên checkpointing.
5. **SHADOW (2026)**, *arXiv:2603.25484* — Chuyển giao không gián đoạn cho StatefulSet (hướng phát triển mở rộng).
6. **SLO-Driven & Cost-Aware Autoscaling (2025)**, *arXiv:2512.23415* — Kiến trúc co giãn theo SLO và cơ chế guardrail (stabilization/cooldown) chống thrashing.
7. **Predictive Autoscaling Taxonomy (2026)**, *arXiv:2606.07046* — Hệ thống hóa Predictive Autoscaling dùng Kubernetes CRD và Operator reconciliation.
8. **Safety-Gated Autoscaling (2026)**, *arXiv:2607.26503* — Nhược điểm độ trễ của Reactive Autoscaling so với Predictive và lớp bảo vệ đa tầng.
