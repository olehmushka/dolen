# backend

Go module. Bounded-context layout (Three Dots Labs style), wired with uber.fx:

```
cmd/server/main.go     fx.New(...) wiring only
cmd/dolenctl/main.go   admin CLI: platform.RunCLI(...) wiring only
internal/<context>/
  domain/              entities, value objects, rules; no outer imports
  app/                 use cases; declares the interfaces it needs
  ports/               inbound: http, grpc, mqtt subscribers
  adapters/            outbound: postgres, mqtt publisher, clients
  module.go            fx.Module for the context
internal/platform/     config, logging, db, fx base
test/                  integration tests
```

Contexts: homes, devices, telemetry, alerting.

## Platform

`internal/platform` is technical plumbing only (no domain logic). `platform.Module` provides `Config`, `*slog.Logger`, `*pgxpool.Pool` and `*http.ServeMux`; contexts register routes on the mux (`mux.Handle("GET /alerts", h)`). `platform.CLIModule` is the platform for `dolenctl`: `Config`, the pool and a logger on stderr, with no HTTP server and no migrations. Both share `platform.CoreModule` (config and pool).

Start order: Postgres ping (retried until the fx start timeout), migrations, HTTP listen. Stop runs in reverse: the HTTP server drains within `SHUTDOWN_TIMEOUT`, then the pool closes.

| Env var | Default | Meaning |
| --- | --- | --- |
| `DATABASE_URL` | required | Postgres URL; holds a credential, never logged |
| `HTTP_ADDR` | `:8080` | Listen address |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `LOG_FORMAT` | `json` | `json` or `text` |
| `SHUTDOWN_TIMEOUT` | `10s` | Grace period for in-flight requests |

`GET /healthz` returns 200 `{"status":"ok"}` when Postgres answers a ping, 503 otherwise. `server -healthcheck` probes it on loopback for the container healthcheck.

## homes

`internal/homes` is the tenancy context ([ADR 0006](../docs/adr/0006-tenancy-homes.md), data model): homes, the home groups that contain them, and the admin commands that create them.

- **Tables** `homes (id, group_id, created_at)` and `home_groups (id, parent_id, created_at)`. Ids are UUIDv7 from Postgres `uuidv7()`. No name or address columns (checklist P1).
- **Rules** (`domain.ValidateParent`, called by `app`): a home has zero or one home group; a home group has zero or one parent. The app layer refuses a parent link that makes a cycle and nesting deeper than 4 levels (a root group is level 1). A group change runs in one transaction with `home_groups` locked against other writers, so two changes cannot make a cycle together. `app.Service.SetGroupParent` moves a group; it has no command yet.
- **`home_id`**: `hubs`, `nodes`, every telemetry table and `alerts` have `home_id uuid NOT NULL` with a foreign key to `homes`. Migration `00006_homes.sql` creates one default home and gives it to every existing row. Row-level security (row D) comes next.

### dolenctl

`dolenctl` runs one admin command and exits. It uses the same fx modules as the server (`platform.CLIModule`, `homes.Module`). It reads `DATABASE_URL` and does not run migrations: start the server first. Results go to stdout, ids only; errors go to stderr. Exit codes: 0 ok, 1 failed, 2 usage error.

```sh
docker compose -f deploy/compose/compose.yaml --env-file .env exec backend dolenctl create-home
docker compose -f deploy/compose/compose.yaml --env-file .env exec backend dolenctl create-group [--parent <group_id>]
docker compose -f deploy/compose/compose.yaml --env-file .env exec backend dolenctl create-home --group <group_id>
docker compose -f deploy/compose/compose.yaml --env-file .env exec backend dolenctl list-homes   # <home_id>\t<group_id or ->
docker compose -f deploy/compose/compose.yaml --env-file .env exec backend dolenctl add-hub --home <home_id> <hub_id>
```

