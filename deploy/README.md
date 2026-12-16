# deploy

Infrastructure as code and the local Docker Compose stack. Anything that touches real infrastructure is run by a human only. Secrets: SOPS + age, `deploy/secrets/*.enc.yaml`; the age key never enters the repo or agent sessions.

## Local stack

`deploy/compose/compose.yaml` runs Postgres ([ADR 0001](../docs/adr/0001-storage-postgres.md)) and Mosquitto ([ADR 0002](../docs/adr/0002-mqtt-broker-mosquitto.md)) for development. Backend and agent services join it in later tasks.

Needs Docker with Compose v2 and `make`. From the repo root:

```sh
make up      # first run copies .env.example to .env, then waits until both services are healthy
make logs    # follow logs
make down    # stop, keep data
make down V=1  # stop and delete the data volumes
make test    # compose config, api contract examples, Go and Rust tests when present
```

| Service | Host address | Credentials |
| --- | --- | --- |
| Postgres 19 | `127.0.0.1:${POSTGRES_PORT:-5432}`, database `dolen` | `POSTGRES_USER` / `POSTGRES_PASSWORD` in `.env` |
| Mosquitto 2.1 | `127.0.0.1:${MQTT_PORT:-1883}`, plain MQTT | `MQTT_USER` / `MQTT_PASSWORD` in `.env`; anonymous clients are refused |

Ports bind to localhost only. If 5432 or 1883 is taken, change `POSTGRES_PORT` or `MQTT_PORT` in `.env`.

The values in `.env.example` are dev-only and public. Never reuse them anywhere real. The broker's password file is built inside the container at start from `.env` and never written to the repo.
