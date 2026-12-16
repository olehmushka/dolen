# backend

Go module. Bounded-context layout (Three Dots Labs style), wired with uber.fx:

```
cmd/server/main.go     fx.New(...) wiring only
internal/<context>/
  domain/              entities, value objects, rules; no outer imports
  app/                 use cases; declares the interfaces it needs
  ports/               inbound: http, grpc, mqtt subscribers
  adapters/            outbound: postgres, mqtt publisher, clients
  module.go            fx.Module for the context
internal/platform/     config, logging, db, fx base
test/                  integration tests
```

First contexts: devices, telemetry, alerting.

## Platform

`internal/platform` is technical plumbing only (no domain logic). `platform.Module` provides `Config`, `*slog.Logger`, `*pgxpool.Pool` and `*http.ServeMux`; contexts register routes on the mux (`mux.Handle("GET /alerts", h)`).

Start order: Postgres ping (retried until the fx start timeout), migrations, HTTP listen. Stop runs in reverse: the HTTP server drains within `SHUTDOWN_TIMEOUT`, then the pool closes.

| Env var | Default | Meaning |
| --- | --- | --- |
| `DATABASE_URL` | required | Postgres URL; holds a credential, never logged |
| `HTTP_ADDR` | `:8080` | Listen address |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `LOG_FORMAT` | `json` | `json` or `text` |
| `SHUTDOWN_TIMEOUT` | `10s` | Grace period for in-flight requests |

`GET /healthz` returns 200 `{"status":"ok"}` when Postgres answers a ping, 503 otherwise. `server -healthcheck` probes it on loopback for the container healthcheck.

## Migrations

`migrations/` holds one global [goose](https://github.com/pressly/goose) sequence for every context, embedded in the binary and applied at startup. Add the next numbered file, e.g. `00002_devices.sql`, with `-- +goose Up` and `-- +goose Down` sections. Never edit a migration that is merged.

## Run

```sh
make up                                  # whole stack in Docker, from the repo root
go test -race ./...                      # unit tests, no Docker needed
DATABASE_URL=postgres://dolen:dolen-dev-only@127.0.0.1:5432/dolen?sslmode=disable \
  LOG_FORMAT=text HTTP_ADDR=127.0.0.1:8081 go run ./cmd/server   # against the compose Postgres
```

Go version: the `go` directive in `go.mod` and the `golang` image in `Dockerfile` move together.
