# Bảng Công việc Cần Làm Tiếp theo (Roadmap Phase 2 -> Phase 4)

**Dự án:** Stateful Game Server Security & Low-Resource Kubernetes Orchestration (`120 CCU = 30 phòng 2v2`, ngân sách RAM cụm `< 2.5 GB`)
**Ngày cập nhật:** 2027-01-01

| Ưu tiên | Hạng mục công việc | Phụ trách | Lệnh / Tiêu chí kiểm chứng | Trạng thái |
|---|---|---|---|---|
| **P0** | **Hoàn tất `gameserver/` Multi-Room 6x2v2 + Anti-Cheat 5 bước + TC01 fix** (`MsgInvalid(0)` rejected) | **Codex CLI (`kimi-backup`)** | `go vet ./...; go test -count=1 ./...` (**7/7 PASS**, `protocol` **12/12 PASS**), merge về `develop` (`89e9266`) | **Hoàn thành** |
| **P0** | **Đóng gói `gameserver/` Multi-stage Distroless** (`15.4 MB`, `UID 65532`) + quét CVE + CycloneDX SBOM | **Antigravity** | `trivy image --severity HIGH,CRITICAL` (**`0` lỗ hổng**), SBOM tại `results/security/gameserver-sbom.cdx.json` | **Hoàn thành** |
| **P0** | **Xây dựng `nakama-backend/`** (`kid`/`jti` `JoinToken` HMAC, `ban` Cross-Match store, Agones `Counters` Allocator, `matchmaker` Director, `Dockerfile`) | **Antigravity** | `go test -count=1 -v ./...` (**3/3 PASS**), `trivy config nakama-backend` (**`0` lỗi**) | **Hoàn thành** |
| **P1** | **Xây dựng `autoscaler-webhook/`** (Sliding Window + Cooldown Guardrails + Proportional `pods/resize` `10m+15m*k` + `06-autoscaler-webhook.yaml` + `Dockerfile`) | **Antigravity** | `go vet ./...; go test -count=1 -v ./...` + `trivy config/image` (**`0` lỗi**) | **Hoàn thành** |
| **P1** | **Hiệu chỉnh `loadtest/bot_simulator/` về đúng `120` bots (`96 Honest / 24 Cheaters`)** | **Antigravity** | `go vet`, `go build`, chạy thử xác nhận `96 (80.0%) / 24 (20.0%)` | **Hoàn thành** |
| **P1** | **Hoàn thiện `demo-unity-bridge/` (4 C# scripts), Grafana Dashboard (6 panels), `verify-zerotrust.ps1` & Hiệu chỉnh 3 luận điểm `LEARNING_LOG.md`** | **Antigravity** | JSON valid, `verify-zerotrust.ps1 -DryRun` PASS, `7/7` YAML `infra/k8s/` `Trivy` **`0` lỗi** | **Hoàn thành** |
| **P0** | **Chuyển `gameserver/internal/sdkadapter/agones.go` sang SDK chính chủ `agones.dev/agones/sdks/go`** (hoặc HTTP sidecar `localhost:9358`) thay import cũ `go.agones.dev/sdk-go` | **Codex / Antigravity** | `docker build --build-arg ...` với `-tags agones_sdk` pass trước khi chạy trên cụm Agones thật | Chưa làm |
| **P1** | **Dựng cụm Kind `v1.35.0` + Calico & Chạy Thực nghiệm Live (TN1–TN3)** *(nhớ `docker stop nvidia-nim-litellm-proxy` trước khi bật cụm để nhường RAM)* | **Bạn + Antigravity** | `make cluster-up-monitoring`; `scripts/verify-zerotrust.ps1`; `scripts/test_inplace_resize.ps1`; nối `bot_simulator` gửi UDP thật & xuất CSV | Chưa làm |
| **P2** | **Tổng hợp số liệu NCKH bằng `scripts/analyze_results.py` & `kimi-backup`** + Quay demo live Unity Client (`v1 -> v2` rollout `0%` rớt trận) | **Codex CLI (`kimi-backup`)** + **Unity** | Bảng so sánh Baseline vs Proposed (CI 95%) + ảnh Grafana + slide bảo vệ | Chưa làm |
