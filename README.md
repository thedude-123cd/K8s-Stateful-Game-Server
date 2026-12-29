# Stateful Game Server Orchestration & Autoscaling on Kubernetes

Đề tài Nghiên cứu Khoa học (NCKH) & Lộ trình thực chiến DevOps (12 tuần): **Nghiên cứu, xây dựng và đánh giá cơ chế điều phối và tự động co giãn cho máy chủ Game trạng thái (*Stateful Game Server*) trên nền tảng Kubernetes với Agones và Custom Webhook Autoscaler.**

## Cấu trúc dự án
- `gameserver/`: Go headless Game Server tích hợp Agones SDK + Multi-stage Dockerfile.
- `autoscaler-webhook/`: Dịch vụ Custom Webhook Autoscaler nhận `FleetAutoscaleReview` (Sliding Window Rate-of-Change + Cooldown Guardrails).
- `charts/gameserver-fleet/`: Helm Chart triển khai `Fleet`, `FleetAutoscaler` và `ServiceMonitor`.
- `gitops/argocd/`: Argo CD Application manifests cho Zero-Downtime Rolling Update (`v1 -> v2`).
- `infra/`: Cấu hình cụm `Kind`/`K3s` đa node và script cài đặt Agones, Prometheus/Grafana, Argo CD.
- `observability/grafana/`: Dashboard JSON theo dõi 4 chỉ số đánh giá NCKH.
- `loadtest/`: Script bot mô phỏng tải *Steady State* và *Flash Crowd*.
- `results/`: Lưu trữ log CSV/JSON và bảng tổng hợp so sánh các thực nghiệm.
- `RESEARCH_GUIDE.md`: Đặc tả đầy đủ đề tài, phân tích 5 repo mã nguồn mở, công thức PromQL và lộ trình 12 tuần.

## Bắt đầu nhanh
Xem `Makefile` và `RESEARCH_GUIDE.md` để khởi chạy từng giai đoạn từ Tuần 1 đến Tuần 12.
