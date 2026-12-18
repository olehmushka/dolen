# Bootstrap: fresh dev machine to running stack

Takes a new Linux or macOS machine to the full local stack (Postgres, Mosquitto, backend, agent) with a power alert you can see. M1 exit criterion: fresh clone plus one documented command, under 5 minutes. Dev only: nothing here touches real infrastructure, and every credential is a public dev value.

## 1. Prerequisites

Needed for the stack:

| Tool | Version | Check |
| --- | --- | --- |
| git | any recent | `git --version` |
| Docker Engine with Compose v2 | Compose 2.20+ (needs `up --wait`) | `docker compose version`, and `docker info` works without sudo |
| make | GNU make | `make --version` |
| curl | any | `curl --version` |

Needed only for tests and the power simulator:

| Tool | Version | Used by |
| --- | --- | --- |
| Go | the `go` line in `backend/go.mod` | `make test`, `make e2e` |
| Rust | installed by `rustup` from `agent/rust-toolchain.toml` | `make test` |
| uv | any recent | `make sim-outage`, `make sim-power`, `make test` |
| python3 | 3.11+ | `make test` without uv |

The stack itself builds the backend and agent inside Docker, so Go and Rust are not needed to run it.

## 2. Clone and start (the one command)

```sh
git clone <repo-url> dolen
cd dolen
make up
```

On the first run `make up` copies `.env.example` to `.env` (dev-only credentials, gitignored), creates the throwaway dev CA in `deploy/dev-ca/` (gitignored), builds the backend image, waits until every service is healthy, and adds the simulator's dev hub to a home. A cold first run, with images to pull, is the slow part; later runs take seconds. The agent service is off until it supports mTLS (M2 row G).

If a port is taken, `make up` fails to bind. Change `POSTGRES_PORT`, `MQTT_TLS_PORT`, `STEP_CA_PORT` or `BACKEND_PORT` in `.env` and run it again. The commands below assume the defaults; use your port instead of `8080` if you changed it.

## 3. Check it works

```sh
curl -s 127.0.0.1:8080/healthz    # {"status":"ok"}
curl -s 127.0.0.1:8080/hubs       # the dev hub 019b3000-...-00000000d001 listed
curl -s 127.0.0.1:8080/alerts     # {"alerts":[]}
```

The broker accepts only mTLS clients. To watch the raw MQTT messages, see [deploy/README.md](../../deploy/README.md), dev CA and mTLS.

## 4. See a power alert (needs uv)

The simulated power node stands in for the ESP32 ([scripts/sim-power-node](../../scripts/sim-power-node/README.md)).

```sh
make sim-outage ARGS="-d 30" &
sleep 5; curl -s '127.0.0.1:8080/alerts?state=open'       # power_outage for node-sim-01
wait;    curl -s '127.0.0.1:8080/alerts?state=resolved'   # the same alert with resolved_at
```

`make logs` shows the backend's `alert opened` and `alert resolved` lines.

## 5. See an internet-down alert (optional, about 3 minutes)

This step needs the agent, which is off until M2 row G gives it a certificate. The agent pings public hosts. To fake an outage without cutting your own internet, point its checks at a documentation address that never answers.

1. In `deploy/compose/agent/agent.toml`, set `ping = ["192.0.2.1"]` and the DNS `server = "192.0.2.1"`.
2. Recreate the agent only:
   ```sh
   docker compose -f deploy/compose/compose.yaml --env-file .env up -d --wait --force-recreate agent
   ```
3. Wait a little over 2 minutes (`ALERT_INTERNET_DOWN_AFTER`, default `2m`), then `curl -s 127.0.0.1:8080/alerts`: one `internet_down` alert with `cause: checks_failing`. The old targets' "ok" results expire after the same 2 minutes, because the agent no longer reports them.
4. Undo the change (`git checkout deploy/compose/agent/agent.toml`) and recreate the agent only (`... up -d --force-recreate agent`). The alert resolves after the first successful check, within about 10 seconds.

## 6. Run the tests

```sh
make test    # compose config, API contract examples, simulator, Go and Rust unit tests
make e2e     # integration tests on throwaway Postgres and Mosquitto (mTLS): MQTT -> Postgres -> alert, ACLs, CRL
```

`make e2e` needs Docker and Go, and does not need the stack: it starts its own containers and fails, rather than skips, if Docker is unavailable. CI runs the same tests in the `go` job.

## 7. Stop

```sh
make down        # stop, keep data
make down V=1    # stop and delete the Postgres, Mosquitto and agent buffer volumes; the dev CA stays
```

## Troubleshooting

| Symptom | Fix |
| --- | --- |
| `permission denied ... docker.sock` | Add your user to the `docker` group, or use Docker Desktop; then log in again |
| `address already in use` | Change the port in `.env` (step 2) |
| `unknown flag: --wait` | Compose is older than v2.20; update Docker |
| `/healthz` returns 503 | Postgres is not ready or crashed: `make logs`, then `make down` and `make up` |
| `make sim-outage`: "TLS handshake failed" or "no CONNACK" | The dev CA changed or the certificate was revoked: stop the stack, delete `deploy/dev-ca/`, run `make up` |
| `init.sh: ... holds no complete dev CA` | An earlier `make up` stopped during CA creation: delete `deploy/dev-ca/` and run `make up` |
| Strange state after editing migrations or `.env` credentials | `make down V=1`, then `make up` (deletes local data) |
| `make sim-outage`: `uv: not found` | Install uv, or run `scripts/sim-power-node/sim.py` with a Python that has `paho-mqtt` |
