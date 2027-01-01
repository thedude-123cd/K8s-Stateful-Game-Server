# Update Report — Post-Update Reporting & GitHub/ChatGPT Sync Rule (`20270102-014729`)

- **Mục tiêu:** Chuẩn hóa quy trình bắt buộc sau mỗi tiến trình cập nhật code/cấu hình: (1) ghi báo cáo sạch secret trên ổ `D:` (`docs/reports/YYYYMMDD-HHMMSS-<slug>.md`), (2) stage đúng allowlist + quét secret + commit/push lên GitHub, và (3) xuất khối `[CHATGPT_SYNC_REPORT]` đồng bộ sang ChatGPT Workspace.
- **File đã thay đổi / tạo mới:**
  - `.agents/rules/chatgpt-workspace-bridge.md` — mở rộng thành rule `always_on` cho cả tác vụ từ ChatGPT lẫn cập nhật code thông thường.
  - `AGENTS.md` — thêm nguyên tắc #7 về ghi báo cáo ổ `D:` và đồng bộ GitHub + ChatGPT.
  - `AGENTS.override.md` — thêm chỉ dẫn ngắn gọn (giữ `< 3 KB`) và đồng bộ sang `D:\stateful-gameserver-k8s-codex\AGENTS.override.md`.
  - `docs/reports/README.md` — chuẩn hóa thư mục lưu trữ báo cáo trên ổ `D:`.
- **Kiểm chứng:**
  - `AGENTS.override.md` `< 3072` bytes.
  - `.\scripts\verify-deepseek-output.ps1` → `DEEPSEEK_GATE_RESULT: PASS (0 violations across S1-S4)`.
  - Quét secret trên vùng staged → `0` phát hiện.
- **Bước tiếp theo:** Tiếp tục Phase 4 thực nghiệm cụm sống (`docker start gameserver-zerotrust-control-plane`), chạy `scripts/test_inplace_resize.ps1` và `bot_simulator` UDP.
