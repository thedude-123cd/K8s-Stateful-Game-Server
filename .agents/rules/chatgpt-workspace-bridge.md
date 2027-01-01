---
trigger: always_on
description: "Cầu nối tự động ghi báo cáo trên ổ D: và đồng bộ code/tài liệu giữa Antigravity, GitHub và ChatGPT Workspace sau mỗi tiến trình cập nhật."
---

# ChatGPT Workspace <-> GitHub <-> Drive D: Sync & Reporting Rule

## A. Khi nhận [ANTIGRAVITY_TASK_PACKET] hoặc nhiệm vụ từ ChatGPT Workspace
1. **Kiểm chứng thực tế trước khi sửa:** Đọc các file liên quan trong `D:\stateful-gameserver-k8s` và đối chiếu với trạng thái thực tế của cụm/repo. Nếu đề xuất từ ChatGPT lệch với phiên bản **Kubernetes `v1.35`**, **Agones `1.45.0`**, **Windows PowerShell 5.1**, ngân sách **RAM `< 2.5 GB`**, hoặc yêu cầu **`Trivy` `0` HIGH/CRITICAL**, phải chỉ rõ và điều chỉnh an toàn trước khi sửa.
2. **Bảo mật Secrets tuyệt đối:** Không bao giờ hardcode, in ra log, hay commit `NVIDIA_API_KEY`, `DEEPSEEK_API_KEY`, `join-hmac-secret`, mật khẩu DB, hoặc bất kỳ khóa bí mật nào.
3. **Thực thi & Kiểm chứng thật:** Áp dụng thay đổi và chạy lệnh kiểm chứng cụ thể (unit test, `trivy`, AST check, hoặc lệnh cụm live); chỉ báo cáo số liệu thực tế quan sát được từ công cụ.

## B. Quy trình bắt buộc sau MỌI tiến trình cập nhật code/cấu hình hoàn tất
*(Áp dụng khi có thay đổi file production/docs/infra thực sự; BỎ QUA commit/push nếu nhiệm vụ chỉ đọc hoặc cấm sửa repo như model-eval.)*

1. **Ghi báo cáo lên ổ `D:`:** Tạo/cập nhật báo cáo Markdown (UTF-8 no-BOM, không chứa secret) tại:
   `D:\stateful-gameserver-k8s\docs\reports\YYYYMMDD-HHMMSS-<slug>.md`
   Gồm: mục tiêu, danh sách file đã sửa, lệnh & kết quả kiểm chứng thật, commit hash, và bước tiếp theo.
2. **Lưu cập nhật code lên GitHub (An toàn theo Allowlist):**
   - Chạy kiểm chứng (`go vet`/`go test`/`verify-deepseek-output.ps1` nếu liên quan) và quét secret trên vùng staged (`0` findings).
   - **Chỉ stage file thuộc phạm vi nhiệm vụ** bằng `git add -- <path>` (CẤM `git add -A`, `git add .`, `git commit -a`, `git push --force`, và CẤM đưa `results/model-eval/` hay scratch files vào commit).
   - Commit với thông điệp tiếng Anh chuẩn và `git push origin <current-branch>` (nếu push bị chặn bởi auth/network, giữ commit local và báo `DONE_WITH_PUSH_BLOCKED`).
3. **Đồng bộ sang ChatGPT Workspace:**
   - Cập nhật tóm tắt trạng thái mới nhất vào `docs/SESSION_HANDOFF.md` (khi có thay đổi lớn) và đồng bộ Google Drive (`stateful-gameserver-k8s-docs`) nếu tài liệu chính (`README.md`, `RESEARCH_GUIDE.md`, `ROADMAP_TODO.md`, `SESSION_HANDOFF.md`) thay đổi.
   - Luôn kết thúc phản hồi bằng khối `[CHATGPT_SYNC_REPORT]` nguyên vẹn để người dùng copy-paste về ChatGPT Workspace:

```text
[CHATGPT_SYNC_REPORT]
- Trạng thái: DONE / DONE_WITH_PUSH_BLOCKED / BLOCKED
- Nhánh & Commit: <branch> @ <commit_hash> (pushed: yes/no)
- Báo cáo ổ D:: D:\stateful-gameserver-k8s\docs\reports\<filename>.md
- File đã thay đổi: <danh sách file + tóm tắt 1 dòng/file>
- Kết quả kiểm chứng thực tế: <số liệu thật, PASS/FAIL, Trivy, secret scan 0>
- Sai khác / Lưu ý kỹ thuật phát hiện được: <nếu có>
- Bước đề xuất tiếp theo: <1–2 dòng>
[/CHATGPT_SYNC_REPORT]
```
