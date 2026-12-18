# deploy

Infrastructure as code and the local Docker Compose stack. Anything that touches real infrastructure is run by a human only. Secrets: SOPS + age, `deploy/secrets/*.enc.yaml`; the age key never enters the repo or agent sessions.

## Local stack

`deploy/compose/compose.yaml` runs Postgres ([ADR 0001](../docs/adr/0001-storage-postgres.md)), Mosquitto ([ADR 0002](../docs/adr/0002-mqtt-broker-mosquitto.md)), the Go backend and the Rust agent for development.

Needs Docker with Compose v2 and `make`. New machine: follow [docs/playbooks/bootstrap.md](../docs/playbooks/bootstrap.md). From the repo root:

```sh
make up      # first run copies .env.example to .env; builds the backend and agent, waits until all services are up
make logs    # follow logs
make down    # stop, keep data
make down V=1  # stop and delete the data volumes
make test    # compose config, api contract examples, Go and Rust tests when present
make e2e     # integration tests MQTT -> Postgres -> alert on throwaway containers
```

| Service | Host address | Credentials |
| --- | --- | --- |
| Postgres 19 | `127.0.0.1:${POSTGRES_PORT:-5432}`, database `dolen` | `POSTGRES_USER` / `POSTGRES_PASSWORD` in `.env` |
| Backend | `http://127.0.0.1:${BACKEND_PORT:-8080}`, `GET /healthz` (200 ok, 503 if Postgres is down) | none in M1 |
| Agent | no ports; config `compose/agent/agent.toml` (`hub_id = "hub-dev"`, heartbeat every 10 s) | `MQTT_USER` / `MQTT_PASSWORD` from `.env` |
| Mosquitto 2.1 | `127.0.0.1:${MQTT_PORT:-1883}`, plain MQTT | `MQTT_USER` / `MQTT_PASSWORD` in `.env`; anonymous clients are refused |

Watch the heartbeats: `docker compose -f deploy/compose/compose.yaml --env-file .env exec mosquitto sh -c 'mosquitto_sub -u "$MQTT_USER" -P "$MQTT_PASSWORD" -t "dolen/v0/+/heartbeat" -v'`. The backend stores the hub's messages, and lists it at `GET /hubs`, only when the hub exists in the database with a home. Since #51 a hub does not register itself, so a fresh database (`make down V=1`) stores nothing until pairing (M2 row F) lands. See `backend/README.md`, devices.

Ports bind to localhost only. If 5432, 1883 or 8080 is taken, change `POSTGRES_PORT`, `MQTT_PORT` or `BACKEND_PORT` in `.env`.

The values in `.env.example` are dev-only and public. Never reuse them anywhere real. The broker's password file is built inside the container at start from `.env` and never written to the repo.
