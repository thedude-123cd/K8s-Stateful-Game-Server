# Low-Resource Stateful Game Server Orchestration & Defense-in-Depth Security on Kubernetes

Đề tài Nghiên cứu Khoa học (NCKH) & Thực chiến DevOps Security: **Nghiên cứu, tối ưu hóa tài nguyên và bảo mật đa tầng (*Defense-in-Depth*) cho hệ thống Máy chủ Game Trạng thái quy mô 120 CCU (30 phòng 2v2) kết hợp Nakama, Kubernetes (v1.35+ In-Place Pod Resize) và Agones Multi-Room Fleet trên hạ tầng cấu hình thấp.**

## Điểm nhấn Đóng góp Khoa học & Kỹ thuật
1. **Kiến trúc Tối ưu Cấu hình Thấp (< 2.5 GB RAM toàn cụm cho 120 CCU):** Kết hợp **Multi-Room Agones Pod** (`1 Pod = 6 phòng 2v2`, giảm từ 36 Pods xuống 6 Pods), giới hạn `GOMEMLIMIT`, và **Kubernetes v1.35+ `InPlacePodVerticalScaling`** (hạ nóng CPU Pod `Ready` xuống `10m` ngủ đông, nâng nóng lên `100m–250m` khi `Allocated` với `0%` restart).
2. **Authoritative Anti-Cheat 5 Bước & Weighted Strike Decay:** Kiểm duyệt gói tin nhị phân `20 Hz` (Sanity/`NaN` check → `sequence_number` Anti-Replay & Token-Bucket Rate Limit → Authoritative Kinematics/Cooldown & `OpServerReconcile` → Team 2v2 Fog-of-War/AoI chống Wallhack → Leaky-Bucket Strike Score chống kick oan khi mạng jitter).
3. **Zero-Trust Infrastructure Hardening:** Ingress `TLS 1.3` (`HTTPS`/`WSS`) + DoS Rate-Limiting, Calico `NetworkPolicy` Default-Deny (**khóa tuyệt đối cổng Nakama Console `7351`**, cô lập PostgreSQL `5432`), Pod Security `Restricted` (`non-root`, `readOnlyRootFilesystem`, `drop: ["ALL"]`), và quét lỗ hổng bằng `Trivy`.

## Cấu trúc Dự án
- `infra/windows/`: Script cấu hình `.wslconfig` tối ưu RAM, hướng dẫn chuyển Docker storage sang ổ `D:` và cài đặt công cụ (`Go`, `Kind`, `Helm`, `Trivy`).
- `infra/kind/` & `infra/platform/`: Cụm Kind K8s `v1.35.0` + Calico CNI + Helm values rút gọn RAM cho Agones & Prometheus/Grafana.
- `infra/k8s/`: Manifests Zero-Trust (`Namespace Restricted PSS`, `ResourceQuota`, `PostgreSQL 16 Alpine`, `Nakama Hardened`, `NetworkPolicy`, `Ingress TLS 1.3`).
- `nakama-backend/`: Cấu hình Nakama + Go Matchmaking/Allocator module gọi Agones `GameServerAllocation`.
- `gameserver/`: Go Multi-Room Authoritative GameServer (Agones SDK + Pipeline Anti-Cheat 5 bước) + Multi-stage Dockerfile.
- `autoscaler-webhook/`: Custom Webhook Autoscaler kết hợp In-Place Pod CPU Resizer.
- `demo-unity-bridge/`: Các C# script sạch cho Unity Client demo trực quan.
- `loadtest/` & `results/`: Bộ Bot Go giả lập 120 CCU (96 Honest Bots + 24 Cheat/Flood Bots) và kết quả CSV NCKH.

## Bắt đầu Nhanh (Phase 1)
Xem chi tiết trong `RESEARCH_GUIDE.md` hoặc chạy kiểm tra môi trường Windows cấu hình thấp:
```powershell
powershell -ExecutionPolicy Bypass -File .\infra\windows\setup-low-ram-env.ps1 -CheckOnly
```
