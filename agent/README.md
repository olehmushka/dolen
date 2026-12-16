# agent

Rust home agent (Cargo workspace under `crates/`). Runs on the hub (Raspberry Pi with UPS HAT), publishes v0 messages ([`api/`](../api/README.md)) to Mosquitto over MQTT 5. M1 so far: config, MQTT client, heartbeat (#15). Network checks and the local buffer land in #16.

## Layout

| Path | What |
| --- | --- |
| `rust-toolchain.toml` | Pinned Rust 1.100.1, with clippy, rustfmt and the `aarch64-unknown-linux-gnu` target |
| `crates/dolen-agent/src/config.rs` | TOML config, env overrides, validation |
| `crates/dolen-agent/src/message.rs` | v0 `heartbeat` message and topic |
| `crates/dolen-agent/src/mqtt.rs` | `Publisher` trait, `rumqttc` MQTT 5 client, reconnect with backoff |
| `crates/dolen-agent/src/heartbeat.rs` | Heartbeat loop |
| `crates/dolen-agent/tests/contract.rs` | Runs `api/v0/examples/heartbeat/*` through the parser |

Unsafe code is forbidden workspace-wide (`unsafe_code = "forbid"`).

## Run

```sh
cd agent
cargo test --locked
cargo clippy --locked --all-targets -- -D warnings
MQTT_USER=dolen MQTT_PASSWORD=dolen-dev-only cargo run -- --config ../deploy/compose/agent/agent.toml
```

The last line needs a broker on the configured host; the dev config points at `mosquitto`, the Compose service name. To run outside Compose, copy the file and set `host = "127.0.0.1"`. In the stack, `make up` starts the agent as the `agent` service.

Config path: `--config <path>`, else `$DOLEN_AGENT_CONFIG`, else `/etc/dolen/agent.toml`. Log level: `DOLEN_LOG` (`info` by default, a `tracing` filter such as `debug` or `dolen_agent=debug`). Logs are JSON on stdout.

## Config

```toml
hub_id = "hub-7f3a9c"           # required; ^[a-z0-9][a-z0-9-]{0,62}$, opaque, never a name or MAC
heartbeat_interval_s = 30       # default 30, at least 1

[mqtt]
host = "mosquitto"              # required
port = 1883                     # default 1883
# username = "dolen"            # optional; prefer the MQTT_USER env var
# password = "..."              # optional; prefer MQTT_PASSWORD, keep it out of the file
# client_id = "dolen-agent-hub-7f3a9c"  # default dolen-agent-<hub_id>
keep_alive_s = 30               # default 30
```

Unknown keys are errors. The env vars `MQTT_USER` and `MQTT_PASSWORD` override the file (empty values are ignored). The password is never logged. Plain MQTT only in M1 (ADR 0002): no TLS.

## Behaviour

- Publishes `heartbeat` to `dolen/v0/<hub_id>/heartbeat` at start, then every `heartbeat_interval_s`. QoS 1, retain off. `msg_id` is a UUIDv7 (ADR 0005), `ts` is UTC with milliseconds.
- If the broker is down, it reconnects with backoff from 1 s up to 30 s. Heartbeats that can't be queued are dropped and logged; buffering is #16.
- On SIGTERM or SIGINT it sends MQTT DISCONNECT and exits.

## Cross-build for the Pi (aarch64)

Needs only Docker:

```sh
make agent-aarch64     # writes agent/dist/dolen-agent-aarch64-linux-gnu
```

It builds in `rust:1.100.1-slim-bookworm` (glibc 2.36), so the binary runs on Raspberry Pi OS bookworm and trixie. CI builds the same target on every agent PR (`.github/workflows/ci.yml`, Rust job). Without Docker, on Debian or Ubuntu:

```sh
sudo apt-get install gcc-aarch64-linux-gnu libc6-dev-arm64-cross
cd agent && CARGO_TARGET_AARCH64_UNKNOWN_LINUX_GNU_LINKER=aarch64-linux-gnu-gcc \
  cargo build --locked --release --target aarch64-unknown-linux-gnu
```
