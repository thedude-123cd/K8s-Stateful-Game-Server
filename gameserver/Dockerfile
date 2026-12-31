# syntax=docker/dockerfile:1
# Multi-stage build for the Multi-Room 2v2 Agones GameServer (Phase 2).
# Hardening checklist (k8s-agones-coding-standards.md):
#   - pinned toolchain & base image versions (no :latest)
#   - CGO_ENABLED=0 static binary (runs on distroless, no shell)
#   - non-root UID 65532, readOnlyRootFilesystem-ready (no writes at runtime)
#   - Trivy-clean: no package manager, no secrets baked into the image
# Build (from repo root):
#   docker build -t stateful-gs/multiroom-gameserver:0.1.0 gameserver
# Scan:
#   trivy image --severity HIGH,CRITICAL stateful-gs/multiroom-gameserver:0.1.0

# ---- Stage 1: build ----
FROM golang:1.27.5-bookworm AS build
WORKDIR /src

# The module is dependency-free by design (hermetic offline builds & tests).
COPY go.mod ./
RUN go mod download

COPY . .

# Production builds wire the real Agones SDK lifecycle behind the agones_sdk
# build tag. The SDK is fetched here (image builds have network access) so the
# repository itself stays dependency-free and unit tests remain hermetic.
RUN go get go.agones.dev/sdk-go@v1.4.0 \
 && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -tags agones_sdk \
    -o /out/multiroom-gameserver ./cmd/server

# ---- Stage 2: runtime (distroless static, non-root 65532) ----
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/multiroom-gameserver /multiroom-gameserver

# Game UDP traffic (Agones Dynamic portPolicy maps the host port to 7000).
EXPOSE 7000/udp
# Prometheus metrics + health endpoint.
EXPOSE 9100/tcp

USER 65532:65532

ENTRYPOINT ["/multiroom-gameserver"]
