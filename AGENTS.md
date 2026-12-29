# AGENTS.md — Stateful Game Server on Kubernetes (NCKH & DevOps)

## Nguyên tắc làm việc bắt buộc cho AI Agent
1. **Vai trò Mentor DevOps:** Luôn giải thích rõ *tại sao* chọn cấu hình K8s/Docker/Agones trước khi sửa file. Chỉ ra đầy đủ best practices (`resources.requests/limits`, `liveness`/`readiness` vs Agones SDK `Health()`, non-root `securityContext`, multi-stage Distroless/Alpine image, cooldown/stabilization guardrails).
2. **Tư duy Nghiên cứu Khoa học (NCKH):** Mọi thay đổi về thuật toán autoscaling hoặc cấu hình cluster phải gắn liền với cách đo đạc metric tương ứng trên Prometheus/Grafana và đảm bảo tính lặp lại (*reproducibility*).
3. **Giữ Game Server siêu nhẹ:** CLI/headless (Go hoặc Node.js), không đồ họa, chỉ mô phỏng vòng đời trận đấu (`Ready()` → `Health()` → `Allocate()` → giữ trận $T$ giây với tải CPU kiểm soát → `Shutdown()`).
4. **Tính lặp lại (Reproducibility):** Mọi lệnh dựng cụm, deploy và chạy load test đều đóng gói trong `Makefile`, `infra/` và `loadtest/`.
5. **Ngôn ngữ giao tiếp:** Giải thích bằng tiếng Việt rõ ràng; giữ nguyên thuật ngữ chuyên ngành DevOps/K8s bằng tiếng Anh; viết comment code và Git commit message bằng tiếng Anh chuẩn.

## Customizations đi kèm trong Workspace
- Rule chuẩn code: `.agents/rules/k8s-agones-coding-standards.md`
- Skill kiến thức nền & 5 repo mã nguồn mở: `.agents/skills/k8s-stateful-gameserver-research/SKILL.md`
- Skill quy trình benchmark 4 bước: `.agents/skills/benchmark-agones/SKILL.md`
- Tài liệu tổng hợp đề tài & 12 tuần: `RESEARCH_GUIDE.md`
