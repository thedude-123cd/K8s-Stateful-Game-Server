# PROJECT SUMMARY - Stateful GameServer K8s Research (NCKH & DevOps)
**Ngày tạo:** 30/12/2026  
**Repo:** `D:\stateful-gameserver-k8s`  
**Mục đích:** Lưu trữ tiến độ, kiến thức, và prompt cho antigravity archival

---

## 1. TỔNG QUAN DỰ ÁN

### Mục tiêu
Xây dựng **Stateful Game Server** cho **30 phòng 2v2 (120 CCU)** trên Kubernetes với tài nguyên thấp (~2.5 GB RAM) sử dụng:
- **Nakama** (Go plugin) cho auth/matchmaking/JoinToken HMAC-SHA256
- **Agones** Multi-Room Fleet (6 phòng/Pod) + **InPlacePodVerticalScaling** (K8s v1.35+ GA)
- **Pipeline Anti-Cheat 5 bước** trong MatchLoop 20 Hz authoritative
- **Zero-Trust Calico NetworkPolicy** (khóa port 7351, isolate DB)
- **Docker Distroless non-root (UID 65532)** + `readOnlyRootFilesystem`

### Kiến trúc Low-Resource (4.8 GB RAM quota)
```
┌─────────────────────────────────────────────────────────────┐
│                    KIND CLUSTER v1.35                         │
│  ┌──────────────┐  ┌──────────────┐  ┌────────────────────┐  │
│  │ game-backend │  │  game-fleet  │  │   monitoring       │  │
│  │  (Nakama +   │  │  (6 Pods ×   │  │   (Prometheus +    │  │
│  │   Postgres)  │  │   6 rooms)   │  │    Grafana)        │  │
│  │  ~600 MB     │  │  ~216 MB     │  │   ~360 MB          │  │
│  └──────────────┘  └──────────────┘  └────────────────────┘  │
│  ┌──────────────┐  ┌──────────────┐                          │
│  │   Calico     │  │  Ingress-    │                          │
│  │   CNI        │  │  NGINX       │                          │
│  │   ~150 MB    │  │   ~120 MB    │                          │
│  └──────────────┘  └──────────────┘                          │
│  Total Peak: ~1.8 GB | Safety Margin (30%): ~2.3 GB         │
└─────────────────────────────────────────────────────────────┘
```

---

## 2. FILES ĐÃ TẠO/CẬP NHẬT TRONG SESSION NÀY

### 2.1 Script Test In-Place Vertical Scaling (MỚI)
| File | Kích thước | Mô tả |
|------|-----------|-------|
| `scripts/test_inplace_resize.ps1` | 22.8 KB (438 lines) | **5-phase test script** cho K8s InPlacePodVerticalScaling |

#### 5 Phases:
1. **Phase 1 - Baseline Ready Pods**: Kiểm tra pods hibernation tier (10m/40m CPU)
2. **Phase 2 - GameServerAllocation**: Tạo GSA, đo Ready→Allocated transition time (ms)
3. **Phase 3 - In-Place CPU Resize**: 10m→80m-250m, verify **zero restart** (target=0)
4. **Phase 4 - Stress Test**: Placeholder 6 rooms 2v2 × 120s, đo tick rate stability
5. **Phase 5 - Baseline Comparison**: Tạo Pod mới vs In-place resize (speedup ratio)

#### Output Metrics (4 chỉ số NCKH):
- `ReadyToAllocated_Transition_ms` - Thời gian chuyển đổi
- `InPlaceResize_Apply_Duration_ms` - Thời gian apply resize
- `RestartCount_Delta` - Phải = 0 (zero restart)
- `CPU_Resize_Effective` - PASS/FAIL

#### Output Files:
```
results/inplace-resize-<timestamp>/
├── inplace_resize_metrics.csv
├── inplace_resize_report.md (có 3 câu hỏi NCKH)
└── inplace_resize_raw.json
```

### 2.2 Learning Log (MỚI)
| File | Kích thước | Mô tả |
|------|-----------|-------|
| `docs/LEARNING_LOG.md` | 7.5 KB | **6 chủ đề NCKH** + 3 câu hỏi phản biện hội đồng |

#### 6 Chủ đề:
1. **Go Concurrency & Tuning** - GOMEMLIMIT/GOGC/goroutine
2. **Docker Hardening** - Distroless, non-root 65532, readOnlyRootFilesystem
3. **MatchLoop 20 Hz + Anti-Cheat 5 bước** - Schema, Anti-Replay, Speedhack+Reconciliation, Info Hiding, Strike System
4. **Nakama + Agones + JoinToken HMAC** - hmac.Equal, secret từ env
5. **InPlacePodVerticalScaling** - Ready→Allocated 0% restart, 3 câu hỏi NCKH
6. **Zero-Trust Calico NetworkPolicy** - Khóa 7351, isolate DB, Trivy scan

