# ĐẶC TẢ ĐỀ TÀI NCKH & KIẾN TRÚC HỆ THỐNG (HƯỚNG B TỐI ƯU CẤU HÌNH THẤP)
## Điều phối Tiết kiệm Tài nguyên & Bảo mật Đa tầng cho Stateful Game Server (120 CCU / 30 Phòng 2v2) với Nakama, Kubernetes & Agones

---

## 1. Đặt Vấn đề & Giá trị Đóng góp của Đề tài NCKH

Triển khai kiến trúc chuẩn công nghiệp gồm **Backend/Matchmaking (Nakama)** tách rời **Dedicated Game Server (Kubernetes + Agones)** thường tiêu tốn lượng RAM rất lớn do chi phí vỏ container và sidecar nhân lên theo từng phòng đấu (`1 Pod = 1 Match`), đồng thời dễ tổn thương trước gian lận gói tin (*Speedhack, Replay, NaN poisoning, Wallhack*) và tấn công hạ tầng (*lộ cổng quản trị `7351`, DoS, lateral movement vào Database*).

Đề tài giải quyết trọn vẹn bài toán trên **máy chủ/laptop cấu hình giới hạn (~4.8 GB RAM khả dụng)** cho quy mô **120 người chơi đồng thời (30 phòng 2v2 ở nhịp `20 Hz`)** thông qua 3 đóng góp kỹ thuật định lượng được:

1. **Tối ưu mật độ & Co giãn Pod hai chiều (Horizontal + In-Place Vertical Down-scaling):**
   - Thiết kế **Multi-Room Agones Pod** (`6 phòng 2v2 / Pod` = 24 người chơi/Pod) kết hợp ép `GOMEMLIMIT` và tinh chỉnh Control Plane, giảm số lượng Pod vận hành từ `36 Pods` xuống **`2 → 6 Pods`** (tiết kiệm **> 80% RAM**).
   - Ứng dụng tính năng GA của Kubernetes `v1.35+` (**`InPlacePodVerticalScaling`**): tự động hạ nóng CPU của Pod ở trạng thái chờ (`Ready`) xuống mức ngủ đông (`10m` request / `40m` limit) và nâng nóng lên mức chiến đấu (`80m` request / `250m` limit) ngay khi chuyển sang `Allocated` mà **không khởi động lại Pod (`0%` disconnect)**.
   - Kết hợp **Custom Webhook `FleetAutoscaler`** dự báo tốc độ lấp đầy slot phòng để mở rộng Pod trước khi cạn buffer.
2. **Pipeline Kiểm duyệt Chống Hack/Cheat 5 Bước (Application Layer):**
   - Loại bỏ hoàn toàn mô hình *Client-Authoritative / Relayed*; xử lý `MatchLoop` (`20 Hz`) trên gói nhị phân `< 1200 bytes` qua 5 chốt chặn:
     1. *Zero-Trust Binary Schema & `NaN`/`Inf` Sanity Check*.
     2. *`sequence_number` Anti-Replay & Per-Player Token-Bucket Rate Limiting*.
     3. *Authoritative Kinematics, Cooldown/Mana Check & `OpServerReconcile`*.
     4. *Team 2v2 Fog-of-War / AoI Selective Broadcast* (triệt tiêu dữ liệu thừa chống Wallhack ESP).
     5. *Leaky-Bucket Weighted Strike System có Time Decay* (phân biệt thông minh lag/jitter Wi-Fi với hành vi hack thật, giảm tỷ lệ kick oan về `0%`).
3. **An ninh Hạ tầng Defense-in-Depth (Infrastructure Layer):**
   - Mã hóa biên **TLS 1.3 (`HTTPS`/`WSS`)** kèm Rate-Limiting chống DoS tại Ingress.
   - Mạng **Zero-Trust `NetworkPolicy`** trên Calico CNI: `default-deny-all`, chỉ mở cổng Game `7350` từ Ingress vào Nakama, **chặn tuyệt đối cổng Admin Console `7351`**, và cô lập PostgreSQL `5432` chỉ nhận kết nối từ Nakama.
   - Container & Pod đạt chuẩn **Pod Security Standards `Restricted`** (`non-root UID 65532`, `readOnlyRootFilesystem: true`, `capabilities.drop: ["ALL"]`, `automountServiceAccountToken: false`), kiểm định CVE & IaC bằng **`Trivy`**.

---

## 2. Sơ đồ Kiến trúc Tổng thể & Ranh giới Bảo mật (Trust Boundaries)

