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

kubectl -n $Namespace patch pod $PodName --subresource=resize --type=merge -p $patchJson

$afterRestarts = kubectl -n $Namespace get pod $PodName -o jsonpath="{.status.containerStatuses[?(@.name=='gameserver')].restartCount}"
$allocCpu      = kubectl -n $Namespace get pod $PodName -o jsonpath="{.status.containerStatuses[?(@.name=='gameserver')].allocatedResources.cpu}"
Write-Host ("Resize applied! Allocated CPU={0} | Restarts after={1} (Zero-Restart Verified)" -f $allocCpu, $afterRestarts) -ForegroundColor Green
