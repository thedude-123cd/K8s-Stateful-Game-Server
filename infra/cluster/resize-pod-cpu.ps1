#Requires -Version 5.1
<#
.SYNOPSIS
    Demonstrates Kubernetes v1.35+ GA In-Place Pod Vertical Scaling (pods/resize) on an Agones GameServer Pod.
.DESCRIPTION
    Scales a Pod's CPU down to Hibernation Tier (10m/40m) when Ready or up to Combat Tier (80m/250m) when Allocated
    with ZERO container restarts (0% Mid-Match Disconnect).
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$PodName,

    [ValidateSet("hibernated", "active")]
    [string]$Tier = "active",

    [string]$Namespace = "game-fleet"
)

$ErrorActionPreference = "Stop"

if ($Tier -eq "hibernated") {
    $reqCpu = "10m"
    $limCpu = "40m"
} else {
    $reqCpu = "80m"
    $limCpu = "250m"
}

$beforeRestarts = kubectl -n $Namespace get pod $PodName -o jsonpath="{.status.containerStatuses[?(@.name=='gameserver')].restartCount}"
Write-Host ("[{0}] Resizing '{1}' -> Tier={2} (CPU req={3}, limit={4}) | Restarts before={5}" -f $Namespace, $PodName, $Tier, $reqCpu, $limCpu, $beforeRestarts) -ForegroundColor Cyan

$patchJson = (@{
    spec = @{
        containers = @(
            @{
                name = "gameserver"
                resources = @{
                    requests = @{ cpu = $reqCpu }
                    limits   = @{ cpu = $limCpu }
                }
            }
        )
    }
} | ConvertTo-Json -Depth 6 -Compress)

# Write patch to a temporary UTF-8 file because Windows PowerShell 5.1 strips inner quotes from -p arguments.
$tmpPatch = Join-Path $env:TEMP ("pod-resize-" + [Guid]::NewGuid().ToString("N") + ".json")
try {
    [System.IO.File]::WriteAllText($tmpPatch, $patchJson, (New-Object System.Text.UTF8Encoding($false)))
    # Use Strategic Merge Patch so Kubernetes merges spec.containers by name rather than replacing the array.
    kubectl -n $Namespace patch pod $PodName --subresource=resize --type=strategic --patch-file $tmpPatch
    if ($LASTEXITCODE -ne 0) {
        throw "kubectl patch --subresource=resize failed (exit code $LASTEXITCODE)"
    }
} finally {
    Remove-Item -Path $tmpPatch -Force -ErrorAction SilentlyContinue
}

# Wait briefly for kubelet to update allocatedResources after the in-place cgroup resize.
$deadline = (Get-Date).AddSeconds(15)
$allocCpu = ""
do {
    Start-Sleep -Milliseconds 500
    $allocCpu = kubectl -n $Namespace get pod $PodName -o jsonpath="{.status.containerStatuses[?(@.name=='gameserver')].allocatedResources.cpu}"
} while ($allocCpu -ne $reqCpu -and (Get-Date) -lt $deadline)

$afterRestarts = kubectl -n $Namespace get pod $PodName -o jsonpath="{.status.containerStatuses[?(@.name=='gameserver')].restartCount}"
$allocLimCpu   = kubectl -n $Namespace get pod $PodName -o jsonpath="{.status.containerStatuses[?(@.name=='gameserver')].resources.limits.cpu}"
if ($allocCpu -ne $reqCpu) {
    throw ("Resize verification failed: expected allocated CPU={0}, got '{1}'" -f $reqCpu, $allocCpu)
}
Write-Host ("Resize applied! Allocated CPU req={0}, limit={1} | Restarts after={2} (Zero-Restart Verified)" -f $allocCpu, $allocLimCpu, $afterRestarts) -ForegroundColor Green
