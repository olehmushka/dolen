# ADR 0003: Wire format is JSON with JSON Schema (M1)

- Status: accepted
- Date: 2026-12-16
- Deciders: Oleh

## Context
Three producers and one consumer share MQTT messages: the Rust agent, the ESP32 power node (simulated by a script in M1), and the Go backend. The contract lives in `api/` and must be readable by both Go and Rust. Payloads are small and infrequent. Real sensor data may add fields we don't foresee (m01 risk table). Constraints: 0 USD tooling, easy to debug with `mosquitto_sub`.

## Options
1. JSON + JSON Schema. Pros: human-readable on the wire, trivial to debug and to fake from a script, native `serde` and `encoding/json` support, schemas can be validated in tests. Cons: larger payloads, no generated types, so Go and Rust structs are kept in step by hand and checked by tests. Cost: free.
2. Protobuf. Pros: compact, generated types for both languages, built-in evolution rules. Cons: needs a codegen toolchain (protoc or buf) in CI and on dev machines; binary payloads are opaque in `mosquitto_sub`; heavier on ESP32 (nanopb). Cost: free.

## Decision
JSON with JSON Schema for M1. Debugging and simulating are easier, and payload size does not matter at this volume.

## Consequences
- Schemas live in `api/` with a version in the topic and in the payload (`v0`). Consumers ignore unknown fields. A field changes meaning only in a new version.
- Go and Rust each own their structs. Tests validate sample payloads against the schema on both sides, so drift fails CI.
- Payloads stay small and flat (no deep nesting) to suit the ESP32.
- Revisit for M2+ if ESP32 payload size, battery use, or drift between Go and Rust structs becomes a real cost. Protobuf is the first alternative.
