#Requires -Version 5.1
<#
.SYNOPSIS
    Runs a non-interactive Codex CLI task in an isolated Git worktree with Windows stdin EOF safety.
.DESCRIPTION
    - Verifies codex CLI, target worktree directory, host free RAM, and LiteLLM Proxy (/v1/models).
    - Invokes `codex exec` with `< NUL` so Windows/PowerShell pipes never hang waiting for stdin EOF.
    - Logs output to <WorkDir>\codex-run.log (gitignored via *.log).
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$Prompt,

    [string]$WorkDir = "D:\stateful-gameserver-k8s-codex",

    [string]$Model = "",

    [switch]$DryRun
)

$ErrorActionPreference = "Stop"

if (-not (Get-Command "codex" -ErrorAction SilentlyContinue)) {
    throw "codex CLI not found in PATH."
}
if (-not (Test-Path $WorkDir)) {
    throw "Worktree directory not found: $WorkDir"
}

$os = Get-CimInstance Win32_OperatingSystem
$freeGB = [math]::Round($os.FreePhysicalMemory / 1MB, 2)
Write-Host ("Host Free RAM: {0} GB" -f $freeGB)
if ($freeGB -lt 2.5) {
    Write-Warning "Free RAM is below 2.5 GB ($freeGB GB). Consider closing heavy background apps."
}

$modelsStatus = curl.exe -sS -o NUL -w "%{http_code}" "http://127.0.0.1:4000/v1/models" 2>$null
if ($modelsStatus -ne "200") {
    throw "LiteLLM Proxy is not reachable at http://127.0.0.1:4000/v1/models (HTTP $modelsStatus). Start it via: docker compose -f .\tools\litellm-proxy\docker-compose.yml up -d"
}
Write-Host "[OK] LiteLLM Proxy reachable (HTTP 200) | WorkDir: $WorkDir" -ForegroundColor Green

$logFile = Join-Path $WorkDir "codex-run.log"
$modelFlag = if ($Model) { "-m `"$Model`"" } else { "" }

if ($DryRun) {
    Write-Host "[DRY-RUN] Would run in '$WorkDir': codex exec $modelFlag `"$Prompt`" < NUL" -ForegroundColor Cyan
    exit 0
}

$escapedPrompt = $Prompt.Replace('"', '\"')
$cmdLine = "codex exec $modelFlag `"$escapedPrompt`" < NUL"
Write-Host "Running: $cmdLine" -ForegroundColor Cyan

Push-Location $WorkDir
$prevEap = $ErrorActionPreference
try {
    $ErrorActionPreference = "Continue"
    cmd.exe /c $cmdLine 2>&1 | Tee-Object -FilePath $logFile
    $exitCode = $LASTEXITCODE
} finally {
    $ErrorActionPreference = $prevEap
    Pop-Location
}

if ($exitCode -ne 0) {
    throw "codex exec exited with code $exitCode. Check $logFile"
}
Write-Host "[DONE] Output saved to $logFile" -ForegroundColor Green
