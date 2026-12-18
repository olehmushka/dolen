# sim-power-node

Dev tool only. A simulated power node that stands in for the ESP32 (M1, #17): it publishes v0 `power_reading` messages every few seconds and `power_outage` events on command, so power data and outage alerts flow through the stack before the hardware exists. It never touches real infrastructure.

Contract: [`api/README.md`](../../api/README.md), schemas in [`api/v0/schemas/`](../../api/v0/schemas/).

## Prerequisites

- [`uv`](https://docs.astral.sh/uv/) (fetches `paho-mqtt` on first run).
- The local stack running: `make up` (Mosquitto on `127.0.0.1:8883`, mTLS only). `make up` also creates the simulator's certificate in `deploy/dev-ca/sim/` and adds its hub to a home.

## Commands

From the repo root:

```sh
make sim-outage                  # one outage and restore (20 s), then exit
make sim-outage ARGS="-d 150"    # longer outage
make sim-power                   # readings every 5 s; type o + Enter (outage), r + Enter (restore), q (quit)
```

The Make targets pass the dev CA files in `MQTT_CA_FILE`, `MQTT_CERT_FILE` and `MQTT_KEY_FILE`. Without Make:

```sh
export MQTT_CA_FILE=deploy/dev-ca/sim/root_ca.crt MQTT_CERT_FILE=deploy/dev-ca/sim/sim.crt MQTT_KEY_FILE=deploy/dev-ca/sim/sim.key
uv run scripts/sim-power-node/sim.py outage --duration 20
uv run scripts/sim-power-node/sim.py run --interval 5
uv run scripts/sim-power-node/sim.py outage --print -d 0   # JSON lines to stdout, no broker
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `--host` | `127.0.0.1` | broker host |
| `--port` | `$MQTT_TLS_PORT` or `8883` | broker port |
| `--cafile` | `$MQTT_CA_FILE` | root CA that the broker certificate must chain to |
| `--cert` | `$MQTT_CERT_FILE` | client certificate; its common name must equal `--hub` |
| `--key` | `$MQTT_KEY_FILE` | client private key |
| `--hub` | `019b3000-0000-7000-8000-00000000d001` | hub id: the dev hub id of the simulator certificate |
| `--node` | `node-sim-01` | node id |
| `--interval`, `-i` | `5` | seconds between readings |
| `--duration`, `-d` | `20` | `outage` only: seconds the outage lasts |
| `--print` | off | write `{topic, payload}` JSON lines instead of publishing |

The broker accepts only mTLS (ADR 0007). The certificate's common name is the MQTT username, and the broker ACL lets it publish only below `dolen/v0/<common name>/`. With another `--hub`, the broker refuses every publish ("not authorized"). The flags take file paths, never key material. `--print` needs no TLS files.

## What it sends

MQTT 5 over mTLS (TLS 1.2 or newer), QoS 1, retain off; each publish waits for the broker's acknowledgement.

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
