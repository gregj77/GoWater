# GoWater

Go service for controlling an ESP32 water-tank controller through the
`gRPCModbusAdapter`. It exposes:

- a REST API (`/api/v1`),
- a Prometheus metrics endpoint (`:9091/metrics`),
- a small embedded web UI (`http://localhost:8088/`).

The UI is vanilla HTML/CSS/JavaScript with a vendored jQuery, served from the
Go binary through `embed.FS`. There is no Node build step.

## Quick start

Requirements: Go 1.26+ and a reachable adapter (default `localhost:9090`).

```powershell
go run ./cmd/server
```

Open http://localhost:8088/ for the dashboard. Health is available at
`http://localhost:8088/health`; metrics are served separately on
`http://localhost:9091/metrics`.

## Configuration

All settings are read from environment variables:

| Variable | Default | Meaning |
| :--- | :--- | :--- |
| `GOWATER_GRPC_HOST` | `localhost` | Adapter host |
| `GOWATER_GRPC_PORT` | `9090` | Adapter gRPC port |
| `GOWATER_GRPC_TIMEOUT` | `10s` | Per-call timeout |
| `GOWATER_HTTP_HOST` | `` (all interfaces) | HTTP listen host |
| `GOWATER_HTTP_PORT` | `8088` | HTTP/UI port |
| `GOWATER_METRICS_HOST` | `` | Metrics listen host |
| `GOWATER_METRICS_PORT` | `9091` | Metrics port |
| `GOWATER_STATUS_READ_INTERVAL` | `60s` | Status stream interval |
| `GOWATER_ENERGY_READ_INTERVAL` | `45s` | Energy stream interval |
| `GOWATER_RULES_READ_INTERVAL` | `600s` | Rules stream interval |
| `GOWATER_CONFIG_READ_INTERVAL` | `600s` | Config stream interval |

Write retries, read retries and HTTP timeouts are configurable through the
`GOWATER_GRPC_*RETRY_*` and `GOWATER_HTTP_*` variables; see
`internal/config/config.go` for the complete list.

## API

Reads are served from the in-memory cache; writes are sent synchronously to the
adapter and return `204 No Content` on success.

| Method | Path | Purpose |
| :--- | :--- | :--- |
| `GET` | `/api/v1/watertank/status` | Tank temperatures, boiler output, heat-pump relay |
| `GET` | `/api/v1/watertank/rules` | Merged active/enabled rules |
| `GET` | `/api/v1/watertank/config` | Writable configuration |
| `GET` | `/api/v1/energy/current` | Current energy balance |
| `PUT` | `/api/v1/watertank/boiler` | `{"setpoint":"REQUEST_55_CELSIUS"}` |
| `PUT` | `/api/v1/watertank/heatpump` | `{"on":true}` |
| `PUT` | `/api/v1/watertank/rules/{name}` | `{"enabled":true}` |
| `PUT` | `/api/v1/watertank/config` | `{"group":"minTemp","param":"target","value":55}` |
| `POST` | `/api/v1/watertank/config/reset` | `{"mask":65535}` |
| `POST` | `/api/v1/energy/balance` | `{"watts":-700}` |

Errors use RFC 9457 `application/problem+json` with `title`, `detail`, `status`
and optional field-level `errors`.

The full design, endpoint semantics, scheduler plan and metric list are in
[`implementation.md`](implementation.md).

## Development

```powershell
gofmt -w cmd internal ui
go build ./...
go vet ./...
go test ./...
```

`go test -race ./...` is recommended on systems with CGO enabled; CI runs it on
Ubuntu. The UI has no separate test runner; its static files are covered by
`ui/embed_test.go`, and the HTTP route is covered by `internal/api` tests.

## Docker

```powershell
docker build -t gowater .
docker run --rm -p 8088:8088 -p 9091:9091 gowater
```

The image is built in one Go stage and one minimal Alpine stage; the UI is
already inside the binary. The container healthcheck calls `GET /health` on
port `8088`.