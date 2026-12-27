# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/server ./cmd/server
COPY internal/domain ./internal/domain
COPY internal/syncproto ./internal/syncproto
COPY internal/server ./internal/server

RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/tickgo-server ./cmd/server

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S tickgo \
 && adduser -S -G tickgo -h /data tickgo \
 && mkdir -p /data \
 && chown -R tickgo:tickgo /data

COPY --from=builder /out/tickgo-server /usr/local/bin/tickgo-server

USER tickgo
WORKDIR /data
VOLUME ["/data"]

ENV TICKGO_ADDR="0.0.0.0:8080" \
    TICKGO_DB_PATH="/data/tickgo-server.db" \
    TICKGO_ALLOW_REGISTRATION="true" \
    TICKGO_TRUST_PROXY="false"

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1

ENTRYPOINT ["/usr/local/bin/tickgo-server"]
