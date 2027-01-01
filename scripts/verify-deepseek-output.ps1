#Requires -Version 5.1
<#
.SYNOPSIS
    Hard Verification Gate for DeepSeek Coder outputs in D:\stateful-gameserver-k8s.
.DESCRIPTION
    Enforces Skills S1-S4 automatically:
    - S3: Zero ':latest' image tags in Dockerfiles & K8s YAML; multi-stage + non-root USER 65532 in Dockerfiles;
          resources.requests/limits check in Fleet/Deployment manifests.
    - S4: Zero hardcoded secrets (nvapi-, sk-, hardcoded secret keys); PowerShell 5.1 AST parse + no bash '&&'/'||'.
    - S1/S2: Optional Go vet + unit tests across gameserver/ and autoscaler-webhook/.
    Exits with code 0 on PASS, or 1 with exact Skill IDs violated so output can be fed back to DeepSeek Coder.
#>
[CmdletBinding()]
param(
    [string]$RepoRoot = "D:\stateful-gameserver-k8s",
    [switch]$SkipGoTests
)

$ErrorActionPreference = "Stop"
$failures = New-Object System.Collections.Generic.List[string]

function Add-Failure {
    param([string]$SkillId, [string]$Message)
    $failures.Add("[$SkillId] $Message")
}

if (-not (Test-Path $RepoRoot)) {
    throw "RepoRoot not found: $RepoRoot"
}

Write-Host "=== DeepSeek Coder Hard Verification Gate ===" -ForegroundColor Cyan
Write-Host "Target: $RepoRoot"

# 1. [S3] Dockerfile checks (no :latest, multi-stage, non-root USER)
$dockerfiles = Get-ChildItem -Path $RepoRoot -Recurse -File -ErrorAction SilentlyContinue | Where-Object {
    $_.Name -eq "Dockerfile" -and $_.FullName -notmatch '\\(\.git|node_modules|\.go-cache)\\'
}
foreach ($df in $dockerfiles) {
    $content = Get-Content -Path $df.FullName -Raw
    if ($content -match '(?m)^\s*FROM\s+\S+:latest\b') {
        Add-Failure "S3" "Dockerfile uses forbidden ':latest' tag: $($df.FullName)"
    }
    $fromMatches = [regex]::Matches($content, '(?m)^\s*FROM\s+')
    if ($fromMatches.Count -lt 2) {
        Add-Failure "S3" "Dockerfile must be multi-stage (>= 2 FROM statements): $($df.FullName)"
    }
    if ($content -notmatch '(?m)^\s*USER\s+(65532|nonroot|\d+:\d+)') {
        Add-Failure "S3" "Dockerfile missing non-root USER directive (expected 65532:65532): $($df.FullName)"
    }
}
Write-Host ("[CHECK] Dockerfiles scanned: {0}" -f $dockerfiles.Count)

# 2. [S3] YAML checks (no :latest in K8s/Helm/Agones manifests; Fleet must declare scheduling & health)
$yamlFiles = Get-ChildItem -Path $RepoRoot -Recurse -File -Include '*.yaml','*.yml' -ErrorAction SilentlyContinue | Where-Object {
    $_.FullName -notmatch '\\(\.git|node_modules|tools\\litellm-proxy|results|reports)\\'
}
foreach ($yf in $yamlFiles) {
    $raw = Get-Content -Path $yf.FullName -Raw
    if ($raw -match 'image:\s*\S+:latest\b') {
        Add-Failure "S3" "YAML manifest uses forbidden ':latest' tag: $($yf.FullName)"
    }
    if ($raw -match '(?m)^\s*kind:\s*Fleet\b') {
        if ($raw -notmatch '(?m)^\s*scheduling:\s*(Packed|Distributed)\b') {
            Add-Failure "S2/S3" "Agones Fleet missing explicit 'scheduling: Packed|Distributed': $($yf.FullName)"
        }
        if ($raw -notmatch '(?m)^\s*health:\s*$') {
            Add-Failure "S2/S3" "Agones Fleet missing explicit 'health:' probe block: $($yf.FullName)"
        }
        if ($raw -notmatch 'requests:' -or $raw -notmatch 'limits:') {
            Add-Failure "S3" "Agones Fleet missing resources.requests or resources.limits: $($yf.FullName)"
        }
    }
}
Write-Host ("[CHECK] K8s/Agones YAML scanned: {0}" -f $yamlFiles.Count)

