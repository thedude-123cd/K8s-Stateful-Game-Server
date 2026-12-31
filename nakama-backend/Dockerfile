# Multi-stage hardened Nakama plugin builder -> pinned runtime (non-root UID 65532)
FROM heroiclabs/nakama-pluginbuilder:3.24.2 AS builder
WORKDIR /backend
COPY go.mod ./
COPY internal/ ./internal/
RUN CGO_ENABLED=0 GOOS=linux go test -count=1 ./...

FROM heroiclabs/nakama:3.24.2
USER 65532:65532
EXPOSE 7350 7351 9100
