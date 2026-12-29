---
trigger: glob
globs: "*.yaml, *.yml, Dockerfile, *.go, Makefile"
description: "Chuẩn viết Kubernetes manifests, Agones CRD, Dockerfile và mã nguồn Go cho đề tài NCKH."
---

# Kubernetes & Agones Coding Standards
- Mọi Container spec trong Pod/Fleet bắt buộc khai báo rõ `resources.requests` và `resources.limits` (CPU & Memory) để số liệu đo Waste Ratio chính xác.
- Mọi Agones `Fleet` phải cấu hình rõ `scheduling` (`Packed` hoặc `Distributed`) và `health` probe để phục vụ Thực nghiệm 2.
- Dockerfile phải sử dụng multi-stage build, ghim rõ phiên bản base image (không dùng `:latest`) và chạy dưới user non-root.
- Khi sửa code `autoscaler-webhook`, luôn kiểm tra kỹ schema `FleetAutoscaleReview` / `FleetAutoscaleResponse` của Agones và đảm bảo có giới hạn `minReplicas`, `maxReplicas` cùng cửa sổ ổn định (cooldown) để tránh scale liên tục.