```mermaid
flowchart TB
    subgraph Zone0["Zone 0: Untrusted Internet (120 CCU = 30 Rooms 2v2)"]
        Unity["Unity Demo Client & 96 Honest Bots\n(Jitter / Burst Simulation)"]
        Cheat["24 Malicious / Cheat / Flood Bots\n(NaN, Replay, Speedhack, Wallhack, Auth Flood)"]
    end

    subgraph Zone1["Zone 1: K8s Edge DMZ (ingress-nginx)"]
        Ing["Ingress Controller (TLS 1.3 HTTPS/WSS)\nAuth RPS & Conn/IP Rate-Limiting\nBlocks Port 7351 Console Completely"]
    end

    subgraph Zone2["Zone 2: Zero-Trust Backend (ns: game-backend | PSS: Restricted)"]
        Nakama["Nakama Server Pod (Non-Root, ReadOnlyFS)\nJWT Auth + 2v2 Matchmaker + Ban Audit\nPort 7350 (Game) | Port 7351 (ClusterIP Blocked)"]
        PG[("PostgreSQL 16 Alpine\n(120MB Low-RAM Tuned)\nNetPol: ONLY from Nakama:5432")]
    end

    subgraph Zone3["Zone 3: Agones Multi-Room Game Fleet (ns: game-fleet | PSS: Restricted)"]
        Agones["Agones Controller + Custom Webhook Autoscaler\n+ In-Place Pod CPU Resizer (pods/resize)"]
        DGS1["Go Multi-Room GameServer Pod #1..5 (Allocated)\n6 Rooms x 2v2 | CPU Boosted 80m-250m\n5-Step Anti-Cheat MatchLoop (20 Hz Binary UDP)"]
        DGS2["Go Multi-Room GameServer Pod #6 (Ready Buffer)\n0 Rooms | CPU Hibernated 10m-40m"]
    end

    subgraph Zone4["Zone 4: Lean Observability (ns: monitoring)"]
        Prom["Lean Prometheus + Grafana (< 380MB RAM)\nAutoscaling, Pod Resize, Anti-Cheat & Ingress 429 Metrics"]
    end

    Unity & Cheat -->|"1. HTTPS/WSS (TLS 1.3 :443)"| Ing
    Ing -->|"2. NetPol Allow TCP :7350"| Nakama
    Nakama -->|"3. Async Auth/Ban SQL :5432"| PG
    Nakama -->|"4. RBAC GameServerAllocation"| Agones
    Agones -->|"5. Manage & In-Place Resize"| DGS1 & DGS2
    Unity & Cheat <-->|"6. Direct hostPort Binary UDP (7000-7019)\nTicket-Authenticated"| DGS1
    Nakama & Agones & DGS1 & Ing -.->|"7. Scrape :9100 /metrics"| Prom
```

---

## 3. Thiết kế 3 Thực nghiệm Đối chiếu Định lượng (NCKH cho 1 Người)

| Thực nghiệm | Baseline (Đối chứng) | Proposed (Đề xuất) | Bộ chỉ số đo đạc (Prometheus / CSV / Trivy) |
|---|---|---|---|
| **TN1 — Tối ưu Tài nguyên & Co giãn trên Cấu hình Thấp** | `1-Room/Pod` cố định CPU/RAM + Static Buffer (hoặc K8s CPU HPA) | **`Multi-Room (6 phòng/Pod)` + `GOMEMLIMIT` + `In-Place CPU Resize` + Predictive Webhook** | Tổng RAM tiêu thụ toàn cụm (`MB`), Idle CPU Request Waste (`%`), Allocation Latency P50/P95/P99 (`ms`), Allocation Failure Rate (`%`) |
| **TN2 — Hiệu quả & Overhead của Anti-Cheat 5 Bước** | Relayed / Naive Server (không lọc AoI, hoặc *Hard-Threshold Kick* khi lệch vị trí) | **5-Step Authoritative Pipeline + Team AoI Filter + Weighted Strike Decay** | Malicious Packet Rejection Rate (`%`), Wallhack Exposure (`%`) & Bandwidth Saved (`%`), **False-Positive Kick Rate (`%`) dưới mạng Jitter**, `MatchLoop` Latency ($\mu\text{s}$) |
| **TN3 — Bảo mật Hạ tầng Defense-in-Depth & Chống DoS** | Deployment K8s mặc định (HTTP/WS thuần, không `NetworkPolicy`, container root) | **Hardened Zero-Trust Stack** (TLS 1.3, Calico `NetworkPolicy`, PSS `Restricted`, Ingress Rate-Limit, `Trivy`) | Số CVE/Misconfig giảm trên `Trivy`, Lateral Movement Block Rate vào cổng `7351` & `5432` (`100%`), TLS 1.3 RTT Overhead (`ms`), Mid-Match Disconnect Rate khi bị Auth Flood (`0%`) |