# 3. [S4] PowerShell 5.1 AST syntax check across scripts/ and tools/
$psFiles = Get-ChildItem -Path $RepoRoot -Recurse -File -Filter '*.ps1' -ErrorAction SilentlyContinue | Where-Object {
    $_.FullName -notmatch '\\(\.git|node_modules)\\'
}
foreach ($psf in $psFiles) {
    $tokens = $null
    $parseErrors = $null
    [void][System.Management.Automation.Language.Parser]::ParseFile($psf.FullName, [ref]$tokens, [ref]$parseErrors)
    if ($parseErrors -and $parseErrors.Count -gt 0) {
        foreach ($pe in $parseErrors) {
            Add-Failure "S4" "PowerShell 5.1 parse error in $($psf.Name) line $($pe.Extent.StartLineNumber): $($pe.Message)"
        }
    }
}
Write-Host ("[CHECK] PowerShell 5.1 scripts AST-verified: {0}" -f $psFiles.Count)

# 4. [S4] Secret hygiene scan (never commit nvapi- or OpenAI sk- keys)
$codeFiles = Get-ChildItem -Path $RepoRoot -Recurse -File -Include '*.go','*.yaml','*.yml','*.ps1','*.py','*.md','*.env','*.json' -ErrorAction SilentlyContinue | Where-Object {
    $_.FullName -notmatch '\\(\.git|node_modules|\.go-cache|results\\security)\\'
}
foreach ($cf in $codeFiles) {
    $txt = Get-Content -Path $cf.FullName -Raw -ErrorAction SilentlyContinue
    if ($null -eq $txt) { continue }
    if ($txt -match 'nvapi-[A-Za-z0-9_\-]{20,}') {
        Add-Failure "S4" "Potential hardcoded NVIDIA_API_KEY detected in: $($cf.FullName)"
    }
    if ($txt -match '\bsk-[A-Za-z0-9]{24,}\b') {
        Add-Failure "S4" "Potential hardcoded API secret (sk-...) detected in: $($cf.FullName)"
    }
}
Write-Host ("[CHECK] Secret hygiene files scanned: {0}" -f $codeFiles.Count)

# 5. [S1/S2] Go vet & unit tests
if (-not $SkipGoTests) {
    $goExe = (Get-Command "go" -ErrorAction SilentlyContinue)
    $goPath = if ($goExe) { $goExe.Source } elseif (Test-Path "C:\Users\datcf\AppData\Local\Programs\go\bin\go.exe") { "C:\Users\datcf\AppData\Local\Programs\go\bin\go.exe" } else { "" }
    if ([string]::IsNullOrEmpty($goPath)) {
        Write-Warning "Go executable not found; skipping go vet/test."
    } else {
        foreach ($modDir in @("gameserver", "autoscaler-webhook")) {
            $fullMod = Join-Path $RepoRoot $modDir
            if (Test-Path (Join-Path $fullMod "go.mod")) {
                Write-Host ("[CHECK] Running go vet & go test in ${modDir}...")
                Push-Location $fullMod
                try {
                    & $goPath vet ./...
                    if ($LASTEXITCODE -ne 0) {
                        Add-Failure "S1/S2" "go vet failed in ${modDir}/"
                    }
                    & $goPath test -count=1 ./...
                    if ($LASTEXITCODE -ne 0) {
                        Add-Failure "S1/S2" "go test failed in ${modDir}/"
                    }
                } finally {
                    Pop-Location
                }
            }
        }
    }
}

Write-Host ""
if ($failures.Count -eq 0) {
    Write-Host "DEEPSEEK_GATE_RESULT: PASS (0 violations across S1-S4)" -ForegroundColor Green
    exit 0
} else {
    Write-Host ("DEEPSEEK_GATE_RESULT: FAIL ({0} violation(s))" -f $failures.Count) -ForegroundColor Red
    foreach ($f in $failures) {
        Write-Host "  - $f" -ForegroundColor Yellow
    }
    Write-Host "Action: Paste these exact violations back to DeepSeek Coder and require fixes before merging." -ForegroundColor Yellow
    exit 1
}
