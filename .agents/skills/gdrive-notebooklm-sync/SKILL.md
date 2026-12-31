---
name: gdrive-notebooklm-sync
description: >-
  Sync updated project documentation (README.md, RESEARCH_GUIDE.md, Markdown/text/PDF
  files) and user-provided URLs or research papers to Google Drive (via gdrive CLI)
  and add them as sources into the target NotebookLM notebook. Activate whenever
  documentation is updated or the user shares new links or papers to retain.
---

# Google Drive + NotebookLM Knowledge Sync Skill

## Target Endpoints
- **Google Drive Account:** `datcf789@gmail.com` (`AGY_ACCOUNT` default or check `list_plugin_accounts`)
- **Drive Folder Name:** `stateful-gameserver-k8s-docs` (look up ID once via `gdrive readonly search --name-exact "stateful-gameserver-k8s-docs"`; create with `gdrive mutate mkdir` if missing)
- **Target NotebookLM URL:** `https://notebook.google.com/notebook/d2842e46-0255-482c-bf4f-a1cac75451e8`

## Why This Workflow Exists
Direct local `<input type="file">` uploads inside `notebook.google.com` are blocked on protected Google authentication origins in browser automation. Always sync local files to Google Drive first via `gdrive` CLI, then attach from **Google Drive** (or **Website / Link** for public URLs) in NotebookLM.

## Workflow A — Sync Updated Markdown / Text / PDF Documents
1. **Verify `gdrive` CLI:** Run `gdrive --version` (follow the `gdrive` skill setup/auth flow if not ready).
2. **Ensure target Drive folder exists:**
   ```powershell
   gdrive readonly search --name-exact "stateful-gameserver-k8s-docs" --json
   ```
   If empty, create it once:
   ```powershell
   gdrive mutate mkdir "stateful-gameserver-k8s-docs"
   ```
3. **Upload or Update In-Place (keep existing File ID):**
   - Check if the file already exists inside `<FOLDER_ID>`:
     ```powershell
     gdrive readonly search --parent-id <FOLDER_ID> --name-exact "<filename>" --json
     ```
   - If it exists, update in place (preserves File ID and NotebookLM linkage):
     ```powershell
     gdrive mutate update <FILE_ID> "<local-path>"
     ```
   - Otherwise, upload as a new file:
     ```powershell
     gdrive mutate upload "<local-path>" --parent <FOLDER_ID>
     ```
4. **Add / Refresh Source in NotebookLM (`browser` subagent, `Model: "flash"`):**
   - Navigate to `https://notebook.google.com/notebook/d2842e46-0255-482c-bf4f-a1cac75451e8`.
   - If sign-in is required, pause and ask the user to sign in inside the browser pane, then resume via `send_message`.
   - If the file is newly uploaded, open **Add source** → **Google Drive**, select `<filename>` from `stateful-gameserver-k8s-docs`, and confirm until indexing finishes. (If updated in place on Drive, trigger **Sync/Refresh** on the existing Drive source in NotebookLM if shown.)

## Workflow B — Sync User-Provided Links or Research Papers
1. **Public Web URL / arXiv / Documentation Link:**
   - Use the `browser` subagent (`Model: "flash"`) on the target NotebookLM URL → **Add source** → **Website / Link** → paste the exact URL and wait for indexing to complete.
   - Optionally save a companion `.md`/`.pdf` summary into `stateful-gameserver-k8s-docs` via `gdrive mutate upload` if the user wants an archival copy on Drive.
2. **Local Paper PDF / Downloaded File:**
   - Follow **Workflow A** (`gdrive mutate upload` → attach from **Google Drive** in NotebookLM).
