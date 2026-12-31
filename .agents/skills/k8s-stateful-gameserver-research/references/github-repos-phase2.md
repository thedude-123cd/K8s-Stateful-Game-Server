# Phase 2 Open-Source GitHub Patterns Reference

Mirror of key patterns distilled for both Antigravity and Codex CLI (`D:\stateful-gameserver-k8s-codex\docs\GITHUB_REPOS_BLUEPRINT.md`):
- **`agones-dev/agones`:** Multi-Room `Counters` (`rooms`, capacity 6) & `Lists`, atomic allocation filtering/increment, `FleetAutoscaleReview` webhook contract.
- **`mas-bandwidth/yojimbo` / `reliable` / `netcode`:** RFC 1982 `uint16` sequence wrap-around arithmetic, 32-bit piggybacked ACK bitfield, auth-before-parse layer separation.
- **`EmbarkStudios/quilkin`:** Ordered edge UDP filter chain (`LenCheck -> Magic/Ver -> Token/Session -> AntiCheat -> Enqueue`) implemented in-process to save sidecar RAM.
- **`heroiclabs/nakama` / `nakama-common`:** Single-threaded match tick loop, zero blocking SQL/HTTP in `MatchLoop`, selective recipient broadcast, `maxEmptyTicks` cleanup.
- **`kubernetes/autoscaler` & `client-go` `pods/resize`:** Event-driven `Pods(ns).Patch(..., "resize")` vs VPA `InPlaceOrRecreate` reactive latency gap, tracking `AllocatedResources` vs `Spec.Resources`.
