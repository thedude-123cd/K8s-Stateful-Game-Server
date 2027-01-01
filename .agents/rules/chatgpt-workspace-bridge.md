---
trigger: always_on
description: "Cầu nối tự động giữa ChatGPT Workspace và Antigravity khi người dùng dán [ANTIGRAVITY_TASK_PACKET] hoặc nhắc tới nhiệm vụ từ ChatGPT Workspace."
---

# ChatGPT Workspace <-> Antigravity Bridge Rule

Khi yêu cầu của người dùng chứa khối `[ANTIGRAVITY_TASK_PACKET]` hoặc xuất phát từ **ChatGPT Workspace**:

1. **Kiểm chứng thực tế trước khi sửa:** Đọc các file liên quan trong `D:\stateful-gameserver-k8s` và đối chiếu với trạng thái thực tế của cụm/repo. Nếu đề xuất từ ChatGPT lệch với phiên bản **Kubernetes `v1.35`**, **Agones `1.45.0`**, **Windows PowerShell 5.1**, ngân sách **RAM `< 2.5 GB`**, hoặc yêu cầu **`Trivy` `0` HIGH/CRITICAL**, phải chỉ rõ và điều chỉnh an toàn trước khi sửa.
2. **Bảo mật Secrets tuyệt đối:** Không bao giờ hardcode, in ra log, hay commit `NVIDIA_API_KEY`, `join-hmac-secret`, mật khẩu DB, hoặc bất kỳ khóa bí mật nào.
3. **Thực thi & Kiểm chứng thật:** Áp dụng thay đổi và chạy lệnh kiểm chứng cụ thể (unit test, `trivy`, AST check, hoặc lệnh cụm live); chỉ báo cáo số liệu thực tế quan sát được từ công cụ.
4. **Xuất báo cáo đồng bộ chuẩn ở cuối phản hồi:** Luôn kết thúc bằng một khối `[CHATGPT_SYNC_REPORT]` nguyên vẹn để người dùng copy-paste ngược về ChatGPT Workspace:

```text
[CHATGPT_SYNC_REPORT]
- Trạng thái: DONE / BLOCKED
- Nhánh & Commit: <branch> @ <commit_hash>
- File đã thay đổi: <danh sách file + tóm tắt 1 dòng/file>
- Kết quả kiểm chứng thực tế: <số liệu thật, PASS/FAIL, Trivy, RAM trống>
- Sai khác / Lưu ý kỹ thuật phát hiện được: <nếu có>
- Bước đề xuất tiếp theo: <1–2 dòng>
[/CHATGPT_SYNC_REPORT]
```
