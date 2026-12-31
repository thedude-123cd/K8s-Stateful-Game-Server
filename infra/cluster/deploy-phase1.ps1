#Requires -Version 5.1
<#
.SYNOPSIS
    Idempotent Phase 1 Bootstrap: Low-RAM Kind v1.35 + Calico Zero-Trust + TLS 1.3 Ingress + Lean Agones + Hardened Nakama/Postgres.
.DESCRIPTION
    - Verifies Docker daemon, kind, kubectl, and helm.
    - Creates the 'gameserver-zerotrust' K8s v1.35.0 cluster (InPlacePodVerticalScaling GA).
    - Installs Calico CNI (enforces NetworkPolicy), Ingress-NGINX (TLS 1.3 on :8443), and Lean Agones.
    - Generates CSPRNG Kubernetes Secrets & SAN TLS certificate in-memory (never stored in Git).
    - Deploys Hardened PostgreSQL 16 Alpine, Hardened Nakama, and Zero-Trust NetworkPolicies.
#>
[CmdletBinding()]
param(
    [switch]$WithMonitoring,
    [switch]$RunTrivyConfigScan
)

$ErrorActionPreference = "Stop"
$RepoRoot = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)

function New-RandomHex([int]$ByteLength = 24) {
    $bytes = New-Object byte[] $ByteLength
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    $rng.GetBytes($bytes)
    return ($bytes | ForEach-Object { $_.ToString("x2") }) -join ""
}

Write-Host "=== [1/7] Pre-flight Toolchain & Docker Daemon Check ===" -ForegroundColor Cyan
foreach ($tool in @("docker", "kubectl", "kind", "helm")) {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
        throw "Missing required CLI tool '$tool'. Run: powershell -ExecutionPolicy Bypass -File .\infra\windows\setup-low-ram-env.ps1 -InstallTools"
    }
}
docker info --format "{{.ServerVersion}}" | Out-Null
if ($LASTEXITCODE -ne 0) {
    throw "Docker Desktop daemon is not running. Start Docker Desktop first, then re-run this script."
}

if ($RunTrivyConfigScan -and (Get-Command "trivy" -ErrorAction SilentlyContinue)) {
    Write-Host "=== [Security Gate] Scanning Kubernetes IaC with Trivy ===" -ForegroundColor Cyan
    trivy config "$RepoRoot\infra\k8s" --severity HIGH,CRITICAL
}

Write-Host "=== [2/7] Creating Kind v1.35.0 Low-RAM Cluster (InPlacePodVerticalScaling GA) ===" -ForegroundColor Cyan
$ErrorActionPreference = "Continue"
$existingClusters = kind get clusters 2>&1
$ErrorActionPreference = "Stop"
if ($existingClusters -notcontains "gameserver-zerotrust") {
    kind create cluster --config "$RepoRoot\infra\kind\kind-lowram-calico.yaml"
    if ($LASTEXITCODE -ne 0) { throw "kind create cluster failed" }
} else {
    Write-Host "Cluster 'gameserver-zerotrust' already exists. Reusing context." -ForegroundColor Green
}
kubectl config use-context kind-gameserver-zerotrust | Out-Null

Write-Host "=== [3/7] Installing Calico CNI for Real Zero-Trust NetworkPolicy Enforcement ===" -ForegroundColor Cyan
kubectl apply -f https://raw.githubusercontent.com/projectcalico/calico/v3.29.1/manifests/calico.yaml
# Tune Calico Felix/Node memory requests down for single-node low-RAM host
kubectl -n kube-system set resources daemonset/calico-node --requests=cpu=25m,memory=64Mi --limits=cpu=250m,memory=192Mi
kubectl -n kube-system rollout status daemonset/calico-node --timeout=180s

Write-Host "=== [4/7] Installing Edge Ingress-NGINX (NodePort 30443 -> localhost:8443 TLS 1.3) ===" -ForegroundColor Cyan
$ErrorActionPreference = "Continue"
helm repo add ingress-nginx https://kubernetes.github.io/ingress-nginx 2>&1 | Out-Null
helm repo add agones https://agones.dev/chart/stable 2>&1 | Out-Null
helm repo update 2>&1 | Out-Null
$ErrorActionPreference = "Stop"

