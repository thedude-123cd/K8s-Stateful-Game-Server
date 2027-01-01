# Few-Shot Templates (`WRONG vs RIGHT`) for DeepSeek Coder

DeepSeek Coder follows concrete `WRONG vs RIGHT` patterns far more reliably than prose rules. Always mirror the `RIGHT` patterns below.

---

## 1. Dockerfile (Skill `S3`)

### WRONG (Will be rejected by `verify-deepseek-output.ps1` & Trivy)
```dockerfile
FROM golang:latest
WORKDIR /app
COPY . .
RUN go build -o server ./cmd/server
CMD ["./server"]
```

### RIGHT (Multi-stage, pinned version, Distroless non-root `65532`)
```dockerfile
FROM golang:1.27.5-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/gameserver ./cmd/gameserver

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/gameserver /gameserver
USER 65532:65532
ENTRYPOINT ["/gameserver"]
```

---

## 2. Agones `Fleet` YAML (Skills `S2` + `S3`)

### WRONG (Missing `scheduling`, `health`, `limits`, `securityContext`, uses `:latest`)
```yaml
spec:
  replicas: 2
  template:
    spec:
      template:
        spec:
          containers:
            - name: gameserver
              image: myrepo/gameserver:latest
```

### RIGHT (All NCKH & Zero-Trust invariants satisfied)
```yaml
apiVersion: agones.dev/v1
kind: Fleet
metadata:
  name: stateful-gameserver
  namespace: game-fleet
spec:
  replicas: 2
  scheduling: Packed # Experiment 2: switch between Packed and Distributed
  template:
    spec:
      health:
        initialDelaySeconds: 5
        periodSeconds: 2
        failureThreshold: 3
      ports:
        - name: udp-game
          portPolicy: Dynamic
          containerPort: 7654
          protocol: UDP
      template:
        spec:
          securityContext:
            runAsNonRoot: true
            runAsUser: 65532
            seccompProfile:
              type: RuntimeDefault
          containers:
            - name: gameserver
              image: local/gameserver:v1.0.0
              env:
                - name: GOMEMLIMIT
                  value: "28MiB"
                - name: GOGC
                  value: "50"
              resources:
                requests:
                  cpu: "10m"
                  memory: "20Mi"
                limits:
                  cpu: "40m"
                  memory: "36Mi"
              securityContext:
                allowPrivilegeEscalation: false
                readOnlyRootFilesystem: true
                capabilities:
                  drop: ["ALL"]
```

---

## 3. Agones Custom Webhook Response in Go (Skill `S2`)

### WRONG (Forgets `UID`, no `minReplicas`/`maxReplicas`, no cooldown)
```go
resp := FleetAutoscaleResponse{Scale: true, Replicas: req.Status.AllocatedReplicas + 5}
```

### RIGHT (Echoes `UID`, enforces `[min, max]`, never drops below `Allocated + B_min`, cooldown on scale-in)
```go
func computeTarget(req FleetAutoscaleRequest, dynamicBuffer, minRep, maxRep int32, canScaleIn bool) FleetAutoscaleResponse {
    floor := req.Status.AllocatedReplicas + dynamicBuffer
    if floor < minRep {
        floor = minRep
    }
    if floor > maxRep {
        floor = maxRep
    }
    current := req.Status.Replicas
    if floor < current && !canScaleIn {
        return FleetAutoscaleResponse{UID: req.UID, Scale: false, Replicas: current}
    }
    return FleetAutoscaleResponse{
        UID:      req.UID,
        Scale:    floor != current,
        Replicas: floor,
    }
}
```

---

## 4. Windows PowerShell 5.1 Script (Skill `S4`)

### WRONG (Bash `&&`, unbraced `${var}:`, breaks on Windows PowerShell 5.1)
```powershell
go vet ./... && go test ./...
echo "Status: $name: OK"
```

### RIGHT (PowerShell 5.1 clean)
```powershell
#Requires -Version 5.1
$ErrorActionPreference = "Stop"
go vet ./...
if ($LASTEXITCODE -ne 0) { throw "go vet failed" }
go test -count=1 ./...
if ($LASTEXITCODE -ne 0) { throw "go test failed" }
Write-Host ("Status: ${name}: OK")
```
