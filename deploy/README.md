# deploy

Infrastructure as code and the local Docker Compose stack. Anything that touches real infrastructure is run by a human only. Secrets: SOPS + age, `deploy/secrets/*.enc.yaml`; the age key never enters the repo or agent sessions.

## Local stack

`deploy/compose/compose.yaml` runs Postgres ([ADR 0001](../docs/adr/0001-storage-postgres.md)), Mosquitto ([ADR 0002](../docs/adr/0002-mqtt-broker-mosquitto.md)) and the Go backend for development. The agent joins it in #15.

Needs Docker with Compose v2 and `make`. From the repo root:

```sh
make up      # first run copies .env.example to .env; builds the backend, waits until all services are healthy
make logs    # follow logs
make down    # stop, keep data
make down V=1  # stop and delete the data volumes
make test    # compose config, api contract examples, Go and Rust tests when present
```

| Service | Host address | Credentials |
| --- | --- | --- |
| Postgres 19 | `127.0.0.1:${POSTGRES_PORT:-5432}`, database `dolen` | `POSTGRES_USER` / `POSTGRES_PASSWORD` in `.env` |
| Backend | `http://127.0.0.1:${BACKEND_PORT:-8080}`, `GET /healthz` (200 ok, 503 if Postgres is down) | none in M1 |
| Mosquitto 2.1 | `127.0.0.1:${MQTT_PORT:-1883}`, plain MQTT | `MQTT_USER` / `MQTT_PASSWORD` in `.env`; anonymous clients are refused |

Ports bind to localhost only. If 5432, 1883 or 8080 is taken, change `POSTGRES_PORT`, `MQTT_PORT` or `BACKEND_PORT` in `.env`.

The values in `.env.example` are dev-only and public. Never reuse them anywhere real. The broker's password file is built inside the container at start from `.env` and never written to the repo.
