# sim-power-node

Dev tool only. A simulated power node that stands in for the ESP32 (M1, #17): it publishes v0 `power_reading` messages every few seconds and `power_outage` events on command, so power data and outage alerts flow through the stack before the hardware exists. It never touches real infrastructure.

Contract: [`api/README.md`](../../api/README.md), schemas in [`api/v0/schemas/`](../../api/v0/schemas/).

## Prerequisites

- [`uv`](https://docs.astral.sh/uv/) (fetches `paho-mqtt` on first run).
- The local stack running: `make up` (Mosquitto on `127.0.0.1:1883`).

## Commands

From the repo root:

```sh
make sim-outage                  # one outage and restore (20 s), then exit
make sim-outage ARGS="-d 150"    # longer outage
make sim-power                   # readings every 5 s; type o + Enter (outage), r + Enter (restore), q (quit)
```

The Make targets load `MQTT_USER` / `MQTT_PASSWORD` from `.env`. Without Make:

```sh
set -a; . ./.env; set +a
uv run scripts/sim-power-node/sim.py outage --duration 20
uv run scripts/sim-power-node/sim.py run --interval 5
uv run scripts/sim-power-node/sim.py outage --print -d 0   # JSON lines to stdout, no broker
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `--host` | `127.0.0.1` | broker host |
| `--port` | `$MQTT_PORT` or `1883` | broker port |
| `--hub` | `hub-dev` | hub id, same as the compose agent |
| `--node` | `node-sim-01` | node id |
| `--interval`, `-i` | `5` | seconds between readings |
| `--duration`, `-d` | `20` | `outage` only: seconds the outage lasts |
| `--print` | off | write `{topic, payload}` JSON lines instead of publishing |

Credentials are read only from the environment, never from flags, so they stay out of the process list.

## What it sends

MQTT 5, QoS 1, retain off; each publish waits for the broker's acknowledgement.

| Topic | When |
| --- | --- |
| `dolen/v0/<hub>/power/<node>/reading` | every interval: about 400 W at about 230 V with mains on; `mains_present: false`, `power_w: 0` during an outage |
| `dolen/v0/<hub>/power/<node>/outage` | `started` when the outage begins, `ended` (same `started_at`, plus `ended_at`) when it is restored |

`outage` sends: `started`, mains-off readings for the duration, `ended`, one mains-on reading. On Ctrl-C (either command) an open outage is closed with `ended` before exit, so the backend is not left with a stale alert. Every message gets a fresh lowercase UUIDv7 `msg_id` and a UTC `ts` with millisecond precision.

## Seeing the alert

```sh
make sim-outage ARGS="-d 30" &
curl -s 127.0.0.1:8080/alerts     # power alert open during the outage, resolved after
make logs                         # backend logs the stored messages and alert transitions
```

## Tests

```sh
uv run scripts/sim-power-node/test_sim.py    # also run by `make test`
```

They validate every message the simulator builds against the v0 schemas, and check the outage/restore sequence, UUIDv7 ids and topics. No broker needed.
