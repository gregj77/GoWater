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
| `GOWATER_SCHEDULES_DIR` | `schedules` | Directory holding one JSON file per schedule (bind it to a persistent volume) |
| `GOWATER_SCHEDULER_TICK` | `30s` | How often the scheduler evaluates due schedule triggers |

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
| `PUT` | `/api/v1/watertank/debug` | `{"potStep":100,"relay":true}` — manual override; disables every other rule |
| `DELETE` | `/api/v1/watertank/debug` | — release the override and restore the previous rules |
| `POST` | `/api/v1/energy/balance` | `{"watts":-700}` |
| `GET` | `/api/v1/schedules` | Stored schedules with their next run |
| `POST` | `/api/v1/schedules` | Create a schedule (one JSON file) |
| `PUT` | `/api/v1/schedules/{id}` | Update a schedule |
| `DELETE` | `/api/v1/schedules/{id}` | Delete a schedule |

Errors use RFC 9457 `application/problem+json` with `title`, `detail`, `status`
and optional field-level `errors`.

`/api/v1/energy/history` serves the readings kept in memory: one sample per
`GOWATER_ENERGY_READ_INTERVAL` (512 samples, i.e. ≈6.5 h at the default 45 s),
oldest first, each with the time the adapter reported it. The buffer is not
persisted, so it restarts empty with the process. The dashboard plots it with
production (negative watts) below and import (positive watts) above the zero
line.

Boiler setpoint/output, heat-pump relay and heating progress are read-only live
values controlled by the ESP32 rules. The only manual exception is the **Debug
override** card (`PUT` / `DELETE /api/v1/watertank/debug`): it takes exclusive
control (disabling every other rule) to drive the boiler potentiometer and the
heat-pump relay directly, and releasing it restores the rules that were enabled
before (or the controller's default policy). Set the pot with the numeric field
(0–255, `232` ≈ 90 °C idle) and the relay with the checkbox.

Rules are not streamed: `GET /api/v1/watertank/rules` reads
`WATER_TANK_RULE_STATE` on demand — on the first dashboard load, from the topbar
Refresh, and again after any rule or rule-config change. Each entry carries the
running/enabled policy bits plus the rule's lifecycle state (`RUNNING`, `IDLE`,
`COMPLETED`, `TRIPPED`, `DISABLED`).

### Schedules

Schedules turn rules on and off on a timetable. There is no database: each
schedule is a single JSON file in `GOWATER_SCHEDULES_DIR` (one file per entry),
so the set survives restarts when that directory is a mounted volume, and you can
inspect, version or hand-edit it.

```json
{
  "id": "min-temp-autumn",
  "name": "MIN_TEMPERATURE — heating season",
  "trigger": { "type": "cron", "expr": "0 0 15 10 *", "timezone": "Europe/Warsaw" },
  "action": { "type": "set_rule", "rule": "MIN_TEMPERATURE", "enabled": true },
  "lastRun": "2026-10-15T00:00:00Z"
}
```

- `trigger.type: "cron"` uses the standard 5 fields (minute hour day month
  weekday), evaluated in `timezone` (default `Europe/Warsaw`).
- `trigger.type: "once"` fires a single time at `at` (RFC3339).
- `action.type: "set_rule"` enables or disables one rule; for the one-shot rules
  (`HOT_WATER_BOOST`, `LEGIONELLA`) enabling also triggers a run.

The scheduler evaluates every `GOWATER_SCHEDULER_TICK` and only looks at the
window since the previous tick, so occurrences missed while the service was down
are **not** replayed: a `once` whose moment passed while GoWater was offline is
skipped (logged once as a warning), and one that already ran never repeats. There
is no per-schedule enabled flag — a schedule runs for as long as its file exists,
so deleting the file (or the row) is what stops it. Files are written atomically
(temp file + rename), so a mounted volume never observes a partial file. The
dashboard card **Schedules** (collapsed by default) lists them with the next run
and offers add/edit/delete.

An action that *fails* (adapter down, write rejected) is retried on the following
ticks — about ten attempts — before its occurrence is dropped with a warning, so a
brief outage never swallows a schedule. Creating a `once` whose moment is already
in the past is rejected with `422`, because such a schedule would never run.

The card re-reads the schedules once a minute (a directory read, no adapter
traffic) and, when a run shows up, shows a toast and refreshes the Rules table —
so a fire in the background does not go unnoticed.

Every fire is logged: `scheduler started` with the directory and tick at startup,
`scheduled action executed` (schedule id, rule, whether it enabled or disabled it,
and the exact occurrence in `firedAt`) on success, and warnings when an action
fails (`will retry`), when all retries are exhausted, when a one-shot was missed
while GoWater was offline, or when a hand-edited file carries a broken trigger.

The full design, endpoint semantics, scheduler internals and metric list are in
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

The image is published to **Docker Hub** by the Docker steps in
`.github/workflows/go-ci.yml` (after the build and tests) — on push to `main` as
`latest` + the version, on pull requests as `debug` + `<version>-SNAPSHOT` —
built for `linux/amd64` and `linux/arm64`:

```powershell
docker run --rm -p 8088:8088 -p 9091:9091 `
  -e GOWATER_GRPC_HOST=host.docker.internal `
  -v ${PWD}/schedules:/home/appuser/schedules `
  pejs77/gowater:latest
```

`docker-compose.yml` wraps the same thing (and can build from source with
`docker compose up --build`):

```powershell
docker compose up
```

The workflow needs two repository secrets: `DOCKER_USER` and `DOCKER_PASSWORD`
(a Docker Hub access token). Notes:

- `tzdata` is installed, so per-schedule cron timezones (`Europe/Warsaw`) work.
- The runtime user is `appuser` (uid `10001`), so a bind-mounted schedules
  directory must be writable by that uid on Linux.
- `VERSION` is passed as a build arg, so `/health` (and the footer) report the
  released version instead of `dev`.
- The container healthcheck calls `GET /health` on port `8088`.