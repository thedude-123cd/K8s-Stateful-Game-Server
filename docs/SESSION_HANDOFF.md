# Session Handoff — Resume Guide (Phase 4 Ready)

**Updated:** 2027-01-01
**Active Branches:**
- Main workspace (`D:\stateful-gameserver-k8s`): `develop`
- Codex worktree (`D:\stateful-gameserver-k8s-codex`): `feat/phase3-codex-learn` (commit `3e20619`, Section 5 saved in `AGENTS.override.md`)

## Verified Milestones (Ready Before Pause)
- **Zero-dependency Agones HTTP sidecar SDK (`localhost:9358`)** + single UDP `:7000` bind fix + `GAMESERVER_NAME` fallback (`go test -count=1 ./...` 7/7 PASS, `go test -tags agones_sdk` PASS).
- **Hardened Distroless Images & IaC:** `stateful-gs/multiroom-gameserver:0.1.0` (`Trivy` `0` HIGH/CRITICAL CVEs, `0` secrets, live log `uid: 65532`, `standalone: false`); `infra/k8s/` `7/7` YAML files `0` misconfigurations.
- **Kind `v1.35.0` + Calico Zero-Trust + Agones `1.45.0` (`gameserver-zerotrust`):**
  - `verify-zerotrust.ps1` **PASS** (port `7351` & `5432` blocked).
  - `fleet/multiroom-arena-2v2`: `2/2 Ready` (`0` restarts), `custom-autoscaler-webhook`: `1/1 Running` (`0` restarts).
  - **Live `InPlacePodVerticalScaling` (`pods/resize`):** UP `10m/40m -> 80m/250m` (`2.03s`, **`0` restarts**), DOWN `80m/250m -> 10m/40m` (`2.07s`, **`0` restarts**), `GS_STATE=Ready`.
- **Scripts Hardened for Windows PowerShell 5.1:** both `infra/cluster/resize-pod-cpu.ps1` and `scripts/test_inplace_resize.ps1` updated to use `--patch-file` + `--type=strategic` + single-quoted `jsonpath`.
- **Paused Cleanly:** `gameserver-zerotrust-control-plane` (cluster state preserved via `docker stop`, NOT deleted), `nvidia-nim-litellm-proxy` stopped, no running `codex` processes.

## Quick Resume Checklist (Next Session)
1. **Option A — Resume Kind Cluster (~15s, no rebuild):**
   ```powershell
   docker start gameserver-zerotrust-control-plane
   kubectl config use-context kind-gameserver-zerotrust
   kubectl -n game-fleet get fleet,gameservers,pods
   ```
   *(Keep `nvidia-nim-litellm-proxy` stopped while Kind runs to protect host RAM.)*

2. **Run Phase 4 Benchmarks (TN1–TN3):**
   ```powershell
   powershell -ExecutionPolicy Bypass -File .\scripts\test_inplace_resize.ps1 -SkipDeploy
   powershell -ExecutionPolicy Bypass -File .\scripts\verify-zerotrust.ps1
   ```
   *(Optional monitoring when host has free RAM: `helm upgrade --install monitoring prometheus-community/kube-prometheus-stack -n monitoring --create-namespace -f .\infra\platform\monitoring-lowram-values.yaml`.)*

3. **Option B — Resume Codex CLI (`kimi-backup` / `qwen-backup`):**
   ```powershell
   docker stop gameserver-zerotrust-control-plane
   docker start nvidia-nim-litellm-proxy
   powershell -ExecutionPolicy Bypass -File .\tools\run-codex-task.ps1 -Workdir D:\stateful-gameserver-k8s-codex -Prompt "Summarize Phase 4 next steps"
   ```

## External Sync Endpoints
- **Google Drive folder:** `stateful-gameserver-k8s-docs` (`1jw3kfVq3etONtRDKbxfdpE_PY_is_rIx`)
- **ROADMAP_TODO.md Drive ID:** `1evecqskUECrKl0WJf1j47wOFO1z4s7Nl`
- **NotebookLM:** `https://notebook.google.com/notebook/d2842e46-0255-482c-bf4f-a1cac75451e8` (click **Sync/Refresh** on updated Drive sources when resuming).
