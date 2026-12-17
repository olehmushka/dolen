# agent

Rust home agent (Cargo workspace under `crates/`). Runs on the hub (Raspberry Pi with UPS HAT), publishes v0 messages ([`api/`](../api/README.md)) to Mosquitto over MQTT 5. M1: config, MQTT client, heartbeat (#15); network checks and the on-disk buffer (#16).

## Layout

| Path | What |
| --- | --- |
| `rust-toolchain.toml` | Pinned Rust 1.100.1, with clippy, rustfmt and the `aarch64-unknown-linux-gnu` target |
| `crates/dolen-agent/src/config.rs` | TOML config, env overrides, validation |
| `crates/dolen-agent/src/message.rs` | v0 `heartbeat` and `network_check` messages, topics, `ts`/`msg_id` from one clock reading |
| `crates/dolen-agent/src/buffer.rs` | SQLite (WAL) store-and-forward buffer with size cap and max age |
| `crates/dolen-agent/src/mqtt.rs` | `Link` trait, `rumqttc` MQTT 5 client with reconnect, sender that drains the buffer |
| `crates/dolen-agent/src/heartbeat.rs` | Heartbeat loop |
| `crates/dolen-agent/src/checks.rs` | Ping and DNS checks (`Prober` trait, real ICMP and UDP DNS) |
| `crates/dolen-agent/tests/contract.rs` | Runs `api/v0/examples/{heartbeat,network-check}/*` through the parsers |
| `crates/dolen-agent/tests/outage.rs` | Broker outage acceptance tests over a fake link |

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

[checks]                        # optional; defaults shown
interval_s = 30                 # seconds between rounds, at least 1
timeout_ms = 2000               # per check, 100 to 30000
ping = ["1.1.1.1", "9.9.9.9"]   # public IP literals only

[[checks.dns]]                  # default: example.com via 1.1.1.1
name = "example.com"            # A record to look up; published as target
server = "1.1.1.1"              # resolver, "ip" (port 53) or "ip:port"

[buffer]                        # optional; defaults shown
path = "/var/lib/dolen/agent/buffer.db"
max_messages = 50000            # size cap, at least 1
max_age_s = 604800              # 7 days, at least 60
```

Unknown keys are errors. Check targets are published as `network_check.target`, so the config refuses private, loopback, link-local, CGNAT and IPv6 unique-local addresses (the contract says a target is never a LAN address). Documentation ranges such as `192.0.2.1` are allowed, so a test can point at an unreachable host; a DNS `server` may be any address because it is not published. The env vars `MQTT_USER` and `MQTT_PASSWORD` override the file (empty values are ignored). The password is never logged. Plain MQTT only in M1 (ADR 0002): no TLS.

## Behaviour

- Writes a `heartbeat` (topic `dolen/v0/<hub_id>/heartbeat`) at start, then every `heartbeat_interval_s`. `buffered` is the number of messages still waiting for the broker.
- Runs every check each `checks.interval_s`, all at once, and writes one `network_check` per target (topic `dolen/v0/<hub_id>/network/check`). A failed check has `ok: false`, `latency_ms: null` and a short `error` (`timeout`, `connection refused`, `nxdomain`, `icmp not permitted`...). When all checks fail in a round it logs a warning.
- `msg_id` is a UUIDv7 whose timestamp is the same millisecond as `ts` (ADR 0005); `ts` is UTC with milliseconds.
- The parser (`Heartbeat::from_json`, `NetworkCheck::from_json`, `validate()`) accepts only a lowercase UUIDv7 `msg_id`, the same rule as the backend and the v0 schema.
- Every message goes to the buffer first; the sender publishes it with QoS 1, retain off. See below.
- If the broker is down, it reconnects with backoff from 1 s up to 30 s.
- On SIGTERM or SIGINT it sends MQTT DISCONNECT and exits. A message in flight stays buffered and is sent on the next start.

## Buffer

SQLite in WAL mode at `buffer.path` (directory created `0700`, file `0600`), so readings survive broker outages and agent restarts (ADR 0005).

- **Write first, delete after PUBACK.** The sender publishes the oldest row, keeps one message in flight, and deletes the row only when the broker acknowledges it. On reconnect it starts again from the oldest row, so order is kept and a message is sent again with the same bytes: same `msg_id` and `ts`. The backend dedups on `(msg_id, ts)`, so a resend after a lost PUBACK stores nothing twice.
- The MQTT session is clean (`clean_start`): the buffer, not rumqttc, owns replay.
- **Bounds.** Past `max_messages` the oldest rows are dropped; rows older than `max_age_s` are dropped on open and on every write. Each drop logs a `WARN` line with `dropped`, `oldest_msg_id` and `reason` (`cap` or `max_age`).
- A PUBACK with an error reason (anything but success or "no matching subscribers") is logged as an error and the message is dropped, so one bad message cannot block the queue.
- Sizing: with the defaults (30 s intervals, 3 checks) the agent writes about 11,500 messages a day, so 50,000 rows hold about 4 days (the dev config's 10 s intervals give about 1.4 days). At about 350 bytes a message that is under 20 MB on disk.

In Compose the buffer lives in the `agent-data` volume.

## ICMP without root

Ping opens an unprivileged ICMP datagram socket (`SOCK_DGRAM`, `IPPROTO_ICMP`). Linux allows it when the process's group is inside `net.ipv4.ping_group_range` (and `net.ipv6.ping_group_range` for IPv6 targets):

```sh
sysctl net.ipv4.ping_group_range      # "0 2147483647" allows every group
```

systemd sets that range by default (Raspberry Pi OS, Debian, Fedora), and Docker sets it inside containers, so no capability is needed in either. If it is narrower, either widen it or give the binary `CAP_NET_RAW`:

```sh
echo 'net.ipv4.ping_group_range = 0 2147483647' | sudo tee /etc/sysctl.d/60-dolen-ping.conf && sudo sysctl --system
# or
sudo setcap cap_net_raw+ep /usr/local/bin/dolen-agent
```

Without either, ping checks report `ok: false` with `error: "icmp not permitted"` and the agent logs one warning; DNS checks still work.

DNS checks send one A query over UDP straight to the configured `server`. They bypass the system resolver on purpose: a cache in the router or on the hub would otherwise answer while the internet is down. Success means `NOERROR` with at least one answer.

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
