# ADR 0002: MQTT broker is Mosquitto

- Status: accepted
- Date: 2026-12-16
- Deciders: Oleh

## Context
The Rust agent on the hub and the ESP32 power nodes publish telemetry over MQTT; the Go backend subscribes. The broker runs in local Docker Compose for M1. Later it may run on the Pi hub (Pi Zero 2 W has 512 MB RAM) or on a small free cloud VM. Constraints: 0 USD tooling, low memory, simple to operate for one person. ESP32 firmware needs a standard MQTT broker.

## Options
1. Eclipse Mosquitto. Pros: tiny footprint (a few MB RAM), runs on a Pi, MQTT 3.1.1 and 5, password file and ACLs, TLS, mature and widely documented. Cons: single node, no built-in clustering or dashboard. Cost: free (EPL/EDL).
2. EMQX. Pros: clustering, rule engine, web dashboard, high throughput. Cons: heavy (Erlang VM, hundreds of MB), much more than one home needs; some features are enterprise-only. Cost: free open-source edition.
3. NATS with the MQTT gateway. Pros: one system for MQTT and internal messaging, JetStream persistence. Cons: MQTT is a compatibility layer with gaps (e.g. QoS 2 is not supported); adds a concept we don't need yet. Cost: free.

## Decision
Mosquitto. It is small enough for the Pi, standard for ESP32 clients, and simple to configure.

## Consequences
- Easier: one small container in Compose. The same broker can later move to the hub, and every MQTT client library works with it.
- Harder: no clustering or HA. If the broker is down, clients cover it: the agent buffers locally (M1 exit criterion) and the backend reconnects.
- Security in M1 is a dev password from local config only. TLS, per-device credentials and ACLs are out of M1 scope and need their own ADR before remote hosting.
- Revisit if we need more than one broker node, bridging between hub and cloud at scale, or built-in persistence beyond Mosquitto's.