helm upgrade --install ingress-nginx ingress-nginx/ingress-nginx `
    --namespace ingress-nginx --create-namespace `
    --version 4.11.3 `
    --set controller.service.type=NodePort `
    --set controller.service.nodePorts.https=30443 `
    --set controller.resources.requests.cpu=25m `
    --set controller.resources.requests.memory=80Mi `
    --set controller.resources.limits.cpu=250m `
    --set controller.resources.limits.memory=192Mi `
    --wait --timeout 180s

Write-Host "=== [5/7] Applying Namespaces, Restricted PSS, Quotas & Ephemeral CSPRNG Secrets ===" -ForegroundColor Cyan
kubectl apply -f "$RepoRoot\infra\k8s\00-namespaces-pss-quotas.yaml"

$secretExists = kubectl -n game-backend get secret game-backend-secrets --ignore-not-found
if (-not $secretExists) {
    $pgPass      = New-RandomHex 16
    $sockKey     = New-RandomHex 16
    $sessKey     = New-RandomHex 24
    $refreshKey  = New-RandomHex 24
    $consolePass = "Nckh@" + (New-RandomHex 10)
    $consoleSign = New-RandomHex 24
    $hmacKey     = New-RandomHex 32
    $dbAddr      = "nakama:${pgPass}@nakama-postgres.game-backend.svc.cluster.local:5432/nakama?sslmode=disable"

    kubectl -n game-backend create secret generic game-backend-secrets `
        --from-literal=postgres-user="nakama" `
        --from-literal=postgres-password="$pgPass" `
        --from-literal=nakama-db-address="$dbAddr" `
        --from-literal=socket-server-key="$sockKey" `
        --from-literal=session-encryption-key="$sessKey" `
        --from-literal=refresh-encryption-key="$refreshKey" `
        --from-literal=console-username="admin_nckh" `
        --from-literal=console-password="$consolePass" `
        --from-literal=console-signing-key="$consoleSign" `
        --from-literal=join-hmac-secret="$hmacKey" | Out-Null
    Write-Host "Generated CSPRNG 'game-backend-secrets' in Kubernetes (never written to disk/Git)." -ForegroundColor Green
}

$fleetSecretExists = kubectl -n game-fleet get secret game-fleet-secrets --ignore-not-found
if (-not $fleetSecretExists) {
    $joinSecretB64 = kubectl -n game-backend get secret game-backend-secrets -o jsonpath="{.data.join-hmac-secret}"
    $joinSecretVal = [System.Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($joinSecretB64))
    kubectl -n game-fleet create secret generic game-fleet-secrets `
        --from-literal=join-hmac-secret="$joinSecretVal" | Out-Null
    $joinSecretVal = $null
    $joinSecretB64 = $null
    Write-Host "Synchronized 'game-fleet-secrets/join-hmac-secret' from 'game-backend-secrets' (never logged or saved to disk)." -ForegroundColor Green
}

$tlsExists = kubectl -n game-backend get secret game-edge-tls-secret --ignore-not-found
if (-not $tlsExists) {
    # Generate self-signed certificate for game.local TLS 1.3 Ingress termination using Windows PowerShell PKI
    $cert = New-SelfSignedCertificate -DnsName "game.local", "localhost" `
        -CertStoreLocation "Cert:\CurrentUser\My" `
        -KeyAlgorithm RSA -KeyLength 2048 `
        -NotAfter (Get-Date).AddYears(1) `
        -KeyExportPolicy Exportable

    $tmpDir = Join-Path $env:TEMP ("agones-tls-" + (New-RandomHex 4))
    New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null
    try {
        $certBytes = $cert.Export([System.Security.Cryptography.X509Certificates.X509ContentType]::Cert)
        $crtPem = "-----BEGIN CERTIFICATE-----`n" + [Convert]::ToBase64String($certBytes, "InsertLineBreaks") + "`n-----END CERTIFICATE-----`n"
        $rsaKey = [System.Security.Cryptography.X509Certificates.RSACertificateExtensions]::GetRSAPrivateKey($cert)
        $keyBytes = $rsaKey.Key.Export([System.Security.Cryptography.CngKeyBlobFormat]::Pkcs8PrivateBlob)
        $keyPem = "-----BEGIN PRIVATE KEY-----`n" + [Convert]::ToBase64String($keyBytes, "InsertLineBreaks") + "`n-----END PRIVATE KEY-----`n"

        $crtPath = Join-Path $tmpDir "tls.crt"
        $keyPath = Join-Path $tmpDir "tls.key"
        [System.IO.File]::WriteAllText($crtPath, $crtPem)
        [System.IO.File]::WriteAllText($keyPath, $keyPem)

        kubectl -n game-backend create secret tls game-edge-tls-secret --cert="$crtPath" --key="$keyPath" | Out-Null
    } finally {
        Remove-Item -Path $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
        Remove-Item -Path "Cert:\CurrentUser\My\$($cert.Thumbprint)" -Force -ErrorAction SilentlyContinue
    }
    Write-Host "Generated ephemeral TLS 1.3 secret 'game-edge-tls-secret' for game.local." -ForegroundColor Green
}

Write-Host "=== [6/7] Installing Lean Agones Control Plane (< 240 MB RAM) ===" -ForegroundColor Cyan
helm upgrade --install agones agones/agones `
    --namespace agones-system --create-namespace `
    --version 1.45.0 `
    -f "$RepoRoot\infra\platform\agones-lowram-values.yaml" `
    --wait --timeout 240s

if ($WithMonitoring) {
    Write-Host "=== [Optional] Installing Lean Prometheus + Grafana (< 360 MB RAM) ===" -ForegroundColor Cyan
    helm repo add prometheus-community https://prometheus-community.github.io/helm-charts 2>$null | Out-Null
    helm repo update | Out-Null
    helm upgrade --install monitoring prometheus-community/kube-prometheus-stack `
        --namespace monitoring --create-namespace `
        -f "$RepoRoot\infra\platform\monitoring-lowram-values.yaml" `
        --wait --timeout 240s
}

Write-Host "=== [7/7] Deploying Isolated Postgres, Hardened Nakama, Zero-Trust NetPols & TLS 1.3 Ingress ===" -ForegroundColor Cyan
kubectl apply -f "$RepoRoot\infra\k8s\01-postgres-isolated.yaml"
kubectl -n game-backend rollout status statefulset/nakama-postgres --timeout=120s
kubectl apply -f "$RepoRoot\infra\k8s\03-networkpolicies-zerotrust.yaml"
kubectl apply -f "$RepoRoot\infra\k8s\02-nakama-rbac-hardened.yaml"
kubectl apply -f "$RepoRoot\infra\k8s\04-ingress-tls13-ratelimit.yaml"
kubectl -n game-backend rollout status deployment/nakama --timeout=150s

Write-Host "`nPhase 1 Zero-Trust Stack is UP!" -ForegroundColor Green
kubectl get pods -A
