# Multi-stage Distroless build for the Agones Custom Webhook Autoscaler & In-Place CPU Resizer
FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" \
    -o /out/autoscaler-webhook ./cmd/webhook

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/autoscaler-webhook /autoscaler-webhook
EXPOSE 8000/tcp
USER 65532:65532
ENTRYPOINT ["/autoscaler-webhook"]
