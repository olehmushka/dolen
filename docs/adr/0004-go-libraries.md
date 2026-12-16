# ADR 0004: Go backend libraries

- Status: accepted (all bold options, by Oleh on 2026-12-16)
- Date: 2026-12-16
- Deciders: Oleh

## Context
The backend (#11 to #14) needs a fixed set of libraries before code starts, so every agent thread makes the same choices. Fixed already: uber.fx for DI, hexagonal layout (`CLAUDE.md`), Postgres (ADR 0001), Mosquitto (ADR 0002), JSON (ADR 0003). Constraints: 0 USD, permissive licences, few dependencies, and code that is easy to unit-test in `domain` and `app`. CI runs `govulncheck` and `gosec`.

## Options
One row per slot; **bold** is the recommendation.

| Slot | Options | Notes |
| --- | --- | --- |
| DI | **`go.uber.org/fx`** | Required by `CLAUDE.md`; recorded here for completeness. |
| Postgres driver | **`jackc/pgx/v5` + `pgxpool`**; `database/sql` + `lib/pq` | pgx is the maintained standard; `lib/pq` is in maintenance mode. |
| Queries | **`sqlc`** (generated, type-safe from SQL); hand-written pgx | sqlc keeps SQL as SQL and catches schema drift at generate time. It is a dev-time tool, with no runtime dependency. Hand-written pgx is fine but repetitive. |
| Migrations | **`pressly/goose/v3`**; `golang-migrate/migrate` | goose embeds SQL files with `embed.FS` and runs from the server at startup or a CLI. migrate is equivalent but heavier on drivers. |
| MQTT client | **`eclipse/paho.golang`** (MQTT 5, `autopaho` reconnect); `eclipse/paho.mqtt.golang` (3.1.1) | paho.golang is the actively developed Eclipse client. The Rust agent (`rumqttc`, which supports v5) must use the same protocol version. |
| HTTP | **stdlib `net/http` ServeMux** (method and path patterns, Go 1.22+); `go-chi/chi` | M1 has one or two endpoints; stdlib means zero deps. Move to chi only if middleware grows. |
| Logging | **stdlib `log/slog`** (JSON handler) | No dependency. The alert log line uses it too. |
| Config | **`caarlos0/env/v11`** (env vars into a struct); `knadh/koanf` | Env vars match Compose and 12-factor. koanf only if file-based config is needed. |
| Tests | **stdlib `testing`** + **`testcontainers-go`** for integration; `stretchr/testify` optional | testcontainers starts Postgres and Mosquitto for the MQTT to Postgres to alert test (m01 exit criterion). Needs Docker in CI, which ubuntu runners have. |
| Lint and security | `golangci-lint`, `govulncheck`, `gosec` | Already in CI (#8). |

All recommended libraries are MIT, Apache-2.0 or EPL-2.0 licensed, and free.

## Decision
Accepted: the bold option in each row. Main reason: stdlib where it is enough, and the maintained standard library where it is not, so there are as few dependencies as possible.

## Consequences
- Easier: agents on #11 to #14 follow one stack. Postgres and MQTT live only in `adapters`/`ports`, behind interfaces declared in `app`, so `domain` and `app` tests need no containers.
- Harder: sqlc adds a generate step (`sqlc generate`, generated code committed); integration tests need Docker.
- MQTT 5 binds the agent (#15) to v5 too. If `rumqttc` v5 support turns out to be immature, fall back to 3.1.1 on both sides with `paho.mqtt.golang`.
- Revisit any row when it causes a `govulncheck` finding with no fix, or a limit hit in practice. Adding a library outside this list needs a note in the PR. Replacing one needs an ADR.
