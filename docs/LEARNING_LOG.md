# LEARNING LOG - Stateful GameServer K8s Research (NCKH & DevOps)

> **Cập nhật:** Mỗi lần tạo/sửa file quan trọng, ghi 1 mục mới theo mẫu:
> *Khái niệm → Lý do dùng trong 30 phòng 2v2 → Lệnh kiểm chứng → Lỗi hay gặp → Câu hỏi phản biện NCKH*

---

## 1. Go Concurrency & Tuning (GOMEMLIMIT, GOGC, goroutine)

### 1.1 GOMEMLIMIT vs GOGC trong Multi-Room GameServer
**Khái niệm:** `GOMEMLIMIT` giới hạn bộ nhớ heap mà GC mục tiêu, `GOGC` điều khiển độ nhạy GC (phần trăm heap mới so với heap cũ).
**Lý do dùng trong 30 phòng 2v2:** 6 phòng/Pod, 24 players, 20 Hz tick → allocation rate cao. `GOMEMLIMIT=28MiB` + `GOGC=50` giữ RSS < 36Mi limit, tránh OOM Kill.
**Lệnh kiểm chứng:** `kubectl top pods -n game-fleet` + `go tool pprof http://pod:9100/debug/pprof/heap`
**Lỗi hay gặp:** GOGC quá cao → GC thưa → RSS vượt limit → OOM; GOGC quá thấp → CPU throttle do GC quá nhiều.
**Câu hỏi phản biện NCKH:** Tại sao không dùng `runtime.SetMemoryLimit()` thay vì env `GOMEMLIMIT`? Khi nào `GOGC=off` hợp lý?

---

## 2. Docker Hardening (multi-stage, Distroless, non-root 65532, readOnlyRootFilesystem)

### 2.1 Distroless non-root cho GameServer
**Khái niệm:** Distroless base image chỉ chứa binary + deps tối thiểu, no shell, no package manager. Chạy UID 65532 non-root.
**Lý do dùng trong 30 phòng 2v2:** Giảm attack surface ~80% so với Alpine/Debian. Non-root + `readOnlyRootFilesystem` + `drop: ["ALL"]` ngăn privilege escalation.
**Lệnh kiểm chứng:** `docker inspect --format '{{.Config.User}}' stateful-gs/multiroom-gameserver:0.1.0` → `65532:65532` (hoặc log `os.Getuid()` từ binary Go — *lưu ý Distroless không có shell/`whoami`*); `trivy image --severity HIGH,CRITICAL stateful-gs/multiroom-gameserver:0.1.0`
**Lỗi hay gặp:** Binary cần `/tmp` → mount `emptyDir`; timezone data thiếu → copy `zoneinfo` vào image.
**Câu hỏi phản biện NCKH:** Distroless có thực sự an toàn hơn `scratch` + static binary không? Trade-off debuggability như thế nào?

---

## 3. Authoritative MatchLoop 20 Hz + Pipeline Anti-Cheat 5 bước + Server Reconciliation

### 3.1 Pipeline Anti-Cheat 5 bước trong MatchLoop
**Khái niệm:** 
1. **Schema/Sanity** - chặn NaN, packet > 1200 bytes
2. **Anti-Replay + Rate Limit** - sequence_number + token bucket per Presence
3. **Speedhack + Server Reconciliation** - so sánh client input với server physics, reconcile vị trí
4. **Information Hiding** - lọc presences chỉ gửi entities trong FOV
5. **Strike System** - điểm phạt giảm dần, không kick nhầm do lag 1 gói
**Lý do dùng trong 30 phòng 2v2:** 120 bot (30 rooms × 4 players), cheater bot speedhack + spam. Pipeline xử lý < 2ms/tick.
**Lệnh kiểm chứng:** `go test -race -v ./...` (unit test 5 bước); loadtest 120 bot → report reject rate
**Lỗi hay gặp:** False positive strike khi network jitter > 50ms; sequence_number wrap-around sau 2^32 packets.
**Câu hỏi phản biện NCKH:** Tại sao không dùng ML-based anomaly detection? Server Reconciliation có gây "rubber-band" cảm giác không?

---

## 4. Nakama Go Plugin + Agones GameServerAllocation + JoinToken HMAC-SHA256

### 4.1 JoinToken HMAC-SHA256 với hmac.Equal
**Khái niệm:** Token = `room_id|user_id|exp|hmac_sha256(secret, payload)`. Verify dùng `hmac.Equal` tránh timing attack.
**Lý do dùng trong 30 phòng 2v2:** Client không có K8s creds. Nakama cấp token → Client gửi GameServer → GameServer verify local, không cần gọi Nakama lại.
**Lệnh kiểm chứng:** Unit test 4 trường hợp (valid, tampered, expired, wrong room/user); `go test -race -v ./nakama-backend/...`
**Lỗi hay gặp:** Hardcode secret trong code; quên check `exp` timestamp; dùng `==` thay vì `hmac.Equal`.
**Câu hỏi phản biện NCKH:** Token có cần encrypt payload không (chỉ signing)? Key rotation như thế nào khi secret bị leak?

---

## 5. Kubernetes InPlacePodVerticalScaling (Ready -> Allocated, 0% restart)