---

## 4. Kế hoạch Triển khai 4 Phase

- **Phase 1 (Hiện tại — Môi trường Cấu hình Thấp & Hạ tầng K8s Zero-Trust):**
  - Thiết lập `.wslconfig` (`memory=3840MB`, swap trên ổ `D:`), kiểm tra/cài đặt `Go`, `Kind`, `Helm`, `Trivy`.
  - Dựng cấu hình cụm `Kind v1.35.0` + **Calico CNI** + Helm values rút gọn RAM cho **Agones** & **Prometheus/Grafana**.
  - Áp dụng `Namespace Restricted PSS`, `ResourceQuota`, `PostgreSQL 16 Alpine`, `Nakama Hardened`, 5 `NetworkPolicy` Zero-Trust và `Ingress TLS 1.3` có Rate-Limiting.
- **Phase 2 (Nakama Matchmaker/Allocator + Go Multi-Room GameServer & Anti-Cheat 5 Bước):**
  - Viết module Nakama ghép trận 2v2 & xin slot phòng từ Agones kèm `JoinToken` HMAC chống giả mạo kết nối UDP.
  - Viết `gameserver/` Go hỗ trợ `6 phòng 2v2 / Pod`, giao thức nhị phân `20 Hz`, trọn bộ **5 bước Anti-Cheat** và đóng gói Multi-stage `Dockerfile` quét sạch bằng `Trivy`.
- **Phase 3 (Custom Webhook Autoscaler + In-Place Pod Resizer + 120-Bot Simulator):**
  - Viết `autoscaler-webhook/` co giãn số Pod theo tốc độ cấp phát slot và gọi `pods/resize` hạ/nâng nóng CPU cho Pod `Ready` vs `Allocated`.
  - Viết `loadtest/` (96 Honest Bots có Jitter + 24 Cheat/Flood Bots) và cấu hình Grafana Dashboard + `demo-unity-bridge/`.
- **Phase 4 (Chạy Thực nghiệm TN1–TN3 & Tổng hợp Báo cáo NCKH):**
  - Chạy lặp lại tự động qua scripts/`Makefile`, xuất CSV và bảng đối chiếu định lượng.

---

## 5. Danh mục 11 Tài liệu Khoa học Nền tảng
1. **Gao et al. (2023)**, *IEEE TSC 16(3)* — Dự báo tải động & gom cụm tiết kiệm 42.5%–44.8% tài nguyên so với cấp phát tĩnh.
2. **Zhao et al. (2021)**, *ACM TOMM 17(2)* — Tối ưu chi phí & độ trễ cấp phát máy chủ đồng thời khi bùng nổ đăng nhập.
3. **Gao et al. (2019)**, *IEEE Access 7* — Mô hình hóa chi phí cấp phát máy chủ gắn với QoE người chơi.
4. **MS2M (2025)**, *arXiv:2509.05794* — Thách thức điều phối workload Stateful trên Kubernetes.
5. **SHADOW (2026)**, *arXiv:2603.25484* — Chuyển giao phiên không gián đoạn cho tải Stateful trên Kubernetes.
6. **SLO-Driven & Cost-Aware Autoscaling (2025)**, *arXiv:2512.23415* — Co giãn theo SLO kèm cơ chế stabilization/cooldown chống dao động.
7. **Predictive Autoscaling Taxonomy (2026)**, *arXiv:2606.07046* — Phân loại kiến trúc Predictive Autoscaling dùng CRD & Operator trên K8s.
8. **Safety-Gated Autoscaling (2026)**, *arXiv:2607.26503* — Khoảng trễ của Reactive Autoscaling và cơ chế bảo vệ đa tầng.
9. **Claypool & Claypool (2006)**, *Communications of the ACM 49(11)* — Ngưỡng nhạy cảm độ trễ theo hành động người chơi trong game trực tuyến.
10. **Bernier (2001)**, *GDC / Valve* — Thiết kế giao thức Client/Server Authoritative, Delta Compression, Prediction & Server Reconciliation.
11. **Boulanger, Kienzle & Verbrugge (2006)**, *ACM SIGCOMM NetGames* — Thuật toán Interest Management (AoI) giảm băng thông và chống lộ thông tin ngoài tầm nhìn.
