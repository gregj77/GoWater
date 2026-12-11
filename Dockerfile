# GoWater – statically linked server with the embedded vanilla UI.
# The builder runs on the build host ($BUILDPLATFORM) and cross-compiles for the
# target via TARGETOS/TARGETARCH, so multi-arch builds need no emulation.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder

# Build metadata stamped into internal/version (see the Go CI / Docker workflows).
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_TIME=unknown
# Set by buildx for cross-platform builds; fall back to the native toolchain.
ARG TARGETOS
ARG TARGETARCH

RUN apk add --no-cache git ca-certificates

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS="${TARGETOS:-linux}" GOARCH="${TARGETARCH:-$(go env GOARCH)}" \
    go build -trimpath \
    -ldflags "-s -w -X github.com/gregj77/GoWater/internal/version.Version=${VERSION} -X github.com/gregj77/GoWater/internal/version.Commit=${COMMIT} -X github.com/gregj77/GoWater/internal/version.BuildTime=${BUILD_TIME}" \
    -o /server ./cmd/server

# Production image: only the binary. UI assets are embedded in it.
FROM alpine:3.22

RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -u 10001 appuser

USER appuser
WORKDIR /home/appuser

COPY --from=builder /server ./server

# Schedules are one JSON file per entry; mount a volume here to keep them.
ENV GOWATER_SCHEDULES_DIR=/home/appuser/schedules

EXPOSE 8088 9091

HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
    CMD wget -q -O - http://127.0.0.1:8088/health >/dev/null || exit 1

ENTRYPOINT ["./server"]