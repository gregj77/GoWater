# GoWater – statically linked server with the embedded vanilla UI.
FROM golang:1.26-alpine AS builder

RUN apk add --no-cache git ca-certificates

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /server ./cmd/server

# Production image: only the binary. UI assets are embedded in it.
FROM alpine:3.22

RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -u 10001 appuser

USER appuser
WORKDIR /home/appuser

COPY --from=builder /server ./server

EXPOSE 8088 9091

HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
    CMD wget -q -O - http://127.0.0.1:8088/health >/dev/null || exit 1

ENTRYPOINT ["./server"]