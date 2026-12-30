# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/server ./cmd/server
COPY internal/domain ./internal/domain
COPY internal/syncproto ./internal/syncproto
COPY internal/server ./internal/server

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=0.1.0
ARG COMMIT=dev
ARG BUILD_DATE=""

RUN CGO_ENABLED=0 GOOS="${TARGETOS:-linux}" GOARCH="${TARGETARCH:-amd64}" \
    go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildDate=${BUILD_DATE}" \
    -o /out/tickgo-server ./cmd/server

FROM alpine:3.21

LABEL org.opencontainers.image.title="TickGo Sync Server" \
      org.opencontainers.image.description="Self-hosted offline-first SQLite sync server for TickGo" \
      org.opencontainers.image.source="https://github.com/futuretea/TickGo"

# Pin deterministic UID/GID (10001:10001) so host bind-mounts and named volumes behave predictably.
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -g 10001 -S tickgo \
 && adduser -u 10001 -S -G tickgo -h /data tickgo \
 && mkdir -p /data \
 && chown -R 10001:10001 /data \
 && chmod 0700 /data

COPY --from=builder /out/tickgo-server /usr/local/bin/tickgo-server

USER 10001:10001
WORKDIR /data
VOLUME ["/data"]

ENV TICKGO_ADDR="0.0.0.0:8080" \
    TICKGO_DB_PATH="/data/tickgo-server.db" \
    TICKGO_ALLOW_REGISTRATION="false" \
    TICKGO_TRUST_PROXY="false"

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD ["/usr/local/bin/tickgo-server", "healthcheck"]

ENTRYPOINT ["/usr/local/bin/tickgo-server"]