### 5.1 In-Place CPU Resize: 10m -> 80m-250m, 0% restart
**Khái niệm:** K8s v1.35+ GA `pods/resize` subresource thay đổi `cpu.cfs_quota_us` trong cgroup v2, KHÔNG restart container.
**Lý do dùng trong 30 phòng 2v2:** Ready pods hibernation (10m/40m) → Allocated combat (80m/250m). 6 Pods cho 120 CCU thay vì 36 Pods. Tiết kiệm >80% RAM.
**Lệnh kiểm chứng:** `./scripts/test_inplace_resize.ps1` → CSV metrics: `ReadyToAllocated_Transition_ms`, `InPlaceResize_Apply_Duration_ms`, `RestartCount_Delta=0`, `CPU_Resize_Effective=PASS`
**Lỗi hay gặp:** ResizePolicy thiếu `restartPolicy: NotRequired` → restart; `allocatedResources` chưa cập nhật ngay → cần wait 3s.
**Câu hỏi phản biện NCKH (3 câu hỏi hội đồng hay hỏi):**
1. **Q1:** InPlacePodVerticalScaling tránh "thundering herd" như thế nào khi mass allocation?
   - *Trả lời:* Bypass scheduler, chỉ update cgroup quota. Không có scheduling latency 2-5s/Pod.
2. **Q2:** UDP packets in-flight có bị mất khi resize CPU không?
   - *Trả lời (đã hiệu chỉnh):* Cụm Kind + Calico dùng **Linux kernel `sk_buff` UDP socket buffer** (`net.core.rmem_max`), không bật mặc định AF_XDP. Resize chỉ đổi `cpu.cfs_quota_us` nên buffer socket không bị reset; tuy nhiên phải dùng **Pre-Warm Resize** ngay tại bước `GameServerAllocation` và đo `container_cpu_cfs_throttled_periods_total` để tránh gói đầu trận bị throttle ở mức `10m`.
3. **Q3:** Tại sao không dùng VPA (Vertical Pod Autoscaler) cho Agones GameServer?
   - *Trả lời (đã hiệu chỉnh):* Từ VPA v1.3+, VPA *đã hỗ trợ* `updateMode: InPlaceOrRecreate` (không bắt buộc restart). Lý do không dùng VPA cho Agones là **Reactive Latency Gap** — VPA phải gom mẫu CPU trung bình nhiều phút qua `metrics-server` nên bỏ lỡ thời điểm chuyển `Ready -> Allocated` tức thì lúc *Flash Crowd*, trong khi bộ điều phối của ta dùng **Event-Driven State-Aware Resize** (`< 200 ms`).

---

## 6. Zero-Trust Calico NetworkPolicy (khóa cổng 7351, cô lập DB) & Trivy Scan

### 6.1 NetworkPolicy Zero-Trust cho Game Backend
**Khái niệm:** Calico CNI enforce NetworkPolicy. Port 7350 (Ingress TLS 1.3) mở, Port 7351 (Console) KHÓA hoàn toàn. PostgreSQL chỉ accept từ `app: nakama`.
**Lý do dùng trong 30 phòng 2v2:** Defense-in-depth. Console port 7351 không bao giờ expose ra ngoài. DB isolated từ internet.
**Lệnh kiểm chứng:** `kubectl get networkpolicies -n game-backend -o yaml`; `trivy config ./infra/k8s --severity HIGH,CRITICAL`
**Lỗi hay gặp:** Kind default CNI (kindnet) KHÔNG enforce NetworkPolicy → phải disableDefaultCNI + cài Calico.
**Câu hỏi phản biện NCKH:** Calico có overhead CPU/RAM đáng kể không trên node single? So sánh với Cilium/eBPF?

---

## Test Results Reference

### In-Place Vertical Scaling Test Script
- **Script:** `scripts/test_inplace_resize.ps1`
- **Output:** `results/inplace-resize-<timestamp>/`
  - `inplace_resize_metrics.csv` - 4 chỉ số NCKH
  - `inplace_resize_report.md` - báo cáo đầy đủ + 3 câu hỏi NCKH
  - `inplace_resize_raw.json` - dữ liệu thô

### Chạy test:
```powershell
# Full test (cần Kind cluster đã up)
.\scripts\test_inplace_resize.ps1

# Dry run (không deploy)
.\scripts\test_inplace_resize.ps1 -DryRun

# Skip fleet deploy (nếu đã có sẵn)
.\scripts\test_inplace_resize.ps1 -SkipDeploy
```

### RAM Estimation (trước khi deploy):
| Component | RAM |
|-----------|-----|
| Kind control-plane (v1.35) | ~400 MB |
| Calico CNI | ~150 MB |
| Ingress-NGINX | ~120 MB |
| Agones Controller + Allocator | ~300 MB |
| Nakama + PostgreSQL 16 Alpine | ~600 MB |
| 6 GameServer Pods (36Mi limit) | ~216 MB |
| **Total Peak** | **~1.8 GB** |
| **Safety Margin (30%)** | **~2.3 GB** |

> ⚠️ **Action Required:** Nếu host free RAM < 3.0 GB → `docker stop litellm-proxy`
