---
trigger: glob
globs: "*.yaml, *.yml, Dockerfile, *.go, *.cs, *.sh, Makefile"
description: "Chuẩn viết Kubernetes/Agones manifests, Dockerfile, Go GameServer/Webhook, Fedora scripts và Unity C# bridge cho đề tài NCKH."
---

# Kubernetes, Agones, Nakama & Anti-Cheat Coding Standards
- **Tối ưu Cấu hình Thấp & Pod Down-scaling:** Mọi Container spec bắt buộc khai báo chặt `resources.requests` và `resources.limits` (CPU & Memory), đặt `GOMEMLIMIT` cho Go binaries, ưu tiên mô hình **Multi-Room Agones Pod (`6 phòng 2v2 / Pod`)** và tận dụng **K8s v1.35+ `InPlacePodVerticalScaling`** (`pods/resize`) để hạ nóng CPU khi Pod ở trạng thái `Ready`.
- **Pod Security `Restricted` & Container Hardening:** Mọi Dockerfile phải dùng multi-stage build, ghim cứng version/digest (cấm dùng `:latest`), chạy non-root (`UID 65532`), bật `readOnlyRootFilesystem: true`, `allowPrivilegeEscalation: false`, `capabilities.drop: ["ALL"]`, `seccompProfile: RuntimeDefault`, `automountServiceAccountToken: false` (trừ Pod cần RBAC), và quét sạch `HIGH/CRITICAL` bằng `Trivy`.
- **Zero-Trust Network & Bảo vệ Nakama/DB:** Bắt buộc dùng CNI thực thi `NetworkPolicy` (Calico/Cilium/K3s — không dùng `kindnet` mặc định khi test bảo mật). Chỉ mở cổng Nakama `7350` qua Ingress `TLS 1.3` (`HTTPS`/`WSS`) có Rate-Limiting; **cấm tuyệt đối mở cổng Admin Console `7351` và PostgreSQL `5432` ra Internet**. Tuyệt đối không gọi SQL/DB bên trong vòng lặp `MatchLoop` (`20 Hz`).
- **Pipeline Anti-Cheat 5 Bước & Chuẩn Gói tin:** Cấm dùng chế độ *Relayed / Client-Authoritative*. Mọi gói tin trong trận (`< 1200 bytes` binary) phải đi qua đủ 5 bước trước khi broadcast: (1) Schema/Bounds & `NaN`/`Inf` check, (2) `sequence_number` Anti-Replay & Per-Player Token-Bucket Rate Limit, (3) Authoritative Kinematics/Cooldown & `OpServerReconcile`, (4) Team 2v2 AoI/Fog-of-War Selective Broadcast (chống Wallhack), (5) Leaky-Bucket Weighted Strike Score có Time Decay (chống kick oan khi mạng jitter).
- **Vệ sinh Repo & Secrets:** Không hardcode khóa bí mật của Nakama/Postgres vào Git (dùng K8s `Secret`). Trong `demo-unity-bridge/` chỉ chứa file `.cs` thuần (tuyệt đối không đưa `Library/`, `Temp/`, `Obj/` vào repo).
