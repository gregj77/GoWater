# GoWater

Go service for controlling an ESP32 water-tank controller through the
`gRPCModbusAdapter`. It exposes:

- a REST API (`/api/v1`),
- a Prometheus metrics endpoint (`:9091/metrics`),
- a small embedded web UI (`http://localhost:8088/`).

The UI is vanilla HTML/CSS/JavaScript with a vendored jQuery, served from the
Go binary through `embed.FS`. There is no Node build step.

Boiler output and heat-pump relay are read-only live values. Automation rules
are the only control path; `HOT_WATER_BOOST` and `LEGIONELLA` use explicit
Run/Stop actions because they self-disable when done.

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
| `GOWATER_GRPC_TIMEOUT` | `30s` | Per-call timeout (the adapter staggers subscription start times, so on-demand reads can take several seconds) |
| `GOWATER_HTTP_HOST` | `` (all interfaces) | HTTP listen host |
| `GOWATER_HTTP_PORT` | `8088` | HTTP/UI port |
| `GOWATER_METRICS_HOST` | `` | Metrics listen host |
| `GOWATER_METRICS_PORT` | `9091` | Metrics port |
| `GOWATER_STATUS_READ_INTERVAL` | `60s` | Status stream interval |
| `GOWATER_ENERGY_READ_INTERVAL` | `45s` | Energy stream interval |
| `GOWATER_RULES_READ_INTERVAL` | `600s` | Rules freshness window (rules are read on demand, not streamed) |
| `GOWATER_CONFIG_READ_INTERVAL` | `600s` | Config stream interval |

Write retries, read retries and HTTP timeouts are configurable through the
`GOWATER_GRPC_*RETRY_*` and `GOWATER_HTTP_*` variables; see
`internal/config/config.go` for the complete list.

## API

Reads are served from the in-memory cache; writes are sent synchronously to the
adapter and return `204 No Content` on success.

| Method | Path | Purpose |
| :--- | :--- | :--- |
| `GET` | `/api/v1/watertank/status` | Tank temperatures, boiler setpoint/output, heat-pump relay + request count, heating progress |
| `GET` | `/api/v1/watertank/rules` | Rule states, read on demand from the adapter (`WATER_TANK_RULE_STATE`) |
| `GET` | `/api/v1/watertank/config` | Writable configuration |
| `GET` | `/api/v1/energy/current` | Current energy balance |
| `GET` | `/api/v1/energy/history` | Meter history, oldest first: `{"points":[{"at":"…","watts":-700}],"capacity":512}` |
| `PUT` | `/api/v1/watertank/rules/{name}` | `{"enabled":true}` (one-shot rules are also triggered) |
| `PUT` | `/api/v1/watertank/config` | `{"group":"minTemp","param":"target","value":55}` |
| `POST` | `/api/v1/watertank/config/reset` | `{"mask":65535}` |
| `POST` | `/api/v1/energy/balance` | `{"watts":-700}` |

Errors use RFC 9457 `application/problem+json` with `title`, `detail`, `status`
and optional field-level `errors`.

`/api/v1/energy/history` serves the readings kept in memory: one sample per
`GOWATER_ENERGY_READ_INTERVAL` (512 samples, i.e. ≈6.5 h at the default 45 s),
oldest first, each with the time the adapter reported it. The buffer is not
persisted, so it restarts empty with the process. The dashboard plots it with
production (negative watts) below and import (positive watts) above the zero
line.

Boiler setpoint/output, heat-pump relay and heating progress are read-only live
values controlled by the ESP32 rules; there are no manual boiler/heat-pump
override endpoints.

Rules are not streamed: `GET /api/v1/watertank/rules` reads
`WATER_TANK_RULE_STATE` on demand — on the first dashboard load, from the topbar
Refresh, and again after any rule or rule-config change. Each entry carries the
running/enabled policy bits plus the rule's lifecycle state (`RUNNING`, `IDLE`,
`COMPLETED`, `TRIPPED`, `DISABLED`).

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