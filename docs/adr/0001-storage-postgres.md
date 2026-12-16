# ADR 0001: Storage is plain Postgres

- Status: accepted
- Date: 2026-12-16
- Deciders: Oleh

## Context
The backend stores device registry data (hub, nodes, last-seen), telemetry (heartbeats, network checks, power readings) and alerts. Volume is small: one home, a few devices, readings every few seconds at most. Telemetry is time series, but queries in M1 are simple: latest state per device, events in a window, open alerts. Constraints: 0 USD tooling. Runs in local Docker Compose now and on Oracle Cloud Always Free later. The database never runs on the Pi hub.

## Options
1. Plain Postgres. Pros: one well-known engine for relational and time-series data; strong Go support (pgx); transactional open/resolve of alerts; easy to back up. Cons: no automatic retention or downsampling, so we write those by hand if needed. Cost: free.
2. Postgres + TimescaleDB. Pros: hypertables, compression, retention policies, continuous aggregates. Cons: extra extension to pin and upgrade; Timescale License (TSL) features are not plain open source; nothing in M1 needs these features. Cost: free self-hosted.
3. SQLite. Pros: zero ops, one file. Cons: single writer; weak fit once the backend is remote and multi-process; integration tests would not match a later Postgres move. Cost: free.

## Decision
Plain Postgres. It covers M1 volume with one engine, and TimescaleDB can be added later as an extension without changing the database.

## Consequences
- Easier: one driver, one migration tool, real SQL constraints for idempotent ingest (unique keys stop duplicates after the agent's buffer flushes).
- Harder: retention and rollups are our own SQL jobs when they become needed.
- Revisit when the telemetry table passes about 10 million rows, a dashboard query is slow, or downsampling becomes a requirement. Evaluate TimescaleDB first.
