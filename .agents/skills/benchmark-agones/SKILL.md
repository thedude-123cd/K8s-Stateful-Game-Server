---
name: benchmark-agones
description: Chuẩn hóa quy trình chạy thực nghiệm chịu tải (Normal & Flash Crowd) trên cụm Kubernetes + Agones, thu thập metrics từ Prometheus và tổng hợp bảng so sánh cho báo cáo NCKH. Sử dụng khi cần chạy benchmark hoặc xuất dữ liệu đánh giá autoscaler.
---

# Quy trình chạy Benchmark Agones

Khi người dùng kích hoạt skill này, thực hiện tuần tự 4 bước sau:

1. **Kiểm tra trạng thái cụm (Pre-flight Check):**
   - Xác nhận cluster đang chạy (`kubectl get nodes`), Agones pods đều `Running` (`kubectl get pods -n agones-system`) và Prometheus đang scrape được metrics của Agones.
   - Yêu cầu người dùng xác nhận đang test cấu hình nào: `HPA Baseline`, `Agones Buffer`, hay `Custom Webhook`.
2. **Thiết lập kịch bản tải (Workload Profile):**
   - Chạy kịch bản kiểm thử lặp lại được từ `loadtest/` với 2 pha: *Steady State* (tải ổn định) và *Flash Crowd* (tăng vọt số lượng yêu cầu ghép trận trong thời gian ngắn).
3. **Thu thập chỉ số (Metrics Collection):**
   - Truy vấn Prometheus hoặc xuất CSV các chỉ số: `agones_gameservers_count`, thời gian cấp phát phòng (`Allocation Latency P95/P99`), số lỗi cấp phát (`Allocation Failure`), và tổng CPU/Memory request so với lượng thực dùng.
4. **Xuất bảng tổng hợp cho báo cáo:**
   - Lưu log vào thư mục `results/<tên-phương-án>-<ngày>/` và xuất bảng Markdown so sánh trực tiếp với kết quả Baseline gần nhất.
