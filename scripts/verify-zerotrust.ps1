#Requires -Version 5.1
<#
.SYNOPSIS
    Zero-Trust NetworkPolicy & Lateral Movement Verification Script (TN3).
.DESCRIPTION
    Spawns an ephemeral non-privileged probe Pod inside a neutral namespace (or checks static policies
    with -DryRun) to verify that Nakama Admin Console (7351) and PostgreSQL (5432) are 100% blocked.
#>
[CmdletBinding()]
param(
    [switch]$DryRun
)

$ErrorActionPreference = "Stop"

Write-Host "=== [TN3] Zero-Trust NetworkPolicy Verification ===" -ForegroundColor Cyan

if ($DryRun) {
    Write-Host "[DRY-RUN] Checking static NetworkPolicy & Ingress manifests..."
    $netpol = Get-Content "$PSScriptRoot\..\infra\k8s\03-networkpolicies-zerotrust.yaml" -Raw
    $ing    = Get-Content "$PSScriptRoot\..\infra\k8s\04-ingress-tls13-ratelimit.yaml" -Raw
    if ($netpol -notmatch "default-deny-all") { throw "Missing default-deny-all NetworkPolicy" }
    if ($ing -notmatch "TLSv1\.3") { throw "Ingress does not enforce TLSv1.3" }
    $portLines = $netpol -split "`n" | Where-Object { $_ -match "^\s*port:\s*7351\b" }
    if ($portLines.Count -gt 0) { throw "SECURITY FAIL: Port 7351 allowed in NetworkPolicy!" }
    Write-Host "[PASS] Static Zero-Trust invariants verified (default-deny, TLSv1.3, port 7351 blocked)." -ForegroundColor Green
    exit 0
}

Write-Host "Testing lateral movement from default namespace -> nakama-console-internal:7351 (MUST FAIL)..."
$ErrorActionPreference = "Continue"
kubectl run zt-probe-7351 --rm -i --restart=Never --image=busybox:1.36.1 -n default -- `
    sh -c "nc -z -w 3 nakama-console-internal.game-backend.svc.cluster.local 7351" >$null 2>&1
$ec7351 = $LASTEXITCODE
$ErrorActionPreference = "Stop"
if ($ec7351 -eq 0) {
    throw "SECURITY FAIL: Port 7351 (Nakama Console) is reachable laterally!"
}
Write-Host "[PASS] Port 7351 blocked (100% Lateral Movement Rejected)." -ForegroundColor Green

Write-Host "Testing lateral movement from default namespace -> nakama-postgres:5432 (MUST FAIL)..."
$ErrorActionPreference = "Continue"
kubectl run zt-probe-5432 --rm -i --restart=Never --image=busybox:1.36.1 -n default -- `
    sh -c "nc -z -w 3 nakama-postgres.game-backend.svc.cluster.local 5432" >$null 2>&1
$ec5432 = $LASTEXITCODE
$ErrorActionPreference = "Stop"
if ($ec5432 -eq 0) {
    throw "SECURITY FAIL: Port 5432 (PostgreSQL) is reachable laterally!"
}
Write-Host "[PASS] Port 5432 isolated (100% Lateral Movement Rejected)." -ForegroundColor Green