### 2.3 Infrastructure (ĐÃ CÓ SẴN)
| File | Mô tả |
|------|-------|
| `infra/kind/kind-lowram-calico.yaml` | Kind v1.35, disableDefaultCNI, 12 UDP hostPorts |
| `infra/k8s/05-agones-multiroom-fleet-template.yaml` | Fleet 6 rooms/Pod, resizePolicy NotRequired, GOMEMLIMIT=28MiB |
| `infra/cluster/deploy-phase1.ps1` | Bootstrap idempotent Phase 1 |
| `loadtest/bot_simulator/protocol.go` | Binary protocol 20 Hz, 1200 bytes, sequence_number |
| `loadtest/sample_bot_profiles.json` | 3 honest + 1 cheater (speedhack 2.5x, spam) |

---

## 3. KIẾN THỨC CỐT LÕI ĐÃ HỌC (Tóm tắt)

### Go Memory Tuning
```go
// Env vars trong container:
GOMEMLIMIT=28MiB  // Heap target limit
GOGC=50           // GC aggressiveness (50% = GC when heap grows 50%)
// Kết quả: RSS < 36Mi limit, tránh OOM Kill
```

### Anti-Cheat Pipeline 5 Bước
```
Packet Input (UDP < 1200 bytes)
    ↓
1. Schema/Sanity Check     → Reject NaN, oversized
    ↓
2. Anti-Replay + RateLimit → sequence_number + token bucket per Presence
    ↓
3. Speedhack + Reconcile   → Server physics vs client input → correct position
    ↓
4. Information Hiding      → Filter presences to FOV only
    ↓
5. Strike System           → Decaying points, no kick for 1-packet lag
    ↓
Output to Clients
```

### JoinToken HMAC-SHA256
```go
// Token format: room_id|user_id|exp|hmac_sha256(secret, payload)
// Verify: hmac.Equal(expectedMAC, receivedMAC)  // TRÁNH TIMING ATTACK
// Secret: đọc từ ENV, KHÔNG hardcode
```

### InPlacePodVerticalScaling (K8s v1.35+ GA)
```yaml
# Fleet template có:
resizePolicy:
  - resourceName: cpu
    restartPolicy: NotRequired
  - resourceName: memory
    restartPolicy: NotRequired

# Ready tier:    cpu: 10m/40m
# Allocated tier: cpu: 80m/250m (via pods/resize subresource)
# 0% restart = zero mid-match disconnect
```

### 3 Câu Hỏi Phản Biện NCKH
| # | Câu hỏi | Trả lời cốt lõi |
|---|---------|-----------------|
| **Q1** | InPlacePodVerticalScaling tránh "thundering herd" như thế nào? | Bypass scheduler, chỉ update cgroup quota. Không có scheduling latency 2-5s/Pod. |
| **Q2** | UDP packets in-flight có bị mất khi resize CPU? | Không. Resize chỉ đổi cgroup quota, network stack (XDP/AF_XDP, kernel UDP buffers) không ảnh hưởng. |
| **Q3** | Tại sao không dùng VPA cho Agones GameServer? | VPA yêu cầu Pod restart (evict + recreate). Agones = active match, restart = disconnect 24 players. In-place resize là CÁCH DUY NHẤT zero-restart. |

---

## 4. RAM ESTIMATION & PREREQUISITES

| Component | RAM |
|-----------|-----|
| Kind control-plane (v1.35) | ~400 MB |
| Calico CNI (Felix + Node) | ~150 MB |
| Ingress-NGINX | ~120 MB |
| Agones Controller + Allocator | ~300 MB |
| Nakama + PostgreSQL 16 Alpine | ~600 MB |
| 6 GameServer Pods (36Mi limit) | ~216 MB |
| **Total Peak** | **~1.8 GB** |
| **Safety Margin (30%)** | **~2.3 GB** |

> ⚠️ **REQUIRED:** Nếu host free RAM < 3.0 GB → `docker stop litellm-proxy` trước khi deploy

---

## 5. PROMPT CHO ANTIGRAVITY (Lưu trữ dữ liệu)

> **COPY PASTE PROMPT NÀY VÀO ANTIGRAVITY:**

---

### PROMPT ANTIGRAVITY - Stateful GameServer K8s Research Archive

**Project:** `stateful-gameserver-k8s` (NCKH & DevOps)  
**Date:** 2026-12-30  
**Path:** `D:\stateful-gameserver-k8s`  
**Author:** Researcher (DevOps + Game Backend Security Architect)

#### Context
PhD-level research (NCKH) building a **low-resource stateful game server** for **30 rooms 2v2 (120 CCU)** on Kubernetes with ~2.5 GB RAM budget. Combines DevOps best practices with quantitative NCKH methodology.

#### Key Achievements This Session
1. **Created `scripts/test_inplace_resize.ps1`** - Comprehensive 5-phase PowerShell test for K8s v1.35+ InPlacePodVerticalScaling (GA)
   - Phase 1: Baseline Ready pods (hibernation tier 10m/40m CPU)
   - Phase 2: GameServerAllocation + Ready→Allocated transition timing
   - Phase 3: In-place CPU resize 10m→80m-250m with zero-restart verification
   - Phase 4: Stress test placeholder (6 rooms 2v2 × 120s, tick rate monitoring)
   - Phase 4: Baseline comparison (new Pod creation vs in-place resize speedup)
   - Outputs: CSV, Markdown report, JSON with 4 NCKH metrics

