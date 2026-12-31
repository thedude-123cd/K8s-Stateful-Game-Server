---
name: agent-knowledge-loop
description: >-
  Standardizes the 5-step Continuous Agent Learning & Verification Loop for
  Antigravity and Codex CLI (kimi-backup) working in parallel across git
  worktrees. Activate when onboarding a new session, distilling lessons into
  rules/skills, enforcing pre-flight alignment, or running verification gates.
---

# Continuous Agent Learning & Verification Loop (5 Steps)

## Step 1 — 3-Tier Progressive Disclosure (Keep Context Lean)
1. **Tier 1 (Always-on, `< 3 KB`):** `AGENTS.md` (Antigravity) and `AGENTS.override.md` (Codex CLI worktree) — role, directory ownership, security invariants, and top pitfalls only.
2. **Tier 2 (On-demand):** `.agents/rules/*.md` (glob-triggered) and `.agents/skills/<name>/SKILL.md` + `references/` for bulky specs.
3. **Tier 3 (Long-term Memory):** `docs/LEARNING_LOG.md`, `docs/ROADMAP_TODO.md`, `docs/CODEX_PLAYBOOK.md`, synced to Google Drive (`stateful-gameserver-k8s-docs`) & NotebookLM.

## Step 2 — Distill & Persist New Knowledge
- **Antigravity:** Run `/learn` after resolving non-trivial bugs, tooling setups, or design changes to classify into Rule vs. Skill and propose clean diffs.
- **Codex CLI (`kimi-backup`):** Append 2–3 concise bullets to `AGENTS.override.md` or `docs/CODEX_PLAYBOOK.md` whenever a new pitfall or NCKH constraint is discovered.
- **External Papers / Links:** Use `gdrive-notebooklm-sync` to retain sources in Drive + NotebookLM.

## Step 3 — Pre-Flight Alignment (3–5 Lines Before Coding)
Before modifying multi-file modules, state concisely:
1. Exact files/directories to touch (respecting Antigravity vs. Codex ownership).
2. Design rationale (DevOps/Security/NCKH justification).
3. Concrete PASS command(s).

## Step 4 — Automated Verification Gate (Zero Unverified Claims)
- **Go packages:** `go vet ./...` and `go test -count=1 ./...`
- **PowerShell scripts:** `[System.Management.Automation.Language.Parser]::ParseFile` (`0` errors)
- **K8s / Docker:** `trivy config` / `trivy image --severity HIGH,CRITICAL` (`0` findings)
- **Secrets hygiene:** `git grep -n "nvapi-"` (`0` real keys)

## Step 5 — Retrospective & Context Hygiene
- Append a 5-line entry to `docs/LEARNING_LOG.md` (*Concept -> Why in 30x 2v2 -> Verify Command -> Common Pitfall -> NCKH Defense Question*).
- Use `/compact` in Antigravity when context grows long; start fresh or `codex resume --last` in Codex CLI.
