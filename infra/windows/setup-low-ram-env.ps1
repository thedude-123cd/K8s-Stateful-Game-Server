#Requires -Version 5.1
<#
.SYNOPSIS
    Audits and configures a low-RAM Windows 11 + WSL2 host for the Nakama + Agones Zero-Trust K8s research stack.
.DESCRIPTION
    - Checks free RAM, C:/D: disk headroom, Docker daemon, and CLI toolchain (go, kind, helm, trivy, kubectl).
    - Optionally writes a memory-capped ~/.wslconfig (3840MB + gradual memory reclaim + swap on D:\wsl-swap).
    - Optionally installs missing CLI tools non-interactively via winget.
#>
[CmdletBinding()]
param(
    [switch]$CheckOnly,
    [switch]$ApplyWslConfig,
    [switch]$InstallTools
)

$ErrorActionPreference = "Stop"

Write-Host "=== [Phase 1] Low-RAM Host Environment Audit ===" -ForegroundColor Cyan
$os = Get-CimInstance Win32_OperatingSystem
$totalGB = [math]::Round($os.TotalVisibleMemorySize / 1MB, 2)
$freeGB  = [math]::Round($os.FreePhysicalMemory / 1MB, 2)
Write-Host ("RAM: {0} GB Free / {1} GB Total" -f $freeGB, $totalGB)
if ($freeGB -lt 3.5) {
    Write-Warning "Available RAM is below 3.5 GB ($freeGB GB). Close heavy browser tabs before starting the K8s cluster."
}

foreach ($drv in @("C", "D")) {
    $d = Get-PSDrive -Name $drv -ErrorAction SilentlyContinue
    if ($d) {
        Write-Host ("Disk {0}: {1:N1} GB Free" -f $drv, ($d.Free / 1GB))
    }
}

$requiredTools = @(
    @{ Cmd = "docker";  WingetId = "Docker.DockerDesktop" },
    @{ Cmd = "kubectl"; WingetId = "Kubernetes.kubectl" },
    @{ Cmd = "go";      WingetId = "GoLang.Go" },
    @{ Cmd = "kind";    WingetId = "Kubernetes.kind" },
    @{ Cmd = "helm";    WingetId = "Helm.Helm" },
    @{ Cmd = "trivy";   WingetId = "AquaSecurity.Trivy" }
)

$missing = @()
foreach ($t in $requiredTools) {
    $found = Get-Command $t.Cmd -ErrorAction SilentlyContinue
    if ($found) {
        Write-Host ("[OK]      {0,-8} -> {1}" -f $t.Cmd, $found.Source) -ForegroundColor Green
    } else {
        Write-Host ("[MISSING] {0,-8} (winget: {1})" -f $t.Cmd, $t.WingetId) -ForegroundColor Yellow
        $missing += $t
    }
}

$wslConfigPath = Join-Path $env:USERPROFILE ".wslconfig"
if (Test-Path $wslConfigPath) {
    Write-Host "[OK]      .wslconfig exists at $wslConfigPath" -ForegroundColor Green
} else {
    Write-Host "[WARN]    .wslconfig missing (WSL2 defaults to 50% RAM = ~7.85 GB!)" -ForegroundColor Yellow
}

if ($CheckOnly) {
    Write-Host "`nAudit complete (read-only mode)." -ForegroundColor Cyan
    exit 0
}

if ($ApplyWslConfig) {
    $swapDir = "D:\wsl-swap"
    if (-not (Test-Path $swapDir)) {
        New-Item -ItemType Directory -Path $swapDir -Force | Out-Null
    }
    if (Test-Path $wslConfigPath) {
        Copy-Item $wslConfigPath "$wslConfigPath.bak" -Force
        Write-Host "Backed up existing .wslconfig to $wslConfigPath.bak"
    }
    # Cap WSL2 VM at 3840MB with gradual page-cache reclaim so Windows 11 + Unity Client keep ample RAM
    $wslContent = @"
[wsl2]
memory=3840MB
processors=6
swap=2GB
swapFile=D:\\wsl-swap\\wsl-swap.vhdx
pageReporting=true

[experimental]
autoMemoryReclaim=gradual
sparseVhd=true
"@
    Set-Content -Path $wslConfigPath -Value $wslContent -Encoding UTF8
    Write-Host "[APPLIED] Wrote low-RAM .wslconfig ($wslConfigPath). Restart WSL/Docker Desktop (`wsl --shutdown`) to take effect." -ForegroundColor Green
}

if ($InstallTools -and $missing.Count -gt 0) {
    foreach ($m in $missing) {
        Write-Host "Installing $($m.WingetId) via winget..." -ForegroundColor Cyan
        winget install --id $m.WingetId --exact --silent --accept-package-agreements --accept-source-agreements
    }
    Write-Host "Tool installation finished. Open a new terminal or refresh PATH before running cluster-up." -ForegroundColor Green
}