Run these from the repo root (shown as `docker compose exec backend dolenctl ...` in short). A context adds a command by providing a `platform.Command` into the fx group `platform.AdminCommandsGroup` (`admin_commands`).

## devices

`internal/devices` is the hub and node registry: which hubs and power nodes exist and when each was last heard from. Ids are the contract's opaque generated ids (`api/v0`, `^[a-z0-9][a-z0-9-]{0,62}$`); no personal data.

- **Commands** on `*app.Service`: `RecordHeartbeat(ctx, hubID, at)` and `RecordNodeSeen(ctx, hubID, nodeID, at)`. The telemetry ingest (#13) calls them through an interface in its own app layer. `at` is the time the backend received the message, not the agent's `ts`. Last-seen only moves forward, so replayed buffered messages never make a device look older.
- **No auto-register** (since #51, ADR 0007): a hub never registers itself. `RecordHeartbeat` and `RecordNodeSeen` return `domain.ErrHubNotFound` for an unknown hub. Pairing (M2 row F, `dolenctl claim`) will create hubs. A database that already had hubs keeps them in the default home. A new node joins on its first message, in its hub's home.
- **`dolenctl add-hub --home <home_id> <hub_id>`** (#53): adds a hub to a home without pairing, for the dev stack and tests. `make up` runs it for the simulator's dev hub. The hub id must be a lowercase UUIDv7 (ADR 0007), so it can never equal a service name such as `svc-backend`. A second run for the same home changes nothing and exits 0; a hub in another home or an unknown home is an error (exit 1). It prints the hub id. `devices.CoreModule` provides it; `devices.Module` adds `GET /hubs` for the server. Row F's `claim` replaces it.
- **Query** `HomeOf(ctx, hubID) (string, error)`: the hub's `home_id`, or `domain.ErrHubNotFound`. Telemetry calls it before it stores a message.
- **Query** `LastSeen(ctx, hubID) (time.Time, error)`, returning `domain.ErrHubNotFound` for an unknown hub. Alerting (#14) declares a one-method interface for it in `alerting/app` and binds `*app.Service` to it with `fx.As`.
- **HTTP** `GET /hubs`:

```json
{"hubs":[{"id":"hub-7f3a9c","first_seen":"2026-12-16T10:00:00Z","last_seen":"2026-12-16T10:05:00Z",
  "nodes":[{"id":"node-1","first_seen":"2026-12-16T10:01:00Z","last_seen":"2026-12-16T10:05:00Z"}]}]}
```

## telemetry

`internal/telemetry` ingests the v0 contract ([api/README.md](../api/README.md)) from MQTT and stores it in Postgres.

- **Subscriber** (`ports/mqtt.go`, `eclipse/paho.golang` autopaho, MQTT 5): subscribes `dolen/v0/+/#` at QoS 1 with a fixed client id and a 1 h broker session, so Mosquitto queues messages while the backend restarts. Messages are handled one at a time; paho acknowledges each after the handler returns.
- **Untrusted input**: `domain.Parse` checks the topic shape, a 4 KiB payload cap, UTF-8, then every schema rule by hand (no JSON Schema library); `msg_id` must be a lowercase UUIDv7. Ids in the topic must equal the payload's. A rejected message gets one `warn` log line with a truncated topic, its size and the rule that failed; the payload is never logged. The handler also recovers from panics. `domain` tests run every `api/v0/examples` file, so Go drift from the contract fails CI.
- **Storage**: one table per kind (`heartbeats`, `network_checks`, `power_readings`, `power_outages`), primary key `(msg_id, ts)` (ADR 0005, ready for time partitioning), `INSERT ... ON CONFLICT (msg_id, ts) DO NOTHING`. Only validated fields are stored; unknown fields are dropped. `ts` is the producer's clock, `received_at` the backend's.
- **Home**: before it stores a message, ingest finds the home of its hub (`HomeOf`) and stores the message with that `home_id`. A message from a hub with no home (an unknown hub) is dropped: one `warn` line "telemetry message dropped" with `reason=unknown hub`, the truncated topic and the size, never the payload. It is not retried.
- **Devices**: every valid message, duplicates included, moves last-seen via `RecordHeartbeat` (hub topics) or `RecordNodeSeen` (power topics), with `received_at`.
- **Events**: a newly stored message raises `domain.HeartbeatRecorded`, `NetworkCheckRecorded`, `PowerReadingRecorded` or `PowerOutageRecorded`; duplicates raise nothing. Handlers implement `app.EventHandler` and join the fx group `telemetry_event_handlers` (`telemetry.EventHandlersGroup`); alerting (#14) is the first. Handler errors are logged and do not undo the store.
- **Storage failure** (M1 limit): three retries (0.2 s, 1 s, 3 s), then an `error` log "telemetry message lost" and the message is acknowledged. Retention is not implemented yet.

| Env var | Default | Meaning |
| --- | --- | --- |
| `MQTT_URL` | `mqtt://127.0.0.1:1883` | Broker, `mqtt://` or `tls://`; no credentials in the URL. The compose stack uses `tls://mosquitto:8883` |
| `MQTT_CA_FILE` | empty | PEM root CA that the broker certificate must chain to; the only trusted root (no system roots). Required with `tls://` |
| `MQTT_CERT_FILE` | empty | PEM client certificate (common name `svc-backend`, ADR 0007). Set with `MQTT_KEY_FILE` |
| `MQTT_KEY_FILE` | empty | PEM private key of the client certificate; never logged |
| `MQTT_USER` | empty | Broker user; the mTLS broker does not use it |
| `MQTT_PASSWORD` | empty | Broker password; never logged; the mTLS broker does not use it |
| `MQTT_CLIENT_ID` | `dolen-backend` | Fixed id that keeps the broker session; letters, digits, dashes |

The backend refuses to start when the TLS files are inconsistent: a `tls://` URL without `MQTT_CA_FILE`, a certificate without its key, TLS files with an `mqtt://` URL, or files that do not load. TLS 1.2 is the minimum.

Integration tests: `make e2e` (from the repo root) or `go test ./test/` start Postgres and Mosquitto (with `deploy/compose/mosquitto`'s config, ACL and entrypoint) and publish real messages over mTLS. `test/pki_test.go` makes a throwaway root CA, intermediate CA, CRLs and certificates in Go, so CI needs no `step-ca`. The backend connects as `svc-backend`; the test hub publishes with a certificate whose common name is its hub id. The helper adds the test hub to a new home with SQL, as pairing will. `broker_mtls_test.go` proves the broker side of ADR 0007: no certificate and a certificate from another CA are refused; hub A cannot publish below hub B's id (PUBACK "not authorized", nothing stored); a hub receives nothing; a revoked certificate is refused after a reload (SIGHUP), and its open session stays until a restart. `TestTelemetryIngest` covers storage and bad input; `TestUnknownHubDropped` proves that a message from a hub with no home is not stored; `TestHomesMigrationOnM1Data` runs the homes migration over M1 rows; `TestDolenctl` runs the admin commands; `TestAlertingEndToEnd` runs the full app and reads `GET /alerts` for the internet-down threshold and recovery and a power outage opened and resolved. `make e2e` fails without Docker; plain `go test` skips.

## alerting

`internal/alerting` opens an alert when a hub's internet is down or a power node loses mains, resolves it on recovery, and logs each change. Notifications come in M2.

- **internet_down** (one per hub) opens when either holds for longer than `ALERT_INTERNET_DOWN_AFTER`:
  - `cause: checks_failing`: the latest result of every live check target (`check` + `target`) failed. One live target still ok keeps it closed, so a single dead resolver does not page. Flapping inside the threshold opens nothing.
  - `cause: hub_silent`: nothing heard from the hub (devices last-seen).

  It resolves as soon as the hub is heard and at least one live target's latest result is ok (a hub that never sent a check resolves on being heard); no threshold on the way back. `opened_at` is when the condition began: for `checks_failing`, when the last live target started failing.

  **Expiry**: a target is live while its latest result was received no more than `ALERT_INTERNET_DOWN_AFTER` before the hub was last heard (backend clock). A target the agent stops reporting (removed from its config, dropped by a buffer or a new agent version) expires, so an old "ok" cannot block the alert or resolve it. Expiry counts from last-seen, not now: while the hub is silent nothing expires, and silence stays `hub_silent`. With no live target, `checks_failing` does not open: a hub heard but sending no checks is not evidence of an outage.
- **power_outage** (one per node) opens on `power_outage` `state=started` (`opened_at` = `started_at`) and resolves on `ended` (`resolved_at` = `ended_at`). No threshold: the node debounces.
- **Inputs**: telemetry events (fx group `telemetry_event_handlers`) plus a tick every `ALERT_EVAL_INTERVAL` that reads every hub's last-seen from devices and evaluates all hubs. Durations use the backend clock (`received_at`, last-seen); the agent's `ts` only orders results, so a replayed older result never overrides a newer one. At most 16 check targets are kept per hub.
- **Storage**: table `alerts`, each with the `home_id` of its hub (from the message, or from devices for `hub_silent`); a partial unique index keeps one open alert per `(kind, hub_id, node_id)`, so opening is idempotent. A failed write is retried on the next event or tick.
- **Log**: `info` lines `alert opened` / `alert resolved` with `kind`, `hub_id`, `node_id` (power), `cause`, `opened_at` or `resolved_at`.
- **M1 limit**: rule state is in memory. At start, open internet_down alerts are reloaded and resolve after the hub's next ok check; a failure streak that had not reached the threshold before a restart starts counting again.
- **HTTP** `GET /alerts?state=open` (default; oldest first, at most 1000) or `?state=resolved` (most recent first, at most 100); any other `state` is a 400. `id` is a UUIDv7 string from Postgres `uuidv7()` (ADR 0005):

```json
{"alerts":[{"id":"019b2a40-1c2d-7e3f-8a4b-5c6d7e8f9a0b","kind":"internet_down","state":"open","hub_id":"hub-7f3a9c","cause":"checks_failing",
  "opened_at":"2026-12-16T10:00:00Z","resolved_at":null}]}
```

| Env var | Default | Meaning |
| --- | --- | --- |
| `ALERT_INTERNET_DOWN_AFTER` | `2m` | Internet-down threshold (M1 decision: 2 minutes, configurable); also the check-target expiry |
| `ALERT_EVAL_INTERVAL` | `15s` | How often all hubs are evaluated |

## Queries (sqlc)

SQL lives in `internal/<context>/adapters/queries.sql`; `sqlc.yaml` reads the schema from `migrations/`. Regenerate after changing either, and commit the output:

```sh
go generate ./...    # runs a pinned sqlc via go run; no install needed
```

## Migrations

`migrations/` holds one global [goose](https://github.com/pressly/goose) sequence for every context, embedded in the binary and applied at startup. Add the next numbered file, e.g. `00007_<context>.sql`, with `-- +goose Up` and `-- +goose Down` sections. Never edit a migration that is merged.

## Run

```sh
make up                                  # whole stack in Docker, from the repo root
go test -race ./...                      # all tests; Postgres adapter tests start a container via
                                         # testcontainers-go and skip when Docker is unavailable
DATABASE_URL=postgres://dolen:dolen-dev-only@127.0.0.1:5432/dolen?sslmode=disable \
  LOG_FORMAT=text HTTP_ADDR=127.0.0.1:8081 go run ./cmd/server   # against the compose Postgres
```

Go version: the `go` directive in `go.mod` and the `golang` image in `Dockerfile` move together.
