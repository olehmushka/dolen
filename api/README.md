# api

Contracts shared by the Go backend and the Rust agent: MQTT topics and JSON Schemas. Format per [ADR 0003](../docs/adr/0003-wire-format-json.md), broker per [ADR 0002](../docs/adr/0002-mqtt-broker-mosquitto.md).

## Telemetry contract v0

Schemas: [`v0/schemas/`](v0/schemas/) (JSON Schema draft 2020-12). Examples: [`v0/examples/`](v0/examples/), one folder per message.

### Topics

All topics start with `dolen/v0/<hub_id>/`. Publish with QoS 1, retain off.

| Topic | Message (`kind`) | Producer | Schema |
| --- | --- | --- | --- |
| `dolen/v0/<hub_id>/heartbeat` | `heartbeat` | hub agent | [heartbeat](v0/schemas/heartbeat.schema.json) |
| `dolen/v0/<hub_id>/network/check` | `network_check` | hub agent | [network-check](v0/schemas/network-check.schema.json) |
| `dolen/v0/<hub_id>/power/<node_id>/reading` | `power_reading` | power node (simulated in M1) | [power-reading](v0/schemas/power-reading.schema.json) |
| `dolen/v0/<hub_id>/power/<node_id>/outage` | `power_outage` | power node (simulated in M1) | [power-outage](v0/schemas/power-outage.schema.json) |

The backend subscribes to `dolen/v0/+/#`. The `hub_id` and `node_id` in the topic must equal the ones in the payload; consumers drop a message where they differ.

### Envelope

Every message carries these fields ([envelope](v0/schemas/envelope.schema.json)):

| Field | Type | Rule |
| --- | --- | --- |
| `schema_version` | string | always `"v0"` |
| `kind` | string | message type, matches the topic |
| `hub_id` | string | opaque generated id, `^[a-z0-9][a-z0-9-]{0,62}$` |
| `ts` | string | RFC 3339 in UTC, must end in `Z`; when the producer created the message |
| `msg_id` | string | lowercase UUIDv7, required (time-ordered, [ADR 0005](../docs/adr/0005-ids-and-offline-resilience.md)); unique per message |

### Messages

- **heartbeat**: `agent_version`, `uptime_s` (integer seconds), optional `buffered` (messages waiting in the local buffer).
- **network_check**: `check` (`ping` or `dns`), `target` (configured public host or resolver), `ok`, `latency_ms` (null when the check failed), optional `error`.
- **power_reading**: `node_id`, `mains_present`, `power_w`, optional `current_a` and `voltage_v`.
- **power_outage**: `node_id`, `state` (`started` or `ended`), `started_at`, and `ended_at` when `state` is `ended`. Timestamps in UTC like `ts`.

### Delivery and dedup

QoS 1 delivers at least once, and the agent replays its buffer after a broker outage. A message keeps its `msg_id` and `ts` across every redelivery (the producer fixes both when it creates the message), so consumers store each `(msg_id, ts)` once and ignore repeats.

### Compatibility

- Consumers ignore unknown fields; no schema sets `additionalProperties: false`. Producers may add optional fields within `v0`.
- A field never changes meaning or type within `v0`. A breaking change gets new `v1` topics and schemas next to `v0`.
- Go and Rust each own their structs; their tests validate the examples here so drift fails CI.

### No personal data

Messages carry only generated device ids, measurements and check results. No names, addresses, MAC addresses, Wi-Fi names, locations or user ids. `target` is a public host from config, never a LAN address.

## Validate

```sh
python3 api/validate.py    # needs jsonschema 4.23 installed
uv run api/validate.py     # or let uv fetch it
```

The script checks that every schema is valid, every `valid-*.json` example passes and every `invalid-*.json` example fails. It runs offline and exits non-zero on any mismatch. It is not in CI yet. The Go tests (`backend/internal/telemetry/domain`) run every example through the backend's parser; the Rust tests (`agent/crates/dolen-agent/tests/contract.rs`) do the same for `heartbeat` and `network_check`, the two messages the agent produces. The simulated power node's tests (`scripts/sim-power-node/test_sim.py`) validate the `power_reading` and `power_outage` messages it builds against these schemas.