2. **Created `docs/LEARNING_LOG.md`** - Structured learning log with 6 core topics + 3 NCKH defense questions

#### Core Technical Knowledge Captured
- **Go Tuning:** GOMEMLIMIT=28MiB + GOGC=50 for tight RSS bounds
- **Docker Hardening:** Distroless non-root UID 65532 + readOnlyRootFilesystem + drop ALL
- **Anti-Cheat Pipeline:** 5-step (Schema, Anti-Replay, Speedhack+Reconciliation, Info Hiding, Strike System)
- **JoinToken:** HMAC-SHA256 with hmac.Equal (timing attack prevention), secret from env
- **InPlacePodVerticalScaling:** pods/resize subresource, restartPolicy: NotRequired, 0% restart
- **Zero-Trust NetworkPolicy:** Calico CNI, port 7350 open (TLS 1.3), port 7351 locked, DB isolated

#### 3 NCKH Defense Questions (Critical for Thesis)
1. **Thundering Herd:** In-place resize bypasses scheduler entirely - no 2-5s/Pod scheduling latency
2. **UDP Packet Loss:** Resize only modifies cgroup CPU quota; network stack unaffected; MatchLoop continues on same cores
3. **VPA vs In-Place:** VPA requires Pod restart (eviction+recreate) = forced disconnect for 24 active players; in-place resize is ONLY zero-restart mechanism

#### Files to Archive
```
scripts/test_inplace_resize.ps1          (22.8 KB, 438 lines)
docs/LEARNING_LOG.md                      (7.5 KB)
infra/k8s/05-agones-multiroom-fleet-template.yaml
infra/kind/kind-lowram-calico.yaml
infra/cluster/deploy-phase1.ps1
loadtest/bot_simulator/protocol.go
loadtest/sample_bot_profiles.json
AGENTS.md
RESEARCH_GUIDE.md
Makefile
```

#### Tags for Retrieval
`#kubernetes` `#agones` `#nakama` `#game-server` `#inplace-vertical-scaling` `#anti-cheat` `#zero-trust` `#nckh` `#devops` `#low-resource` `#distroless` `#hmac` `#hmac-equal` `#calico` `#networkpolicy` `#thesis-defense`

#### Next Steps (For Future Sessions)
- [ ] Implement `gameserver/` (main.go + Dockerfile multi-stage Distroless)
- [ ] Implement `nakama-backend/` (Go plugin + Agones Allocation + JoinToken)
- [ ] Run load test 120 bots (30 rooms 2v2, 20 Hz) with cheater profiles
- [ ] Run InPlacePodVerticalScaling test on live Kind cluster
- [ ] Collect Prometheus metrics for NCKH paper (CPU throttle, tick rate stability, cheat reject rate)
- [ ] Sync to Google Drive + NotebookLM via `gdrive-notebooklm-sync` skill

---

**End of Archive Prompt**

---

## 6. LỆNH KIỂM TRA TẠI LOCAL

```powershell
# Xem file script
Get-Content D:\stateful-gameserver-k8s\scripts\test_inplace_resize.ps1 | Select-Object -First 50

# Xem learning log
Get-Content D:\stateful-gameserver-k8s\docs\LEARNING_LOG.md

# Kiểm tra RAM trước khi deploy
Get-CimInstance Win32_ComputerSystem | Select-Object TotalPhysicalMemory
Get-Counter "\Memory\Available MBytes"

# Chạy test (cần Kind cluster up)
.\scripts\test_inplace_resize.ps1

# Xem kết quả
ls D:\stateful-gameserver-k8s\results\inplace-resize-*
```

---

## 7. GHI CHÚ QUAN TRỌNG

> **AGENTS.md Rule:** Mọi thay đổi về mật độ Pod, thu nhỏ tài nguyên, thuật toán autoscaling, Anti-Cheat đều phải gắn liền với kịch bản đối chiếu (Baseline vs Proposed) và đo đạc lặp lại được trên Prometheus + Grafana.

> **Learning & Verification Rules:** Trước khi viết/sửa code quan trọng → tóm tắt kế hoạch 3-5 dòng + giải thích *tại sao*. Sau mỗi lần tạo/sửa file → kèm 1 lệnh tự kiểm thử + 2 câu hỏi ôn tập NCKH. Cập nhật kiến thức vào `docs/LEARNING_LOG.md` thay vì viết dài vào AGENTS.md.

> **Security:** Không tự ý chạy lệnh phá hủy (`kubectl delete ns`), không hardcode secret, đọc secret từ ENV.

---
*File này được tạo để lưu trữ tiến độ và cung cấp prompt cho antigravity archival system.*
